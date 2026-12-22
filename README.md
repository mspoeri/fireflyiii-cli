# fireflyiii-cli

Command-line tool `firefly` for the API of [Firefly III](https://www.firefly-iii.org/), built on the standard library and three direct dependencies: `go.yaml.in/yaml/v3`,
`testify` and `oapi-codegen/runtime`.

## Contents

- `cmd/firefly`: command dispatcher with the commands `version` and `help` and one command group per resource of the
  Firefly III API; commands read files or standard input like `cat`, see [CLI](#cli). Every operation of
  the API is a command, see [Adding Firefly III Operations](#adding-firefly-iii-operations).
- Configuration from flags, environment variables and a YAML file, see [Configuration](#configuration).
- Logging with `log/slog` (`--log-level`, `--log-format`) to standard error.
- Composition root in `cmd/internal/compose` and a hexagonal layout whose import directions `depguard` enforces:
  `internal/handler`, `internal/domain`, `internal/port` and `internal/adapter`, with the generated API client in
  `internal/adapter/firefly/client`.
- Build tooling: Makefile, golangci-lint v2 configuration, tools pinned in a separate module, version injection via
  `-ldflags`, unit, integration and end-to-end tests with JUnit reports and unit coverage.

## Layout

| Path | Content |
| --- | --- |
| `cmd/firefly` | Entry point: signal context, run function, exit code |
| `cmd/internal/compose` | Composition root: one factory per component; importable from below `cmd/` only |
| `cmd/internal/compose/config` | All settings: flags, environment variables, YAML keys and defaults, loaded once |
| `internal/apperror` | Error classes the program maps to exit codes |
| `cmd/internal/exitcode` | Mapping of errors to exit codes, called by the main only |
| `internal/logging` | `slog` setup from plain options |
| `internal/cli` | Dispatcher, input handling and commands |
| `internal/version` | `Version` and `Commit`, set at link time |
| `internal/port`, `internal/domain`, `internal/adapter` | Hexagonal layers, see [Layer Rules](#layer-rules) |
| `internal/adapter/firefly` | Adapter for the Firefly III API: parses values, checks bodies, sends requests and maps the answers |
| `internal/adapter/firefly/client` | Firefly III API client and table of operations: generated code only, written by `make generate` |
| `api/firefly-iii` | Vendored Firefly III API spec, never edited; `overlay.yaml` holds our fixes, `client.yaml` and `operations.yaml` configure oapi-codegen |
| `internal/handler` | Driving adapters of domain components: CLI commands, see [Layer Rules](#layer-rules) |
| `tools` | golangci-lint, gotestsum, govulncheck, oapi-codegen |
| `.github/tools` | CI lint tools: `go.mod` for actionlint (separate because its `go.yaml.in/yaml/v4` version conflicts with oapi-codegen) and `package.json` with its lockfile for markdownlint-cli2 |
| `.github/configs` | Configuration of the CI linters only, one file per tool: `actionlint.yaml`, `markdownlint.yaml`, `yamllint.yaml` |

`AGENTS.md` holds the conventions for coding agents; `CLAUDE.md` imports it (`@AGENTS.md`). The procedures for
extending the project are in this README.

## Layer Rules

`depguard` (run by `make lint`) enforces the import directions:

- `domain` may import the standard library and `port`, nothing else: the production files of `internal/domain` are
  checked against an allow list (the `domain-allow` rule). Test files may use test libraries. In addition, no domain
  file may import `internal/adapter`, `cmd/internal/compose`, `internal/handler`, `internal/cli`, `internal/apperror`,
  `internal/logging`, `net/http` or `database/sql`. To allow a library in the domain, add its
  import path to the `allow` list of the `domain-allow` rule in `.golangci.yaml`.
- `port` must not import `internal/domain`, `internal/adapter`, `internal/handler`, `internal/cli`, `internal/apperror` or
  `internal/logging`.
- `adapter` implements ports and must not import `internal/domain` or `internal/handler`.
- `handler` translates CLI invocations into domain calls. It may import `internal/domain`, `internal/port` and `internal/cli`
  (for the `Command` type), and it must not import `internal/adapter`. CLI handlers return `cli.Command` values for `CLICommands`.
  Options reach a handler as plain structs, never as flags or environment variables.
- `internal/cli` is infrastructure and must not import `internal/handler`.
- `internal/logging`, `internal/cli`, `internal/domain`, `internal/adapter`, `internal/handler` and
  `internal/port` must not import `flag`. Of these, only `internal/adapter` may import the YAML library
  (`go.yaml.in/yaml/v3`), because adapters parse the data of external systems. No package except the main
  (`cmd/firefly/main.go`) may call `os.Getenv`, `os.LookupEnv` or `os.Environ` (`forbidigo`). Flags,
  environment variables and the config file are handled in `cmd/internal/compose/config`; only the main reads the
  process environment and passes it on.

`cmd/internal/compose` and the other packages under `cmd/internal` can only be imported from below `cmd/`; the Go
compiler enforces this. Further forbidden imports
are added as `deny` entries in the `depguard` rules of `.golangci.yaml`.

## Adopting the Template

1. Create a repository from the template on GitHub.
2. Rename the module path `github.com/mspoeri/fireflyiii-cli`, either with
   [`gonew`](https://pkg.go.dev/golang.org/x/tools/cmd/gonew) or by search and replace.
   Files that contain the path:
   - `go.mod`, `tools/go.mod` (`.../tools`) and `.github/tools/go.mod` (`.../ci`)
   - `.golangci.yaml`: the `pkg` entries of the `depguard` rules, `formatters.settings.goimports.local-prefixes` and
     `linters.settings.wrapcheck.ignore-package-globs`
   - all Go files that import internal packages

   The `Makefile` derives the module path with `go list -m` and needs no change.

   ```sh
   grep -rIl 'github.com/mspoeri/fireflyiii-cli' --exclude-dir=.git . | xargs sed -i '' 's#github.com/mspoeri/fireflyiii-cli#github.com/you/project#g'
   ```

   Use `sed -i` without `''` on GNU systems.
3. Delete what is not needed:
   - No hexagonal layers: remove `internal/port`, `internal/domain`, `internal/adapter`, `internal/handler` and the
     `depguard` rules in `.golangci.yaml`.

   The `ARG APP=firefly` default in the `Dockerfile` names the app.
4. Change the environment variable prefix (default `FIREFLY_`) in every place it is written out: the names in
   `cmd/internal/compose/config/internal/env.go`, the naming-convention test in
   `cmd/internal/compose/config/internal/settings_test.go`, the other tests, comments, this README and `AGENTS.md`
   (`grep -rn --exclude-dir=.git --exclude-dir=build FIREFLY_ .`). Also change the program name: the
   `program` constant in `internal/cli/cli.go` and the constant `programCLI` in
   `cmd/internal/compose/config/effective.go`.
5. Replace the short name `fireflyiii-cli`, which appears in the e2e container label (`test/e2e`) and as the
   `name` in `.github/tools/package.json`. `grep -rn --exclude-dir=.git
   --exclude-dir=node_modules --exclude-dir=build fireflyiii-cli .` lists every remaining place.
6. Update the copyright holder in `LICENSE` (MIT), or replace the license.
7. Run `go mod tidy` in both modules and `make generate fmt lint unit-test integration-test vuln build docker e2e-test`.

## Make Targets

`make help` lists all targets.

| Target | Purpose |
| --- | --- |
| `generate` | `go generate ./...` |
| `fmt` | Format with golangci-lint (gofmt, gofumpt, goimports) |
| `lint` | golangci-lint, see [Linting](#linting) |
| `lint-fix` | golangci-lint with `--fix` |
| `lint-files` | All file linters below, as in CI |
| `lint-actions`, `lint-yaml`, `lint-markdown`, `lint-shell` | actionlint, yamllint, markdownlint-cli2 and shellcheck; the last three need `yamllint`, `npm` and `shellcheck` installed |
| `unit-test` | Unit tests with race detector; `build/reports/unit-tests.xml`, `build/reports/unit-coverage.out` |
| `coverage` | Per-function coverage of the last `unit-test` run |
| `integration-test` | Integration tests with race detector; `build/reports/integration-tests.xml` |
| `e2e-test` | End-to-end tests against the existing `<prefix>/firefly:local` image, without building it, `go test -timeout` from `E2E_TIMEOUT` (default `20m`); `build/reports/e2e-tests.xml`, see [End-to-End Tests](#end-to-end-tests) |
| `firefly-up`, `firefly-down` | Start the e2e Firefly III with its PostgreSQL on `FIREFLY_PORT` (default 8080) and print `FIREFLY_URL`, `FIREFLY_TOKEN` and `FIREFLY_CRON_TOKEN` exports; remove both containers and their network |
| `vuln` | govulncheck |
| `build` | Host binaries in `build/bin` |
| `dist` | linux and darwin on amd64 and arm64 in `build/dist/<app>_<os>_<arch>` |
| `images` | Container image from the existing linux binaries in `build/dist`, see [Container Images](#container-images) |
| `docker` | `dist` for the requested platform, then `images` |
| `run-firefly` | `go run` with `ARGS="..."` |
| `clean` | Remove `build` |

`VERSION` (default `git describe --tags --always --dirty`) and `COMMIT` (default short SHA) can be overridden:
`make build VERSION=v1.2.3`. They are linked into `internal/version`.

Unit tests carry the build tag `unit`, integration tests the tag `integration` and end-to-end tests the tag `e2e`.
Only unit tests count towards coverage; integration and e2e tests never feed a coverage report or gate.

### End-to-End Tests

The e2e tests start the container image with the docker CLI and check its behaviour from the outside: the commands
and their exit codes, configuration through `FIREFLY_*` variables, logs on standard error only and the non-root user.
They need a running Docker daemon. Run `make docker e2e-test` together after any change: `make docker` builds the image
and also tags it as `<prefix>/firefly:local`, and `make e2e-test` does not build the image but tests that `:local` tag
by default, whatever image it currently points to, so a run of `make e2e-test` alone can test a stale image. Set
`E2E_CLI_IMAGE` to test another image. CI runs `make images e2e-test` against
the binaries of the pull request build that gets released. The JUnit report is written to
`build/reports/e2e-tests.xml`, the test events with the log of every test to `build/reports/e2e-tests.json`.

`E2E_TIMEOUT` (default `20m`) is the `go test -timeout` of the run, which runs the suites one after another; Go's
default of 10 minutes is too short. On CI a fresh instance starts in about 15 seconds, the first one in about
36, and a CLI container takes about 0.3 seconds: every command group with its fresh instances is expected to take
13 to 18 minutes. When the timeout fires, the test binary panics with a goroutine dump; the reports are still written,
but the cleanups do not run, so remove the leftovers as shown below. The e2e job in
`.github/workflows/pull-request.yaml` has a `timeout-minutes` of 25, above `E2E_TIMEOUT` plus the setup, because a
cancelled job uploads no reports; raise both together.

The API tests run against a real Firefly III on PostgreSQL. `E2E_FIREFLY_IMAGE` and `E2E_POSTGRES_IMAGE` in the
`Makefile` pin the images by digest (`fireflyiii/core:version-6.7.23`, `postgres:18.7-alpine`); CI and local runs use
the same values. Every instance gets a PostgreSQL container of its own. `TestFirefly` creates a docker network and
starts one instance on it for the whole run; every suite that needs Firefly III runs inside it and gets the instance:
`networkURL` (`http://<container>:8080`, for the CLI container), `hostURL` (a port published on `127.0.0.1`, for the
test process), `token`, `cronToken` (the `STATIC_CRON_TOKEN` for `GET /api/v1/cron/{cliToken}`), and `cliEnv()` with
`FIREFLY_URL` and `FIREFLY_TOKEN`. Tests that change global state (users, cron jobs, data purge) start an instance of
their own with `fresh(t)`. `runContainer` runs a container on the network with environment variables and piped standard
input. The end of the Firefly III and the PostgreSQL log is printed for a failed test. A start takes about 9 seconds
with the images present; `make e2e-test` prints the start-up time of every instance, also when all tests pass.

`test/e2e/firefly/firefly.sh` starts and bootstraps an instance; the tests and `make firefly-up` both call it. It starts
the PostgreSQL image as `<name>-db` (data in a `tmpfs`, `fsync` off) and waits until `pg_isready` succeeds over TCP.
Then it runs the Firefly III image as `<name>` against that database (`DB_CONNECTION=pgsql`; the entrypoint migrates
the database) with a fixed `APP_KEY`, a fixed 32-character `STATIC_CRON_TOKEN` and `APP_ENV=testing`, waits for
`/health`, and then runs in the container:

1. `php artisan system:create-first-user e2e@example.com`: the owner (works only with `APP_ENV=testing`)
2. `php artisan passport:client --personal --name=e2e --no-interaction`: the personal access client
3. `php -- e2e@example.com e2e < test/e2e/firefly/personal-access.php`: a personal access token (the image has no tinker)

and checks the token against `GET /api/v1/about`. Next to `FIREFLY_URL` and `FIREFLY_TOKEN` it prints
`FIREFLY_CRON_TOKEN`, the `STATIC_CRON_TOKEN`. `firefly.sh routes` prints the API routes a running instance serves,
one `METHOD /v1/path` per line in byte order with the server's parameter names; it pipes
`test/e2e/firefly/routes.php` into `php` because `php artisan route:list` fails on this image. The tests read them
with `routes(t)` of an instance. Without `--network`, as in `make firefly-up`, `firefly.sh up` creates the network
`<name>-net` for the two containers; `firefly.sh down` removes both containers and that network. For manual use:

```bash
eval "$(make -s firefly-up)"   # FIREFLY_PORT=8081 for another port
curl -H "Authorization: Bearer $FIREFLY_TOKEN" -H 'Accept: application/vnd.api+json' "$FIREFLY_URL/api/v1/about"
test/e2e/firefly/firefly.sh routes
make firefly-down
```

Every test container and network carries the label `e2e=fireflyiii-cli`. Leftovers of a killed test run are removed
with `docker rm -f $(docker ps -aq --filter label=e2e=fireflyiii-cli)` and
`docker network prune -f --filter label=e2e=fireflyiii-cli`.

## Container Images

The `Dockerfile` copies a prebuilt binary from `build/dist/<app>_<os>_<arch>` into a distroless image; there is no Go
toolchain in the image build. `make images` packages the existing linux binaries into one image per app in `APPS`
(only `firefly`), tagged `<prefix>/<app>:<VERSION>`. `make docker` runs the `dist` target for the requested platforms
first and then `images`. By default the image is built for the host architecture on linux and loaded into the local
daemon. The tag prefix
defaults to the last element of the module path and can be changed with `IMAGE_PREFIX`.

For both architectures, a multi-platform build cannot be loaded and has to be pushed:
`make docker PLATFORM=linux/amd64,linux/arm64 DOCKER_FLAGS=--push IMAGE_PREFIX=ghcr.io/<owner>/<repo>`.
Without make, run `make dist` and then `docker build .` (`APP` defaults to `firefly`); the image takes the binary for the
host platform from `build/dist`.

## Linting

`.golangci.yaml` enables all linters (`default: all`). An exception goes into `linters.disable` with a reason, and a
rule that applies to tests only goes into `linters.exclusions.rules`. The production exclusions are the process environment ban for the main (`forbidigo`) and the two
`//nolint:gochecknoglobals` directives on `Version` and `Commit` in `internal/version`, which the linker sets. A
linter added by a golangci-lint upgrade is active immediately.

The tests under `test/e2e` have two exclusions: `forbidigo` for `os.LookupEnv`, because they read the image names
from `E2E_CLI_IMAGE` and `E2E_FIREFLY_IMAGE`, and `gosec` G204, because they pass test-defined arguments to the docker
CLI.

Lint compiles the `unit`, `integration` and `e2e` tag sets together, so test files of different kinds in one package
must not declare the same identifiers.

## Configuration

Values are resolved in this order, highest first:

1. command-line flags
2. environment variables
3. YAML config file
4. defaults

`cmd/internal/compose/config` declares all settings and loads them once at start-up:
`cmd/internal/compose/config/internal/const.go` holds the defaults, `cmd/internal/compose/config/internal/env.go` the environment
variable names, `cmd/internal/compose/config/internal/flags.go` one descriptor per setting with its flag name and
usage text, and `cmd/internal/compose/config/internal/file.go` the YAML keys. The YAML key of a setting is its flag name. Settings of a CLI command are nested
under the command name. Empty environment variables count as unset.

The config file path comes from `--config` or `FIREFLY_CONFIG`. Without a path no file is read; a path that cannot be read
is an error, as is any key that is not a setting.

```yaml
log-level: debug
log-format: json
url: https://firefly.example.com
token: <personal access token>
timeout: 1m
version:
  short: true
```

### Settings

| Flag | Environment variable | YAML key | Default | Description |
| --- | --- | --- | --- | --- |
| `--config` | `FIREFLY_CONFIG` | | none | Path of the YAML config file |
| `--log-level` | `FIREFLY_LOG_LEVEL` | `log-level` | `info` | `debug`, `info`, `warn` or `error` |
| `--log-format` | `FIREFLY_LOG_FORMAT` | `log-format` | `text` | `json` or `text` |
| `--url` | `FIREFLY_URL` | `url` | none | Address of Firefly III as in the browser; requests go to `<url>/api/v1/...` |
| `--token` | `FIREFLY_TOKEN` | `token` | none | Personal access token |
| `--timeout` | `FIREFLY_TIMEOUT` | `timeout` | `30s` | Limit for connecting, for the TLS handshake, for the wait for an answer and for each pause while reading it, each on its own; `0` for none |

Pass the token through `FIREFLY_TOKEN` or a config file that only you can read. A flag is visible in the process list and
in the shell history. The token appears in no log line and no error message, and redirects are not followed, so it
reaches the configured address only. Proxy variables such as `HTTPS_PROXY` are not read.

Command `version`:

| Flag | Environment variable | YAML key | Default | Description |
| --- | --- | --- | --- | --- |
| `--short` | `FIREFLY_VERSION_SHORT` | `version.short` | `false` | Print only the version number |

### CLI

```text
firefly [global flags] <command> [command flags] [args]
```

The global flags are those of the first table in [Settings](#settings). They must precede the command name. `firefly help`
lists the commands, `firefly help <command>` and `firefly <command> -h` show the help of a command.

Exit codes: 0 success, 1 runtime error, 2 usage error (unknown flag or command, invalid configuration, missing input).

#### Firefly III Commands

```text
firefly [global flags] <group> <verb> [flags] [arguments] [inputs]
```

A group is a resource of the API, a verb one of its operations. `firefly help <group>` lists the verbs,
`firefly help <group> <verb>` shows the arguments, flags and body fields of one. Flags precede the arguments.
`cmd/internal/compose/testdata/commands.golden` lists every command with its flags and its route.

- A JSON body comes from standard input or files; each input is one request. All inputs are checked before the first
  request is sent: unknown fields, wrong types and invalid values are usage errors, and nothing is sent.
- The answer goes to standard output as received. An error of the API exits with 1 and is reported on standard error.
- `--batch` reads one request per line, `{"path": {...}, "query": {...}, "body": ...}`, checks and sends them one after
  another, and writes one line of JSON per request. `result` is `ok`, `failed`, `invalid` (not sent) or `unknown` (no
  answer; it may have been applied). The exit code is 1 if any line is not `ok`.

Things to know about single groups:

- `tags get`, `tags update` and `tags delete` look for a tag of the given name first and for an ID second. So
  `tags delete 1` deletes the tag named `1` if there is one, not the tag with the ID 1.
- `users update` without `role` removes the role of the user, and the API cannot give it back: a `role` in the body is
  ignored. On the owner this locks you out of every admin operation, so never update the user your token belongs to.
  Without `blocked`, a blocked user is unblocked.

[docs/architecture.md](docs/architecture.md), section 7, is the full contract.

#### Input and Output

Commands that read input follow the convention of `cat`:

```text
cat data.txt | firefly <command>            # standard input
firefly <command> data.txt other.txt        # files, read in the order given
firefly <command> data.txt - other.txt      # "-" stands for standard input
```

Without file arguments a command reads standard input. If standard input would be read but is an interactive terminal,
the command fails with a usage error (exit code 2) and a message instead of waiting for input; `/dev/null` is not
treated as a terminal. A file that cannot be opened is a runtime error (exit code 1) that names the file.

The result of a command goes to standard output and nothing else does, so the output can be piped. Log lines and
diagnostics go to standard error, where the logger writes them (`--log-level`, `--log-format`).

#### Adding a Command That Reads Input

1. Write the constructor in `internal/cli` (or in `internal/handler`, if the command calls a domain service) with the
   signature `NewXxxCommand(streams cli.IO, logger *slog.Logger, ...)`. `cli.IO` holds `In`, `Out`, `Err`, whether `In`
   is a terminal and the function that opens files.
2. Read the inputs with `cli.ForEachInput(streams, args, func(name string, r io.Reader) error { ... })`. It applies the
   convention above, closes the files and guards the terminal case. A command that holds a whole input in memory adds
   `cli.WithMaxBytes(n)`; an input that is larger fails with `cli.ErrInputTooLarge` (exit code 1).
3. Write results to `streams.Out` only, and log through the logger the constructor receives, which writes to stderr.
4. Append the command to `CLICommands` in `cmd/internal/compose/factories.go`, which passes the streams. The first command there that
   logs adds a `logger *slog.Logger` parameter to `CLICommands`; `RunCLI` already creates the logger.
5. Test it with fake streams: standard input, file arguments, `-`, the terminal guard, a missing file and the output
   separation, as in `internal/cli/io_test.go`.

### Adding Firefly III Operations

Every operation of `api/firefly-iii/v1.yaml` and `overlay.yaml` is a command; no Go code is written per operation. The
pending list, `exclude-operation-ids` in `api/firefly-iii/operations.yaml`, is empty, and a unit test keeps it so. For
an operation that a new version of the API adds:

1. Replace `v1.yaml` with the new version of the spec, or add the operation to `overlay.yaml` if the spec lacks it.
2. `make generate` adds the operations to `internal/adapter/firefly/client/operations.gen.go`.
3. `go test -tags unit -run TestFireflyCommandsSuite ./cmd/internal/compose/ -update` adds the commands to
   `cmd/internal/compose/testdata/commands.golden`. Review the names and flags in the diff; a name that collides or
   misleads gets an entry in `FireflyVerbOverrides` (`internal/handler/firefly_names.go`).
4. Where the server differs from the spec, add an action to `api/firefly-iii/overlay.yaml` and a test for its effect to
   `internal/adapter/firefly/client/overlay_test.go`.
5. Run the checks of `AGENTS.md` and the e2e suite of the group, `accounts` in this example, against a fresh image
   (`make docker`):

   ```bash
   export E2E_CLI_IMAGE=fireflyiii-cli/firefly:local
   export E2E_FIREFLY_IMAGE=... E2E_POSTGRES_IMAGE=...   # the values in the Makefile
   go test -tags e2e -count=1 -run '^TestFirefly$/^(Setup|spec-routes|spec-params|accounts)$' ./test/e2e/
   ```

The unit and integration tests cover every operation of the table without a change.

### Adding a Setting

1. `cmd/internal/compose/config/internal/const.go`: the default.
2. `cmd/internal/compose/config/internal/env.go`: the environment variable name.
3. `cmd/internal/compose/config/internal/flags.go`: a descriptor function (`Setting[T]` with flag name, usage, the env constant and the default
   constant) and a `Define` line in the `Register*` function of the binary or command.
4. `cmd/internal/compose/config/internal/file.go`: a field with the `yaml` tag equal to the flag name.
5. `cmd/internal/compose/config/model.go`: the field of the effective config.
6. `cmd/internal/compose/config/effective.go`: one `get(l, &dst, file.Field, internal.Descriptor())` call.
7. `cmd/internal/compose/factories.go`: map the field onto the component's options struct.
8. `cmd/internal/compose/config/effective_test.go`: a case in the wiring table of the binary or command.

The unit tests fail until every setting of the CLI and its commands is wired through flag, environment
variable and file, and until flag, env name and YAML key follow the naming convention.

### Adding a CLI Command with Settings

A command without settings needs only its constructor in `internal/cli` (or `internal/handler`) and an entry in
`CLICommands`; `LoadCLI` hands it the raw arguments. A command with settings of its own, using `version` as the
example, needs these steps in `cmd/internal/compose/config`:

1. `cmd/internal/compose/config/internal/const.go`, `cmd/internal/compose/config/internal/env.go`,
   `cmd/internal/compose/config/internal/flags.go`: the default, the env name (`FIREFLY_VERSION_SHORT`) and a
   descriptor (`VersionShort()`) for each setting, as in [Adding a Setting](#adding-a-setting).
2. `cmd/internal/compose/config/internal/flags.go`: a `RegisterVersion(s *Set)` function that calls `Define` for each descriptor of the command.
3. `cmd/internal/compose/config/internal/file.go`: a section struct (`FileVersion`) and a field of that type in `File`, tagged with the command name
   (`yaml:"version"`).
4. `cmd/internal/compose/config/model.go`: a struct for the effective settings (`Version`) and a field for it in `CLIConfig`.
5. `cmd/internal/compose/config/effective.go`: a command name constant (`commandVersion`), a set helper (`versionSet()`), a `loadVersion` function
   that parses the command flags and calls `get`, and a branch for it in `LoadCLI`. Parsing `-h` in `loadVersion`
   turns the call into `help <command>`.
6. `cmd/internal/compose/config/usage.go`: a case for the command name in `CLIUsage`.
7. `cmd/internal/compose/factories.go`: pass the effective settings to the command constructor in `CLICommands`, for
   example `cli.NewVersionCommand(streams, cli.VersionOptions{Short: cfg.Version.Short})`.
8. Tests: in `cmd/internal/compose/config/internal/settings_test.go`, add the command and its register function to `commands()`; the completeness,
   env naming and YAML key tests then cover it. In `cmd/internal/compose/config/effective_test.go`, add a `check` call for its register function in
   `TestEverySettingThroughEverySource` of `CLISuite` with a case for each of its settings.

### Adding Mocks

The template has no mocks. To generate them with mockery v3:

1. Add the tool: `cd tools && go get -tool github.com/vektra/mockery/v3`.
2. Create `internal/mock/.mockery.yaml` with at least one interface; mockery v3 fails on an empty `packages` map:

   ```yaml
   ---
   template: testify
   filename: "{{.InterfaceName}}_mock.gen.go"
   template-data:
     unroll-variadic: true
   packages:
     github.com/mspoeri/fireflyiii-cli/internal/port:
       interfaces:
         UserReader:
       config:
         dir: portmocks
         pkgname: portmocks
   ```

3. Create `internal/mock/generate_test.go`:

   ```go
   //go:build generate

   //go:generate go tool -modfile=../../tools/go.mod github.com/vektra/mockery/v3
   package mock_test
   ```

4. Run `make generate`, then `go mod tidy`, because the `mock` package of testify needs `objx`. Commit the generated
   files.

## CI/CD

Every pull request runs file linting (actionlint, yamllint, markdownlint, shellcheck; the `make lint-*` targets that
run locally), code checks (generated-files diff check, lint, govulncheck, build, unit tests with a coverage summary,
integration tests), the commit message check and computes the release version. The build cross-compiles the release
binaries once (`make dist`, with the release version baked in via ldflags) and packages those same linux binaries into
multi-arch container images (linux/amd64, linux/arm64) on a distroless base. The images do not compile anything, so the
released binaries and the images are the same build. The end-to-end tests (`make images e2e-test`) run against images
packaged from these release binaries for the runner platform; their report is uploaded as the `e2e-test-reports`
artifact. For pull requests from this repository the images are pushed to GHCR as
`ghcr.io/<owner>/<repo>/<app>:tree-<tree-sha>-<version>`. The "PR Passed" job summarizes all checks; require it in the
branch protection rule for main.

The release version is the latest tag bumped by the commits since that tag on main plus the commits of the pull
request: a `!` after the type or a `BREAKING CHANGE:` footer gives a major version, `feat` a minor version, everything
else a patch version. Bodies of commits authored by bots are ignored. To set the version explicitly, add a line
`release-version: vX.Y.Z` at the start of a line in the pull request description (ignored for bot-authored
descriptions). The value must be greater than every existing version tag; an invalid value fails the pull request
checks. The summary of the "Version" job shows the resulting version.

Pull requests are merged with "Rebase and merge" only. All commits of the pull request land on main one by one, and one
push is one release. Every commit of the pull request must have a Conventional Commit subject (`type(scope)!: subject`,
type feat, fix, docs, style, refactor, perf, test, build, ci, chore or revert); the "Commit Messages" job fails
otherwise and lists the offending commits. Merge commits inside a pull request are rejected; rebase the branch instead.
The pull request title does not matter for the version.

Merging is build-once: when a pull request is merged into main, the release workflow takes the binaries and the images
built for that pull request, creates the tag and the GitHub release (binaries for linux and darwin on amd64 and arm64
plus `SHA256SUMS`, generated release notes) and retags the images as `<version>` and `latest` without rebuilding. A
push to main releases only if it is the result of a merged pull request from this repository whose built tree equals
the pushed tree; commits pushed directly to main release nothing. A push to main runs only the release, because the
pull request run that built the tree has already verified it. Keep "require branches to be up to date" enabled. If a
check of the release fails (the "Release" job on main turns red: no green pull request run, tree mismatch, version
taken), nothing is released for that push and the commits stay on main. Re-running the job cannot help, because the
build is fixed. The next merged pull request releases them: its version includes all commits since the last tag, and
its build contains them. To release sooner, merge a small pull request, for example a `chore:` change. A transient
failure while retagging the images or creating the release can be re-run; the job deletes a draft release that a failed
upload left behind. Pull requests from forks are built but not pushed or released. Edits to a merged or closed pull
request do not start new builds.

To update a pull request branch, use "Update with rebase" (not "Update branch", which creates a merge commit that the
"Commit Messages" job rejects) or rebase locally and force-push with lease. For Dependabot pull requests, comment
`@dependabot rebase`.

The commit baked into the binaries and the image revision label (`org.opencontainers.image.revision`) is the head
commit of the pull request. It does not exist on main after a rebase merge, because the rebase creates new commits; the
tree is identical, which the release verifies.

Dependabot checks Go modules (the root module, `tools` and `.github` separately), GitHub Actions, the Docker
base image (pinned to a digest) and the markdownlint-cli2 package weekly. Updates are held back for three days after
publication and grouped by update type (patch, minor, major) per directory, so there are at most three pull requests
per directory and week. Dependency pull requests are merged manually; merging one releases it like any other pull
request (a patch release for the `build(deps)`, `ci(deps)` and `chore(deps)` commit subjects; `build(deps)` for the
root module and the Docker base image, `chore(deps)` for the lint tools).

### One-Time Repository Settings

- Pull requests: allow rebase merging only (disable merge commits and squash merging); enable "Automatically delete
  head branches" if wanted.
- Branch protection or ruleset on `main`: require "PR Passed", require branches to be up to date before merging, and
  require linear history.
- If the repository restricts allowed actions, allow `actions/*` and `docker/*`.
- GHCR packages are private after the first push; change their visibility under Packages, Package settings, if needed.
  Images built for pull requests (`tree-*` tags) are not cleaned up automatically.
- Actions workflow permissions can stay at the default (read); the calling jobs grant the permissions their
  workflows need.
