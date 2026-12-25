# Development

How to build, test and extend `ff3`. Upgrading the Firefly III version and making releases is described in
[Maintenance](maintenance.md).

- [Start](#start)
- [How the code is organized](#how-the-code-is-organized): [Layout](#layout), [Layer Rules](#layer-rules)
- [Checks and tests](#checks-and-tests): [Make Targets](#make-targets), [Mutation Tests](#mutation-tests),
  [End-to-End Tests](#end-to-end-tests), [Linting](#linting), [Container Images](#container-images)
- [Extending the CLI](#extending-the-cli): [Adding a Setting](#adding-a-setting),
  [Adding a Command That Reads Input](#adding-a-command-that-reads-input),
  [Adding a CLI Command with Settings](#adding-a-cli-command-with-settings), [Adding Mocks](#adding-mocks)

Two more documents matter: [AGENTS.md](../AGENTS.md) has the conventions and the list of checks a change must pass,
written for coding agents but valid for everybody (`CLAUDE.md` imports it). [architecture.md](architecture.md) is the
specification; its section 7 is the full contract of the commands.

## Start

You need Git, Make, Docker and the Go version of [go.mod](../go.mod). The end-to-end tests and the
mutation tests also need `jq`, the file linters `npm`, `yamllint` and `shellcheck`.

```sh
make hooks                        # once per clone: activates the pre-commit hook
make build                        # build/bin/ff3
make unit-test integration-test   # fast, without Docker
make lint
make docker e2e-test              # builds the image and tests it against a real Firefly III, about 20 minutes
```

The [pre-commit hook](../.githooks/pre-commit) runs `make lint unit-test`, about 10 seconds, if the commit changes
something that these two read: Go files, `go.mod`, `go.sum`, `tools`, `Makefile`, `.golangci.yaml`, `api` or `testdata`.
Other commits, for example documentation, are not delayed. Three limits:

- It checks the files in the working tree, not the staged ones. Changes that you leave out of the commit can hide or
  cause an error.
- Git does not run it for the commits of `git rebase`, `git cherry-pick` and `git revert`. Run `make lint unit-test`
  once afterwards.
- A branch from before the hook has no `.githooks`, so nothing runs there and nothing warns. Rebase it onto main first.

CI runs both again on every pull request.

To try commands by hand, start a disposable Firefly III. Port 8080 must be free, or set `FIREFLY_PORT`:

```sh
eval "$(make -s firefly-up)"      # sets FIREFLY_URL, FIREFLY_TOKEN and FIREFLY_CRON_TOKEN
make run-ff3 ARGS="about get"
make firefly-down                 # removes it with all its data
```

## How the code is organized

Three ideas explain most of the code:

- **The commands are generated.** Every operation of the Firefly III API is a command. Names, flags and body fields come
  from the API description in `api/firefly-iii`; no Go code is written per operation.
- **Layers.** The core (`internal/domain`) does not know the command line or the API. It talks to the outside through
  interfaces (`internal/port`). Handlers call it from the command line, adapters connect it to Firefly III.
- **One place for settings.** Flags, environment variables and the config file are read only in
  `cmd/internal/compose/config`. Everything else receives plain structs.

### Layout

| Path | Content |
| --- | --- |
| `cmd/ff3` | Entry point: signal context, run function, exit code |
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
| `tools` | golangci-lint, gotestsum, govulncheck, gremlins, oapi-codegen |
| `.github/tools` | CI lint tools: `go.mod` for actionlint (separate because its `go.yaml.in/yaml/v4` version conflicts with oapi-codegen) and `package.json` with its lockfile for markdownlint-cli2 |
| `.github/actions` | Local action that installs Go and restores the caches of the main branch, see [Build caches](maintenance.md#build-caches) |
| `.github/configs` | Configuration of the CI linters only, one file per tool: `actionlint.yaml`, `markdownlint.yaml`, `yamllint.yaml` |
| `.githooks` | Git hooks, activated by `make hooks` |

### Layer Rules

`make lint` checks who may import whom, with `depguard`:

| Package | Must not import | Notes |
| --- | --- | --- |
| `internal/domain` | Everything except the standard library and `internal/port` | See below |
| `internal/port` | `internal/domain`, `internal/adapter`, `internal/handler`, `internal/cli`, `internal/apperror`, `internal/logging` | |
| `internal/adapter` | `internal/domain`, `internal/handler` | Implements ports |
| `internal/handler` | `internal/adapter` | Translates command lines into domain calls. May import `internal/domain`, `internal/port` and `internal/cli` (for the `Command` type) |
| `internal/cli` | `internal/handler` | Infrastructure |

**The domain** has two rules in `.golangci.yaml`:

- `domain-allow` checks the production files against an allow list. To use a library in the domain, add its import path
  there.
- `domain` applies to all files, tests included. It denies `internal/adapter`, `cmd/internal/compose`,
  `internal/handler`, `internal/cli`, `internal/apperror`, `internal/logging`, `net/http` and `database/sql`. Tests may
  use test libraries.

**Settings** stay in `cmd/internal/compose/config`:

- `internal/logging`, `internal/cli`, `internal/domain`, `internal/adapter`, `internal/handler` and `internal/port` must
  not import `flag`. Handlers receive options as plain structs.
- Of these, only `internal/adapter` may import the YAML library (`go.yaml.in/yaml/v3`), because adapters parse the data
  of external systems.
- Only the main (`cmd/ff3/main.go`) may call `os.Getenv`, `os.LookupEnv` or `os.Environ` (`forbidigo`). It passes
  the environment on.

**Packages under `cmd/internal`** can only be imported from below `cmd/`; the Go compiler enforces this.

CLI handlers return `cli.Command` values for `CLICommands`. To forbid a further import, add a `deny` entry to the
`depguard` rules of `.golangci.yaml`.

## Checks and tests

### Make Targets

`make help` lists all targets.

| Target | Purpose |
| --- | --- |
| `hooks` | Activate the pre-commit hook for this clone and its worktrees, see [Start](#start) |
| `generate` | `go generate ./...` |
| `fmt` | Format with golangci-lint (gofmt, gofumpt, goimports) |
| `lint` | golangci-lint, see [Linting](#linting) |
| `lint-fix` | golangci-lint with `--fix` |
| `lint-files` | All file linters below, as in CI |
| `lint-actions`, `lint-yaml`, `lint-markdown`, `lint-shell` | actionlint, yamllint, markdownlint-cli2 and shellcheck; the last three need `yamllint`, `npm` and `shellcheck` installed |
| `unit-test` | Unit tests with race detector; `build/reports/unit-tests.xml`, `build/reports/unit-coverage.out`; fails if the coverage is below 95% (`COVERAGE_MIN` in the `Makefile`) |
| `coverage` | Per-function coverage of the last `unit-test` run without failed tests |
| `mutation-test` | Mutation tests of the unit tests with Gremlins, see [Mutation Tests](#mutation-tests); `build/reports/mutation.json`; fails if the efficacy is below 90% or fewer than 300 mutants were tested (`MUTATION_EFFICACY_MIN` and `MUTATION_TESTED_MIN` in the `Makefile`); needs `jq` |
| `integration-test` | Integration tests with race detector; `build/reports/integration-tests.xml` |
| `e2e-test` | End-to-end tests against the existing `<prefix>/ff3:local` image, without building it, `go test -timeout` from `E2E_TIMEOUT` (default `30m`); `build/reports/e2e-tests.xml`; needs `jq`, see [End-to-End Tests](#end-to-end-tests) |
| `firefly-up`, `firefly-down` | Start the e2e Firefly III with its PostgreSQL on `FIREFLY_PORT` (default 8080) and print `FIREFLY_URL`, `FIREFLY_TOKEN` and `FIREFLY_CRON_TOKEN` exports; remove both containers and their network |
| `vuln` | govulncheck |
| `build` | Host binaries in `build/bin` |
| `dist` | linux and darwin on amd64 and arm64 in `build/dist/<app>_<os>_<arch>` |
| `images` | Container image from the existing linux binaries in `build/dist`, see [Container Images](#container-images) |
| `docker` | `dist` for the requested platform, then `images` |
| `run-ff3` | `go run` with `ARGS="..."` |
| `clean` | Remove `build` |

`VERSION` (default `git describe --tags --always --dirty`) and `COMMIT` (default short SHA) can be overridden:
`make build VERSION=v1.2.3`. They are linked into `internal/version`.

Every test file has a build tag: `unit`, `integration` or `e2e`. Plain `go test` therefore finds no tests. Only unit
tests count towards coverage; integration and e2e tests never feed a coverage report or gate.

### Mutation Tests

Coverage shows which code the unit tests run, not whether they would notice a mistake in it. `make mutation-test` checks
that with [Gremlins](https://github.com/go-gremlins/gremlins): it changes one operator at a time, for example `<` to
`<=`, and runs the unit tests that reach it. A mutant that no test notices has survived. The efficacy is the share of
killed mutants among the killed and survived ones. Generated code and `test` are left out.

- **A survivor is a question, not always a gap.** Some changes make no difference that a test could see. Look at the
  code, and add a test if the change would be a bug. Mutants that time out or are
  stopped at the memory limit count neither as killed nor as survived.
- **It does not find everything.** Gremlins does not delete statements and does not force conditions to true or false.
  An ignored error or wiring that is dropped escapes it, so a high efficacy does not prove that these are tested.
- **"ERROR ... ended by --test-memory-limit" is not a fault** of the code or the run. The mutant used more memory than
  the limit, usually because it loops, and was stopped.
- **Workers.** `MUTATION_WORKERS` defaults to half of the CPUs. Do not write a log into the repository during the run:
  Gremlins then takes the tests for the writer and tests one mutant at a time.

On CI it runs completely on every pull request, and the summary of the job lists the survivors.

### Integration Tests

The integration tests check what unit tests and end-to-end tests cannot: the real parts together, against local servers
that the test controls and that can fail in every way. They need no Docker and take a few seconds.

`ProcessSuite` builds the program itself, so the test cache of Go does not notice changed production code. Always run
it with `-count=1`: `go test -tags integration -race -count=1 ./cmd/ff3/`.

| Suite | Runs | Checks |
| --- | --- | --- |
| `ProcessSuite` in `cmd/ff3` | the program as a process, built with the race detector | servers that fail, stall or send something else; settings from file, environment and flags; batches, uploads and downloads while they run; signals, closed pipes and exit codes |
| `WireSuite` in `cmd/internal/compose` | `RunCLI` in the test process | every request against `v1.yaml` and `overlay.yaml`, read without the generated code |

Rules for a new test:

- It must be able to fail for a reason that a unit test cannot see. Break the production code once to prove it.
- Let the program and the server wait for each other, for example through a channel. Do not sleep; only a test about a
  timeout may let time pass.

### End-to-End Tests

The e2e tests start the container image with the docker CLI and check it from the outside: the commands and their exit
codes, the configuration through `FIREFLY_*` variables, logs on standard error only, and the non-root user. They also
run the `jq` recipes for `--print-fields` of the [scripting guide](scripting.md#change-one-entry-of-a-list), so `jq`
must be installed.

**Always run `make docker e2e-test` together.** `make docker` builds the image and tags it `<prefix>/ff3:local`.
`make e2e-test` alone does not build anything: it tests whatever `:local` points to, which can be out of date. Set
`E2E_CLI_IMAGE` to test another image.

Reports are written to `build/reports`: `e2e-tests.xml` (JUnit) and `e2e-tests.json` (events with the log of every
test).

**Leftovers.** Every test container and network has the label `e2e=fireflyiii-cli`. If a run was killed, remove what is
left. This also hits a test run that is still active:

```sh
docker rm -f $(docker ps -aq --filter label=e2e=fireflyiii-cli)
docker network prune -f --filter label=e2e=fireflyiii-cli
```

**On CI** they run only on pull requests that are ready for review, see [Pull requests](maintenance.md#pull-requests).

**Duration.** The suites run one after another. Two CI runs of practically the same tests took 678 and 927 seconds,
depending on the runner. On CI a fresh instance starts in about 15 seconds, the first one in about 36, and a CLI
container takes about 0.3 seconds. Locally a start takes about 9 seconds with the images present. `make e2e-test`
prints the start-up time of every instance.

**Timeout.** `E2E_TIMEOUT` (default `30m`) is the `go test -timeout` of the run, because Go's default of 10 minutes is
too short. When it fires, the test binary panics with a goroutine dump. The reports are still written, but nothing is
cleaned up. The e2e job in `.github/workflows/pull-request.yaml` has a `timeout-minutes` of 35, above `E2E_TIMEOUT` plus
the setup, because a cancelled job uploads no reports. Raise both together.

#### The Firefly III Under Test

The API tests run against a real Firefly III on PostgreSQL. `E2E_FIREFLY_IMAGE` and `E2E_POSTGRES_IMAGE` in the
`Makefile` pin both images by digest (`fireflyiii/core:version-6.7.23`, `postgres:18.7-alpine`), for CI and local runs
alike.

`TestFirefly` creates a docker network and starts one instance for the whole run, with a PostgreSQL container of its
own. Every suite that needs Firefly III runs inside `TestFirefly` and gets the instance:

| Member | Content |
| --- | --- |
| `networkURL` | `http://<container>:8080`, for the CLI container |
| `hostURL` | A port published on `127.0.0.1`, for the test process |
| `token` | The personal access token |
| `cronToken` | The `STATIC_CRON_TOKEN` for `GET /api/v1/cron/{cliToken}` |
| `cliEnv()` | `FIREFLY_URL` and `FIREFLY_TOKEN` for a CLI container |

Tests that change global state (users, cron jobs, data purge) start an instance of their own with `fresh(t)`.
`runContainer` runs a container on the network with environment variables and piped standard input. For a failed test,
the end of the Firefly III and PostgreSQL logs is printed.

#### How an Instance Starts

`test/e2e/firefly/firefly.sh` starts an instance. The tests and `make firefly-up` both call it. It

1. starts PostgreSQL as `<name>-db` (data in a `tmpfs`, `fsync` off) and waits until `pg_isready` succeeds over TCP;
2. starts Firefly III as `<name>` against it, with `DB_CONNECTION=pgsql`, a fixed `APP_KEY`, a fixed 32-character
   `STATIC_CRON_TOKEN` and `APP_ENV=testing`; the entrypoint migrates the database;
3. waits for `/health`;
4. creates the owner: `php artisan system:create-first-user e2e@example.com` (works only with `APP_ENV=testing`);
5. creates the personal access client: `php artisan passport:client --personal --name=e2e --no-interaction`;
6. creates a token: `php -- e2e@example.com e2e < test/e2e/firefly/personal-access.php` (the image has no tinker);
7. checks the token against `GET /api/v1/about` and prints `FIREFLY_URL`, `FIREFLY_TOKEN` and `FIREFLY_CRON_TOKEN`.

Without `--network`, as in `make firefly-up`, it creates the network `<name>-net`. `firefly.sh down` removes both
containers and that network.

`firefly.sh routes` prints the API routes of a running instance, one `METHOD /v1/path` per line in byte order, with the
parameter names of the server. It pipes `test/e2e/firefly/routes.php` into `php`, because `php artisan route:list` fails
on this image. Tests read the routes with `routes(t)` of an instance. `firefly.sh params` does the same for the
parameters each route reads.

### Linting

`.golangci.yaml` enables all linters (`default: all`), so a linter that a golangci-lint upgrade adds is active at once.
Exceptions:

- A whole linter goes into `linters.disable`, with a reason.
- A rule for tests only goes into `linters.exclusions.rules`. The tests under `test/e2e` have two: `forbidigo` for
  `os.LookupEnv`, because they read the image names from `E2E_CLI_IMAGE` and `E2E_FIREFLY_IMAGE`, and `gosec` G204,
  because they pass test-defined arguments to the docker CLI.
- Production code has only these: the main may read the process environment (`forbidigo`), and `Version` and `Commit` in
  `internal/version` have a `//nolint:gochecknoglobals`, because the linker sets them.

Lint compiles the `unit`, `integration` and `e2e` tag sets together, so test files of different kinds in one package
must not declare the same identifiers.

### Container Images

The `Dockerfile` copies a prebuilt binary from `build/dist/<app>_<os>_<arch>` into a distroless image. There is no Go
toolchain in the image build.

- `make images` packages the existing linux binaries into one image per app in `APPS` (only `ff3`), tagged
  `<prefix>/<app>:<VERSION>`.
- `make docker` first runs `dist` for the requested platforms, then `images`. By default it builds for the architecture
  of the host, on linux, and loads the image into the local daemon.
- The prefix is the last element of the module path. `IMAGE_PREFIX` changes it.

A build for several platforms cannot be loaded and has to be pushed:

```sh
make docker PLATFORM=linux/amd64,linux/arm64 DOCKER_FLAGS=--push IMAGE_PREFIX=ghcr.io/<owner>/<repo>
```

Without make, run `make dist` once and then `docker build .` (`APP` defaults to `ff3`). The image takes the binary
for the platform of the host from `build/dist`.

## Extending the CLI

A new operation of the Firefly III API needs no Go code; see
[Adding Firefly III Operations](maintenance.md#adding-firefly-iii-operations).

### Adding a Setting

`cmd/internal/compose/config` declares all settings and loads them once at start-up. A new one touches these places:

1. `cmd/internal/compose/config/internal/const.go`: the default.
2. `cmd/internal/compose/config/internal/env.go`: the environment variable name.
3. `cmd/internal/compose/config/internal/flags.go`: a descriptor function (`Setting[T]` with flag name, usage, the env
   constant and the default constant) and a `Define` line in the `Register*` function of the binary or command.
4. `cmd/internal/compose/config/internal/file.go`: a field with the `yaml` tag equal to the flag name.
5. `cmd/internal/compose/config/model.go`: the field of the effective config.
6. `cmd/internal/compose/config/effective.go`: one `get(l, &dst, file.Field, internal.Descriptor())` call.
7. `cmd/internal/compose/factories.go`: map the field onto the component's options struct.
8. `cmd/internal/compose/config/effective_test.go`: a case in the wiring table of the binary or command.

Then add a row to the table in the [reference](reference.md#settings).

The unit tests fail until every setting of the CLI and its commands is wired through flag, environment
variable and file, and until flag, env name and YAML key follow the naming convention.

### Adding a Command That Reads Input

1. Write the constructor in `internal/cli` (or in `internal/handler`, if the command calls a domain service) with the
   signature `NewXxxCommand(streams cli.IO, logger *slog.Logger, ...)`. `cli.IO` holds `In`, `Out`, `Err`, whether `In`
   is a terminal and the function that opens files.
2. Read the inputs with `cli.ForEachInput(streams, args, func(name string, r io.Reader) error { ... })`. It treats
   standard input, files and `-` as described in the [reference](reference.md#command-line), closes the files and guards
   the terminal case. A command that holds a whole input in memory adds `cli.WithMaxBytes(n)`; an input that is larger
   fails with `cli.ErrInputTooLarge` (exit code 1).
3. Write results to `streams.Out` only, and log through the logger the constructor receives, which writes to stderr.
4. Append the command to `CLICommands` in `cmd/internal/compose/factories.go`, which passes the streams. The first
   command there that logs adds a `logger *slog.Logger` parameter to `CLICommands`; `RunCLI` already creates the logger.
5. Test it with fake streams: standard input, file arguments, `-`, the terminal guard, a missing file and the output
   separation, as in `internal/cli/io_test.go`.

### Adding a CLI Command with Settings

A command without settings needs only its constructor in `internal/cli` (or `internal/handler`) and an entry in
`CLICommands`; `LoadCLI` hands it the raw arguments. A command with settings of its own, using `version` as the
example, needs these steps in `cmd/internal/compose/config`:

1. `cmd/internal/compose/config/internal/const.go`, `cmd/internal/compose/config/internal/env.go`,
   `cmd/internal/compose/config/internal/flags.go`: the default, the env name (`FIREFLY_VERSION_SHORT`) and a
   descriptor (`VersionShort()`) for each setting, as in [Adding a Setting](#adding-a-setting).
2. `cmd/internal/compose/config/internal/flags.go`: a `RegisterVersion(s *Set)` function that calls `Define` for each
   descriptor of the command.
3. `cmd/internal/compose/config/internal/file.go`: a section struct (`FileVersion`) and a field of that type in `File`,
   tagged with the command name (`yaml:"version"`).
4. `cmd/internal/compose/config/model.go`: a struct for the effective settings (`Version`) and a field for it in
   `CLIConfig`.
5. `cmd/internal/compose/config/effective.go`: a command name constant (`commandVersion`), a set helper
   (`versionSet()`), a `loadVersion` function that parses the command flags and calls `get`, and a branch for it in
   `LoadCLI`. Parsing `-h` in `loadVersion` turns the call into `help <command>`.
6. `cmd/internal/compose/config/usage.go`: a case for the command name in `CLIUsage`.
7. `cmd/internal/compose/factories.go`: pass the effective settings to the command constructor in `CLICommands`, for
   example `cli.NewVersionCommand(streams, cli.VersionOptions{Short: cfg.Version.Short})`.
8. Tests: in `cmd/internal/compose/config/internal/settings_test.go`, add the command and its register function to
   `commands()`; the completeness, env naming and YAML key tests then cover it. In
   `cmd/internal/compose/config/effective_test.go`, add a `check` call for its register function in
   `TestEverySettingThroughEverySource` of `CLISuite` with a case for each of its settings.

### Adding Mocks

There are no mocks yet. To generate them with mockery v3:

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
         FireflyAPI:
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
