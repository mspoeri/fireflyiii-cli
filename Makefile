MODULE      = $(shell go list -m)
APPS        := ff3
BUILD_DIR   := build
REPORTS_DIR := $(BUILD_DIR)/reports
BIN_DIR     := $(BUILD_DIR)/bin
DIST_DIR    := $(BUILD_DIR)/dist
DIST_PLATFORMS ?= linux/amd64 linux/arm64 darwin/amd64 darwin/arm64
comma       := ,

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
LDFLAGS = -s -w \
	-X $(MODULE)/internal/version.Version=$(VERSION) \
	-X $(MODULE)/internal/version.Commit=$(COMMIT)

IMAGE_PREFIX ?= $(notdir $(MODULE))
PLATFORM     ?= linux/$(shell go env GOARCH)
DOCKER_FLAGS ?= --load

# Firefly III for the e2e tests and `make firefly-up`, in CI and locally. The digest pins the image; the tag
# documents it (fireflyiii/core:version-6.7.23).
E2E_FIREFLY_IMAGE ?= fireflyiii/core:version-6.7.23@sha256:7dcdf25e2cbed5370c4e42ddd641835f04e30fd11818befc88a3831b08214613
# PostgreSQL of every Firefly III instance, one container per instance; pinned the same way (postgres:18.7-alpine).
E2E_POSTGRES_IMAGE ?= postgres:18.7-alpine@sha256:8b91ad9fee480dd9c050dd82285299bd6922db2a7cf19afb00fdb936ec561ce5
# `go test -timeout` of the e2e run; Go's default of 10m is too short on a slow runner, because the run covers every
# command group and starts several Firefly III instances. 30m leaves room for slow runners and for more tests.
# Keep it below `timeout-minutes` of the e2e job in .github/workflows/pull-request.yaml, so that the test binary panics
# with a goroutine dump and the reports are uploaded before the job is cancelled.
E2E_TIMEOUT ?= 30m
# Lowest unit test coverage in percent that `make unit-test` accepts. It is compared with the figure that
# `make coverage` shows, which is rounded to one decimal: 94.95 is shown as 95.0% and passes.
COVERAGE_MIN := 95
# Lowest test efficacy in percent that `make mutation-test` accepts: the killed mutants among the killed and survived
# ones. 100 is not a goal, because some mutants change nothing that a test could see. The limit is a few points
# below what the tests reach, so that a single new survivor does not fail the run.
MUTATION_EFFICACY_MIN := 90
# Fewest mutants that `make mutation-test` must have tested. Gremlins also succeeds if it finds none, for example
# because a pattern excludes too much. The limit is well below the real number, which changes with the code.
MUTATION_TESTED_MIN := 300
# Mutants tested at the same time, each on one CPU. Half of the CPUs, so that a developer can go on working and no
# mutant times out only because the machine is busy. CI uses all CPUs, because its runner does nothing else.
MUTATION_WORKERS ?= $(shell echo $$((($$(getconf _NPROCESSORS_ONLN) + 1) / 2)))
# Host port of `make firefly-up`.
FIREFLY_PORT      ?= 8080
FIREFLY_SCRIPT    := test/e2e/firefly/firefly.sh

GO_TOOL := go tool -modfile=tools/go.mod
GOTESTSUM := $(GO_TOOL) gotest.tools/gotestsum --format pkgname

# Extra flags for the file linters; CI sets YAMLLINT_FLAGS="-f github".
ACTIONLINT       = go tool -modfile=.github/tools/go.mod github.com/rhysd/actionlint/cmd/actionlint
ACTIONLINT_FLAGS ?=
YAMLLINT_FLAGS   ?=
SHELLCHECK_FLAGS ?=

##@ General

.PHONY: help
help: ## Show this help.
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} \
		/^[a-zA-Z_0-9-]+:.*?##/ { printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2 } \
		/^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) }' $(MAKEFILE_LIST)

.PHONY: clean
clean: ## Remove the build directory.
	rm -rf $(BUILD_DIR)

##@ Development

.PHONY: hooks
hooks: ## Activate the git hooks in .githooks for this clone and its worktrees (once per clone).
	git config --local core.hooksPath .githooks

.PHONY: generate
generate: ## Run go generate.
	go generate ./...

.PHONY: fmt
fmt: ## Format the code (gofmt, gofumpt and goimports through golangci-lint).
	$(GO_TOOL) github.com/golangci/golangci-lint/v2/cmd/golangci-lint fmt

.PHONY: lint
lint: ## Run golangci-lint.
	$(GO_TOOL) github.com/golangci/golangci-lint/v2/cmd/golangci-lint run

