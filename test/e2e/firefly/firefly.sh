#!/usr/bin/env bash
# Starts and stops a disposable Firefly III instance, lists its API routes, their parameters and its search operators,
# and prints pages of its web interface, for the e2e and contract tests and local use.
#
#   firefly.sh up --image <ref> --postgres-image <ref> [--name <name>] [--port <host port>] [--network <network>]
#                 [--label <k=v>]
#   firefly.sh down [--name <name>]
#   firefly.sh routes [--name <name>]
#   firefly.sh params [--name <name>]
#   firefly.sh operators [--name <name>]
#   firefly.sh page --path <path> [--name <name>]
#
# up starts a PostgreSQL container <name>-db, waits until it accepts connections, runs the Firefly III image as
# <name> against it, waits until Laravel answers /health, creates the owner e2e@example.com and a personal access
# token, checks the token against /api/v1/about and prints
#
#   export FIREFLY_URL=http://127.0.0.1:<port>
#   export FIREFLY_TOKEN=<token>
#   export FIREFLY_CRON_TOKEN=<STATIC_CRON_TOKEN of the instance, for GET /api/v1/cron/{cliToken}>
#
# on standard output; progress goes to standard error. Without --port the host port is chosen by Docker. Both
# containers join --network; without it up creates the network <name>-net, which down removes again. --label goes on
# both containers and on a network up creates. down removes both containers with their volumes.
# routes prints the API routes the running instance serves, one "METHOD /v1/path" per line in byte order, with the
# parameter names of the server.
# params prints one JSON object per route with an existing controller method, in byte order: method, path, action and
# keys, the query and body keys the action and its request classes read, found in their source (see params.php).
# operators prints the names of the search operators the instance knows, aliases included, one per line in byte order.
# " yes-or-no" follows if the value is only true or false.
# page prints the HTML of the page <path> of the web interface, as the owner sees it, for example of
# /transactions/show/1. Nobody can log in over HTTP, because the testing environment keeps no sessions (see page.php).
# The tests in test/e2e call this script, so local runs and CI bootstrap the same way.
# Works with bash 3.2 (macOS).
set -euo pipefail

name=firefly-local
image=
postgres_image=
port=
network=
label=
path=
email=e2e@example.com
# cron_token is the STATIC_CRON_TOKEN of every instance; Firefly III accepts only exactly 32 characters.
cron_token=FireflyIIIcliE2EcronToken32chars
start_timeout=180

# The database of every instance; it lives in a tmpfs in the database container and goes with it.
db_name=firefly
db_user=firefly
db_password=FireflyIIIcliE2Epassword

# Settings of the container. APP_ENV=testing is required by system:create-first-user; it also turns off the
# result cache of Firefly III, so reads see every write at once. Unset variables come from the .env.testing
# file in the image, which the variables below override.
container_env=(
	-e APP_ENV=testing
	-e APP_DEBUG=false
	-e APP_KEY=FireflyIIIcliE2EtestKey32charsXX
	-e APP_LOG_LEVEL=notice
	-e DB_CONNECTION=pgsql
	-e DB_PORT=5432
	-e DB_DATABASE="${db_name}"
	-e DB_USERNAME="${db_user}"
	-e DB_PASSWORD="${db_password}"
	-e SITE_OWNER="${email}"
	-e TZ=UTC
	-e ENABLE_EXTERNAL_RATES=false
	-e ENABLE_EXTERNAL_MAP=false
	-e MAIL_MAILER=log
	-e STATIC_CRON_TOKEN="${cron_token}"
)

# personal-access.php next to this script prints a new personal access token; it is piped into php in the container
# because the image has no tinker. routes.php, params.php and operators.php print their lists the same way,
# and page.php prints a page.
token_php="$(dirname "$0")/personal-access.php"
routes_php="$(dirname "$0")/routes.php"
params_php="$(dirname "$0")/params.php"
operators_php="$(dirname "$0")/operators.php"
page_php="$(dirname "$0")/page.php"

log() {
	echo "firefly.sh: $*" >&2
}

usage() {
	sed -n '5,10p' "$0" >&2
	exit 2
}

# run_in runs a command in the container as the web server user, with logs on standard error.
run_in() {
	docker exec -e LOG_CHANNEL=errorlog "${name}" "$@"
}

# wait_db waits until PostgreSQL in db accepts TCP connections. The entrypoint of the image first runs a temporary
# server for the initialisation that listens on the Unix socket only, so a check over TCP passes only once the
# final server runs.
wait_db() {
	local deadline=$((SECONDS + start_timeout))
	until docker exec "${db}" pg_isready -q -h 127.0.0.1 -U "${db_user}" -d "${db_name}" 2>/dev/null; do
		if [[ "$(docker inspect -f '{{.State.Running}}' "${db}")" != "true" ]]; then
			log "container ${db} exited during start-up"
			return 1
		fi
		if ((SECONDS >= deadline)); then
			log "PostgreSQL not ready after ${start_timeout}s"
			return 1
		fi
		sleep 1
	done
}