.PHONY: lint-fix
lint-fix: ## Run golangci-lint and apply automatic fixes.
	$(GO_TOOL) github.com/golangci/golangci-lint/v2/cmd/golangci-lint run --fix

.PHONY: lint-files
lint-files: lint-actions lint-yaml lint-markdown lint-shell ## Lint workflows, YAML, Markdown and shell scripts like CI does.

.PHONY: lint-actions
lint-actions: ## Lint the GitHub Actions workflows with actionlint.
	$(ACTIONLINT) -config-file .github/configs/actionlint.yaml $(ACTIONLINT_FLAGS)

.PHONY: lint-yaml
lint-yaml: ## Lint tracked YAML files with yamllint (needs yamllint; CI uses the runner image version).
	@command -v yamllint >/dev/null || { echo "yamllint is not installed"; exit 1; }
	git ls-files -z '*.yaml' '*.yml' | xargs -0 -r yamllint --strict -c .github/configs/yamllint.yaml $(YAMLLINT_FLAGS)

.PHONY: lint-markdown
lint-markdown: ## Lint Markdown files with markdownlint-cli2 (needs npm).
	@command -v npm >/dev/null || { echo "npm is not installed"; exit 1; }
	npm ci --ignore-scripts --prefix .github/tools
	git ls-files -z --cached --others --exclude-standard '*.md' ':!:**/node_modules/**' | \
		xargs -0 -r .github/tools/node_modules/.bin/markdownlint-cli2 --config .github/configs/markdownlint.yaml

.PHONY: lint-shell
lint-shell: ## Lint tracked shell scripts and git hooks with shellcheck (needs shellcheck; CI uses the runner image version).
	@command -v shellcheck >/dev/null || { echo "shellcheck is not installed"; exit 1; }
	git ls-files -z '*.sh' '.githooks/*' | xargs -0 -r shellcheck $(SHELLCHECK_FLAGS)

.PHONY: vuln
vuln: ## Check dependencies for known vulnerabilities.
	$(GO_TOOL) golang.org/x/vuln/cmd/govulncheck ./...

.PHONY: run-ff3
run-ff3: ## Run the CLI with ARGS="version".
	go run ./cmd/ff3 $(ARGS)

##@ Testing

.PHONY: unit-test
unit-test: ## Run unit tests with race detector, write reports to build/reports and check the coverage.
	@mkdir -p $(REPORTS_DIR)
	$(GOTESTSUM) --junitfile $(REPORTS_DIR)/unit-tests.xml -- \
		-tags unit -race -count=1 -coverprofile $(BUILD_DIR)/unit-coverage.raw ./...
	@# Generated code is not production code of this project; it is left out of the coverage figure. The report is
	@# written only after a run without failed tests.
	@grep -v '\.gen\.go:' $(BUILD_DIR)/unit-coverage.raw > $(REPORTS_DIR)/unit-coverage.out || \
		{ echo "Error: the coverage profile $(BUILD_DIR)/unit-coverage.raw is missing or empty" >&2; exit 1; }
	@total=$$(go tool cover -func=$(REPORTS_DIR)/unit-coverage.out | awk '/^total:/ { print $$NF }'); \
	case "$$total" in \
		[0-9]*%) ;; \
		*) echo "Error: no coverage figure in $(REPORTS_DIR)/unit-coverage.out" >&2; exit 1 ;; \
	esac; \
	if awk -v total="$$total" -v min="$(COVERAGE_MIN)" 'BEGIN { exit !(total + 0 < min + 0) }'; then \
		echo "Error: unit test coverage is $$total, the threshold is $(COVERAGE_MIN)%;" \
			"'make coverage' shows the gaps" >&2; \
		exit 1; \
	fi; \
	echo "Unit test coverage: $$total (threshold $(COVERAGE_MIN)%)"

.PHONY: coverage
coverage: ## Print the unit test coverage per function (run unit-test first).
	go tool cover -func=$(REPORTS_DIR)/unit-coverage.out

.PHONY: mutation-test
mutation-test: ## Change the code in small ways, check that the unit tests notice, write a report (needs jq).
	@command -v jq >/dev/null || { echo "jq is not installed"; exit 1; }
	@mkdir -p $(REPORTS_DIR)
	@# --cross-package also runs the tests of the packages that use the changed one. The limits stop mutants that loop
	@# or allocate without end, before a test could kill some of them; these count neither as killed nor as survived.
	@# The unchanged tests of a package need at most about 330 MiB, and the slowest kill on CI took 6 s.
	$(GO_TOOL) github.com/go-gremlins/gremlins/cmd/gremlins unleash . --tags unit --schemata --cross-package \
		--exclude-files '\.gen\.go$$' --exclude-files '^test/' \
		--workers $(MUTATION_WORKERS) --test-cpu 1 --test-memory-limit 1G --timeout-max 30s \
		--threshold-efficacy $(MUTATION_EFFICACY_MIN) \
		--output-statuses lctvsref --output-diff-statuses l --output $(REPORTS_DIR)/mutation.json
	@tested=$$(jq -r '.verdict.tested' $(REPORTS_DIR)/mutation.json) || exit 1; \
	case "$$tested" in \
		''|*[!0-9]*) echo "Error: no count of tested mutants in $(REPORTS_DIR)/mutation.json" >&2; exit 1 ;; \
	esac; \
	if [ "$$tested" -lt "$(MUTATION_TESTED_MIN)" ]; then \
		echo "Error: only $$tested mutants were tested, the minimum is $(MUTATION_TESTED_MIN)" >&2; \
		exit 1; \
	fi; \
	echo "Tested mutants: $$tested (minimum $(MUTATION_TESTED_MIN))"

.PHONY: integration-test
integration-test: ## Run integration tests with race detector and write the report to build/reports.
	@mkdir -p $(REPORTS_DIR)
	$(GOTESTSUM) --junitfile $(REPORTS_DIR)/integration-tests.xml -- \
		-tags integration -race -count=1 ./...

.PHONY: e2e-test
e2e-test: export E2E_CLI_IMAGE ?= $(IMAGE_PREFIX)/ff3:local
e2e-test: export E2E_POSTGRES_IMAGE := $(E2E_POSTGRES_IMAGE)
e2e-test: export E2E_FIREFLY_IMAGE := $(E2E_FIREFLY_IMAGE)
e2e-test: ## Run end-to-end tests against the existing container image (does not build it, see `make docker`).
	@mkdir -p $(REPORTS_DIR)
	$(GOTESTSUM) --junitfile $(REPORTS_DIR)/e2e-tests.xml --jsonfile $(REPORTS_DIR)/e2e-tests.json -- \
		-tags e2e -count=1 -timeout $(E2E_TIMEOUT) ./test/e2e/...
	@# The pkgname format hides the log of passing tests, so the Firefly III start-up times are taken from the events.
	@sed -n 's/.*"Output":"[^"]*: \(Firefly III [^"]* ready at [^"]*\)\\n".*/\1/p' $(REPORTS_DIR)/e2e-tests.json

.PHONY: firefly-up
firefly-up: ## Start the e2e Firefly III on FIREFLY_PORT and print its FIREFLY_* exports.
	@$(FIREFLY_SCRIPT) up --image $(E2E_FIREFLY_IMAGE) --postgres-image $(E2E_POSTGRES_IMAGE) --port $(FIREFLY_PORT)

.PHONY: firefly-down
firefly-down: ## Remove the Firefly III of firefly-up with its PostgreSQL and network.
	@$(FIREFLY_SCRIPT) down

##@ Build

.PHONY: build
build: ## Build the host binaries into build/bin.
	@mkdir -p $(BIN_DIR)
	@for app in $(APPS); do \
		echo "build $(BIN_DIR)/$$app"; \
		CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$$app ./cmd/$$app || exit 1; \
	done

.PHONY: dist
dist: ## Cross-compile all apps for linux and darwin on amd64 and arm64 into build/dist.
	@mkdir -p $(DIST_DIR)
	@# Without -buildvcs=false, Go writes the checked-out commit into the binaries. For a release that is the temporary
	@# merge commit of the pull request, so nobody could build the same files from the tag.
	@for platform in $(DIST_PLATFORMS); do \
		os=$${platform%/*}; arch=$${platform#*/}; \
		for app in $(APPS); do \
			echo "build $(DIST_DIR)/$${app}_$${os}_$${arch}"; \
			CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -buildvcs=false -ldflags "$(LDFLAGS)" \
				-o $(DIST_DIR)/$${app}_$${os}_$${arch} ./cmd/$$app || exit 1; \
		done; \
	done

.PHONY: docker
docker: DIST_PLATFORMS = $(subst $(comma), ,$(PLATFORM))
docker: dist ## Build the linux binaries and the container images (host platform, loaded into the local daemon).
	@$(MAKE) --no-print-directory images

.PHONY: images
images: ## Package the existing linux binaries in build/dist into container images, tagged <VERSION> and local.
	@for app in $(APPS); do \
		echo "build image $(IMAGE_PREFIX)/$$app:$(VERSION)"; \
		docker buildx build --platform $(PLATFORM) --build-arg APP=$$app \
			-t $(IMAGE_PREFIX)/$$app:$(VERSION) -t $(IMAGE_PREFIX)/$$app:local $(DOCKER_FLAGS) . || exit 1; \
	done