wait_ready() {
	local deadline=$((SECONDS + start_timeout))
	until run_in curl -fsS -o /dev/null http://localhost:8080/health 2>/dev/null; do
		if [[ "$(docker inspect -f '{{.State.Running}}' "${name}")" != "true" ]]; then
			log "container ${name} exited during start-up"
			return 1
		fi
		if ((SECONDS >= deadline)); then
			log "Firefly III not ready after ${start_timeout}s"
			return 1
		fi
		sleep 1
	done
}

bootstrap() {
	run_in php artisan system:create-first-user "${email}" >&2
	run_in php artisan passport:client --personal --name=e2e --no-interaction >&2
	token=$(docker exec -i -e LOG_CHANNEL=errorlog "${name}" php -- "${email}" e2e <"${token_php}" |
		sed -n 's/^token=//p')
	if [[ -z "${token}" ]]; then
		log "no access token created"
		return 1
	fi
	run_in curl -fsS -o /dev/null -H "Authorization: Bearer ${token}" -H 'Accept: application/vnd.api+json' \
		http://localhost:8080/api/v1/about
}

up() {
	if [[ -z "${image}" || -z "${postgres_image}" ]]; then
		log "--image and --postgres-image are required"
		usage
	fi
	local labels=()
	if [[ -n "${label}" ]]; then
		labels=(--label "${label}")
	fi
	local started=${SECONDS}
	if [[ -z "${network}" ]]; then
		network=${own_network}
		log "creating network ${network}"
		docker network create ${labels[@]+"${labels[@]}"} "${network}" >/dev/null
	fi

	# fsync=off: the database is thrown away with the container, so durability buys nothing and costs start-up time.
	log "starting ${postgres_image} as ${db}"
	docker run -d --name "${db}" --network "${network}" ${labels[@]+"${labels[@]}"} \
		--tmpfs /var/lib/postgresql \
		-e POSTGRES_DB="${db_name}" -e POSTGRES_USER="${db_user}" -e POSTGRES_PASSWORD="${db_password}" \
		"${postgres_image}" -c fsync=off -c synchronous_commit=off -c full_page_writes=off >/dev/null
	wait_db
	log "PostgreSQL ready after $((SECONDS - started))s"

	log "starting ${image} as ${name}"
	docker run -d --name "${name}" --network "${network}" ${labels[@]+"${labels[@]}"} \
		-p "127.0.0.1:${port}:8080" "${container_env[@]}" -e DB_HOST="${db}" "${image}" >/dev/null
	wait_ready
	bootstrap
	log "ready after $((SECONDS - started))s"

	local published
	published=$(docker port "${name}" 8080/tcp | head -n 1)
	echo "export FIREFLY_URL=http://127.0.0.1:${published##*:}"
	echo "export FIREFLY_TOKEN=${token}"
	echo "export FIREFLY_CRON_TOKEN=${cron_token}"
}

routes() {
	local listed
	listed=$(docker exec -i -e LOG_CHANNEL=errorlog "${name}" php <"${routes_php}" | sed -n 's/^route //p')
	if [[ -z "${listed}" ]]; then
		log "no routes listed by ${name}"
		return 1
	fi
	LC_ALL=C sort <<<"${listed}"
}

params() {
	local listed
	listed=$(docker exec -i -e LOG_CHANNEL=errorlog "${name}" php <"${params_php}" | sed -n 's/^params //p')
	if [[ -z "${listed}" ]]; then
		log "no route parameters listed by ${name}"
		return 1
	fi
	LC_ALL=C sort <<<"${listed}"
}

operators() {
	local listed
	listed=$(docker exec -i -e LOG_CHANNEL=errorlog "${name}" php <"${operators_php}" | sed -n 's/^operator //p')
	if [[ -z "${listed}" ]]; then
		log "no search operators listed by ${name}"
		return 1
	fi
	LC_ALL=C sort <<<"${listed}"
}

page() {
	if [[ -z "${path}" ]]; then
		log "--path is required"
		usage
	fi
	docker exec -i -e LOG_CHANNEL=errorlog "${name}" php -- "${email}" "${path}" <"${page_php}"
}

down() {
	local container
	for container in "${name}" "${db}"; do
		if docker inspect "${container}" >/dev/null 2>&1; then
			docker rm -f -v "${container}" >/dev/null
			log "removed ${container}"
		fi
	done
	if docker network inspect "${own_network}" >/dev/null 2>&1; then
		docker network rm "${own_network}" >/dev/null
		log "removed ${own_network}"
	fi
}

[[ $# -ge 1 ]] || usage
cmd=$1
shift
while [[ $# -gt 0 ]]; do
	[[ $# -ge 2 ]] || usage
	case "$1" in
	--name) name=$2 ;;
	--image) image=$2 ;;
	--postgres-image) postgres_image=$2 ;;
	--port) port=$2 ;;
	--network) network=$2 ;;
	--label) label=$2 ;;
	--path) path=$2 ;;
	*) usage ;;
	esac
	shift 2
done

# db is the PostgreSQL container of the instance; own_network is the network up creates when --network is not given.
db=${name}-db
own_network=${name}-net

case "${cmd}" in
up) up ;;
down) down ;;
routes) routes ;;
params) params ;;
operators) operators ;;
page) page ;;
*) usage ;;
esac
