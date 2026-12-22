# fireflyiii-cli

Template for Go projects with an HTTP server and a command-line tool, built on the standard library and six
direct dependencies: `go.yaml.in/yaml/v3`, `prometheus/client_golang`, `testify`, and for the OpenAPI example
`getkin/kin-openapi`, `oapi-codegen/runtime` and `oapi-codegen/nethttp-middleware`.

## Contents

- `cmd`: HTTP server with an API listener and an internal listener.
  - API listener (default `:8080`): `ServeMux` routes behind request ID, access log, Prometheus metrics and panic
    recovery middleware; probes `/healthz/live` and `/healthz/ready`. The routes come from an OpenAPI spec with
    generated code and request validation, see [API](#api).
  - Internal listener (default `:9090`): `/metrics` and `/debug/pprof/*`. It exposes process internals and must never
    be reachable from outside the cluster or host.
  - Graceful shutdown on SIGINT and SIGTERM: readiness answers 503 first and the servers keep serving for the
    shutdown delay (default 0), then both listeners drain within the shutdown timeout. A second signal terminates the
    process immediately. A failing listener stops the whole process with a non-zero exit code.
- `cmd`: command dispatcher with the commands `version`, `help` and the example `lines`; commands read files or
  standard input like `cat`, see [CLI](#cli).
- Configuration from flags, environment variables and a YAML file, see [Configuration](#configuration).
- Logging with `log/slog` (`--log-level`, `--log-format`).
- Composition root in `cmd`, empty `internal/port`, `internal/domain` and `internal/adapter`
  packages, and `internal/handler` with one example operation, for a hexagonal layout whose import directions
  `depguard` enforces.
- Build tooling: Makefile, golangci-lint v2 configuration, tools pinned in a separate module, version injection via
  `-ldflags`, unit, integration and end-to-end tests with JUnit reports and unit coverage.

## Layout

| Path | Content |
| --- | --- |
| `cmd`, `cmd/firefly` | Entry points: signal context, run function, exit code |
| `api` | OpenAPI spec (`openapi.yaml`) and the oapi-codegen configuration |
| `internal` | Code generated from the spec (`api.gen.go`), see [API](#api) |
| `cmd` | Composition root: one factory per component; importable from `cmd` only |
| `cmd` | All settings: flags, environment variables, YAML keys and defaults, loaded once |
| `internal` | Error classes the programs map to exit codes |
| `cmd` | Mapping of errors to exit codes, called by the two mains only |
| `internal` | `slog` setup from plain options |
| `internal` | Servers, middleware, probes and readiness, metrics |
| `internal` | Dispatcher and commands |
| `internal` | `Version` and `Commit`, set at link time |
| `internal`, `internal/domain`, `internal/adapter` | Hexagonal layers, see [Layer Rules](#layer-rules) |
| `internal` | Driving adapters of domain components: HTTP handlers and CLI commands, see [Layer Rules](#layer-rules) |
| `tools` | golangci-lint, gotestsum, govulncheck, oapi-codegen, vacuum |
| `.github` | CI lint tools: `go.mod` for actionlint (separate because its `go.yaml.in/yaml/v4` version conflicts with oapi-codegen) and `package.json` with its lockfile for markdownlint-cli2 |
| `.github` | Configuration of the CI linters only, one file per tool: `actionlint.yaml`, `markdownlint.yaml`, `yamllint.yaml` |

`AGENTS.md` holds the conventions for coding agents; `CLAUDE.md` imports it (`@AGENTS.md`). The procedures for
extending the template are in this README.

## Layer Rules

`depguard` (run by `make lint`) enforces the import directions:

- `domain` may import the standard library and `port`, nothing else: the production files of `internal` are
  checked against an allow list (the `domain-allow` rule). Test files may use test libraries. In addition, no domain
  file may import `adapter`, `cmd/internal/compose`, `internal/handler`, `internal/server`, `internal/cli`,
  `internal/apperror`, `internal/logging`, `net/http` or `database/sql`. To allow a library in the domain, add its
  import path to the `allow` list of the `domain-allow` rule in `.golangci.yaml`.
- `port` must not import `domain`, `adapter`, `internal`, `internal/server`, `internal/cli`,
  `internal/apperror` or `internal/logging`.
- `adapter` implements ports and must not import `domain` or `handler`.
- `handler` translates HTTP requests and CLI invocations into domain calls. It may import `domain`, `port` and
  `internal` (for the `Command` type), and it must not import `adapter`. The HTTP API is spec-first: one value
  implements the generated interface for all operations and `NewAPIHTTP` registers it once on the API mux; a domain
  component adds its operations as methods of that value and registers no routes of its own, see [API](#api). CLI
  handlers return `cli.Command` values for `CLICommands`. Options reach a handler as plain structs, never as flags or
  environment variables.
- `internal` and `internal/cli` are infrastructure and must not import `internal/handler`.
- `internal`, `internal/logging`, `internal/cli`, `internal/domain`, `internal/adapter`, `internal/handler` and
  `internal/port` must not import `flag`. Of these, only `internal/adapter` may import the YAML library
  (`go.yaml.in/yaml/v3`), because adapters parse the data of external systems. No package except the two mains
  (`cmd/server/main.go`, `cmd/firefly/main.go`) may call `os.Getenv`, `os.LookupEnv` or `os.Environ` (`forbidigo`). Flags,
  environment variables and the config file are handled in `cmd/internal/compose/config`; only the mains read the
  process environment and pass it on.

Probes and readiness belong to the server lifecycle and stay in `internal`. Readiness that depends on the domain,
for example a database ping, arrives as a checker interface defined in `internal/port`, implemented by an adapter and
injected into the server by compose.

`cmd` can only be imported from below `cmd/`; the Go compiler enforces this. Further forbidden imports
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
   - `api`: `info.contact.url`

   The `Makefile` derives the module path with `go list -m` and needs no change.

   ```sh
   grep -rIl 'github.com/mspoeri/fireflyiii-cli' --exclude-dir=.git . | xargs sed -i '' 's#github.com/mspoeri/fireflyiii-cli#github.com/you/project#g'
   ```

   Use `sed -i` without `''` on GNU systems.
3. Delete what is not needed:
   - No CLI: remove `cmd/firefly`, `internal/cli`, the `*_cli.go` files in `internal/handler`, `RunCLI` and `CLICommands` in
     `cmd/internal/compose`, `firefly` from `APPS` in the `Makefile` and its `run-firefly` target, the `E2E_CLI_IMAGE` variable
     and default in the `Makefile`, `firefly` from the container matrix in `.github/workflows/_container.yaml` and from the
     retag loop in `.github/workflows/_release.yaml`, the CLI suite in `test/e2e`, and `cmd/firefly/main.go` from the
     `forbidigo` exclusion in `.golangci.yaml`.
   - No server: remove `cmd`, `internal/server`, `api`, `internal/handler/api`, `api_http.go`, `greeting_http.go` and
     their tests in `internal/handler`, the server factories and `RunServer` in `cmd/internal/compose`, `server` from
     `APPS` in the `Makefile` and its `run-server` target, the `lint-api` target and its use by `lint`, the
     `E2E_SERVER_IMAGE` variable and default in the `Makefile`, `server` from the container matrix in
     `.github/workflows/_container.yaml` and from the retag loop in `.github/workflows/_release.yaml`, the server suite
     in `test/e2e`, and `cmd/server/main.go` from the `forbidigo` exclusion in `.golangci.yaml`. Remove oapi-codegen
     and vacuum from `tools/go.mod` and the `prometheus/client_golang`, kin-openapi and oapi-codegen dependencies with
     `go mod tidy` in both modules.
   - No hexagonal layers: remove `internal`, `internal/domain`, `internal/adapter`, `internal/handler` and the
     `depguard` rules in `.golangci.yaml`.

   Each binary has its own half in `cmd`. For the CLI: `LoadCLI`, `loadVersion`, `cliSet`,
   `versionSet`, `WriteCLIUsage`, `CLIConfig`, `Version`, `File.Version`, and in `internal/`: `RegisterCLI`,
   `RegisterVersion`, `LogFormatCLI`, `VersionShort`, `DefaultCLILogFormat`, `DefaultVersionShort` and
   `EnvVersionShort`. For the server: `LoadServer`, `serverSet`, `WriteServerUsage`, `ServerConfig`, `Server`, and in
   `internal/`: `RegisterServer`, `LogFormatServer`, the server descriptors and their defaults and env names. Remove
   the matching tests as well. The `ARG APP=server` default in the `Dockerfile` has to name the remaining app.
4. Change the environment variable prefix (default `FIREFLY_`) in every place it is written out: the names in
   `cmd`, the naming-convention test in
   `cmd/internal/compose/config/internal/settings_test.go`, the other tests, comments, this README and `AGENTS.md`
   (`grep -rn --exclude-dir=.git --exclude-dir=build FIREFLY_ .`). Also change the program names to the project's names: the
   `program` constant in `internal/cli/cli.go` and the constants `programServer` and `programCLI` in
   `cmd/internal/compose/config/effective.go`.
5. Replace the short name `fireflyiii-cli`, which appears in the e2e container label (`test`), in the
   OpenAPI `info` of `api/openapi.yaml` and as the `name` in `.github/tools/package.json`. `grep -rn --exclude-dir=.git
   --exclude-dir=node_modules --exclude-dir=build fireflyiii-cli .` lists every remaining place.
6. Update the copyright holder in `LICENSE` (MIT), or replace the license.
7. Run `go mod tidy` in both modules and `make generate fmt lint unit-test integration-test vuln build docker e2e-test`.

## Make Targets

`make help` lists all targets.

| Target | Purpose |
| --- | --- |
| `generate` | `go generate ./...` (API code from the spec) |
| `fmt` | Format with golangci-lint (gofmt, gofumpt, goimports) |
| `lint` | golangci-lint, see [Linting](#linting), and `lint-api` |
| `lint-api` | Lint the OpenAPI spec with vacuum, see [API](#api) |
| `lint-fix` | golangci-lint with `--fix` |
| `lint-files` | All file linters below, as in CI |
| `lint-actions`, `lint-yaml`, `lint-markdown`, `lint-shell` | actionlint, yamllint, markdownlint-cli2 and shellcheck; the last three need `yamllint`, `npm` and `shellcheck` installed |
| `unit-test` | Unit tests with race detector; `build`, `build/reports/unit-coverage.out` |
| `coverage` | Per-function coverage of the last `unit-test` run |
| `integration-test` | Integration tests with race detector; `build` |
| `e2e-test` | End-to-end tests against the container images; `build`, see [End-to-End Tests](#end-to-end-tests) |
| `vuln` | govulncheck |
| `build` | Host binaries in `build` |
| `dist` | linux and darwin on amd64 and arm64 in `build/dist/<app>_<os>_<arch>` |
| `images` | Container image per app from the existing linux binaries in `build`, see [Container Images](#container-images) |
| `docker` | `dist` for the requested platform, then `images` |
| `run-server`, `run-firefly` | `go run` with `ARGS="..."` |
| `clean` | Remove `build` |

`VERSION` (default `git describe --tags --always --dirty`) and `COMMIT` (default short SHA) can be overridden:
`make build VERSION=v1.2.3`. They are linked into `internal`.

Unit tests carry the build tag `unit`, integration tests the tag `integration` and end-to-end tests the tag `e2e`.
Only unit tests count towards coverage; integration and e2e tests never feed a coverage report or gate.

### End-to-End Tests

The e2e tests start the container images with the docker CLI and check their behaviour from the outside: probes,
metrics, configuration through `FIREFLY_*` variables, the non-root user, graceful shutdown and the CLI exit codes. They
need a running Docker daemon. Run `make docker e2e-test` together after any change: `make docker` builds the images and
also tags them as `<prefix>/server:local` and `<prefix>/firefly:local`, and `make e2e-test` does not build images but tests
those `:local` tags by default, whatever image they currently point to, so a run of `make e2e-test` alone can test a
stale image. Set `E2E_SERVER_IMAGE` and `E2E_CLI_IMAGE` to test other images. CI runs `make images e2e-test` against
the binaries of the pull request build that gets released. The JUnit report is written to
`build`.

Every test container carries the label `e2e=fireflyiii-cli`. Leftovers of a killed test run are removed with `docker rm -f
$(docker ps -aq --filter label=e2e=fireflyiii-cli)`.

## Container Images

The `Dockerfile` copies a prebuilt binary from `build/dist/<app>_<os>_<arch>` into a distroless image; there is no Go
toolchain in the image build. `make images` packages the existing linux binaries into one image per app, tagged
`<prefix>/<app>:<VERSION>`. `make docker` runs the `dist` target for the requested platforms first and then `images`.
By default the images are built for the host architecture on linux and loaded into the local daemon. The tag prefix
defaults to the last element of the module path and can be changed with `IMAGE_PREFIX`.

For both architectures, a multi-platform build cannot be loaded and has to be pushed:
`make docker PLATFORM=linux/amd64,linux/arm64 DOCKER_FLAGS=--push IMAGE_PREFIX=ghcr.io/<owner>/<repo>`.
Without make, run `make dist` and then `docker build --build-arg APP=server .`; the image takes the binary for the
host platform from `build`.

## Linting

`.golangci.yaml` enables all linters (`default: all`). An exception goes into `linters.disable` with a reason, and a
rule that applies to tests only goes into `linters.exclusions.rules`. The production exclusions are the process environment ban for the two mains (`forbidigo`) and the two
`//nolint:gochecknoglobals` directives on `Version` and `Commit` in `internal/version`, which the linker sets. A
linter added by a golangci-lint upgrade is active immediately.

The tests under `test` have two exclusions: `forbidigo` for `os.LookupEnv`, because they read the image names
from `E2E_SERVER_IMAGE` and `E2E_CLI_IMAGE`, and `gosec` G204, because they pass test-defined arguments to the docker
CLI.

Lint compiles the `unit`, `integration` and `e2e` tag sets together, so test files of different kinds in one package
must not declare the same identifiers.

## Configuration

Values are resolved in this order, highest first:

1. command-line flags
2. environment variables
3. YAML config file
4. defaults

`cmd` declares all settings and loads them once at start-up: `internal/const.go` holds the
defaults, `internal/env.go` the environment variable names, `internal/flags.go` one descriptor per setting with its flag
name and usage text, and `internal/file.go` the YAML keys. The YAML key of a setting is its flag name. Settings of a CLI command are nested
under the command name. Empty environment variables count as unset.

The config file path comes from `--config` or `FIREFLY_CONFIG`. Without a path no file is read; a path that cannot be read
is an error, as is any key that is not a setting. The server and the CLI read the same file model and ignore the keys
of the other binary.

```yaml
log-level: debug
api-addr: ":8080"
shutdown-timeout: 30s
shutdown-delay: 5s
version:
  short: true
```

### Settings

| Flag | Environment variable | YAML key | Default | Description |
| --- | --- | --- | --- | --- |
| `--config` | `FIREFLY_CONFIG` | | none | Path of the YAML config file |
| `--log-level` | `FIREFLY_LOG_LEVEL` | `log-level` | `info` | `debug`, `info`, `warn` or `error` |
| `--log-format` | `FIREFLY_LOG_FORMAT` | `log-format` | `json` (server), `text` (CLI) | `json` or `text` |

Server only:

| Flag | Environment variable | YAML key | Default | Description |
| --- | --- | --- | --- | --- |
| `--api-addr` | `FIREFLY_API_ADDR` | `api-addr` | `:8080` | API listen address |
| `--internal-addr` | `FIREFLY_INTERNAL_ADDR` | `internal-addr` | `:9090` | Internal listen address (metrics, pprof) |
| `--read-header-timeout` | `FIREFLY_READ_HEADER_TIMEOUT` | `read-header-timeout` | `5s` | Time allowed to read request headers |
| `--read-timeout` | `FIREFLY_READ_TIMEOUT` | `read-timeout` | `15s` | Time allowed to read a request |
| `--write-timeout` | `FIREFLY_WRITE_TIMEOUT` | `write-timeout` | `30s` | Time allowed to write an API response |
| `--internal-write-timeout` | `FIREFLY_INTERNAL_WRITE_TIMEOUT` | `internal-write-timeout` | `2m` | Time allowed to write an internal response; must exceed the longest pprof profile |
| `--idle-timeout` | `FIREFLY_IDLE_TIMEOUT` | `idle-timeout` | `2m` | Keep-alive idle time |
| `--shutdown-delay` | `FIREFLY_SHUTDOWN_DELAY` | `shutdown-delay` | `0s` | Time to keep serving with failing readiness before shutdown starts |
| `--shutdown-timeout` | `FIREFLY_SHUTDOWN_TIMEOUT` | `shutdown-timeout` | `30s` | Time allowed for graceful shutdown |

Command `version`:

| Flag | Environment variable | YAML key | Default | Description |
| --- | --- | --- | --- | --- |
| `--short` | `FIREFLY_VERSION_SHORT` | `version.short` | `false` | Print only the version number |

### CLI

```text
firefly [global flags] <command> [command flags] [args]
```

Global flags are `--config`, `--log-level` and `--log-format`. They must precede the command name. `firefly help` lists the
commands, `firefly help <command>` and `firefly <command> -h` show the help of a command.

Exit codes: 0 success, 1 runtime error, 2 usage error (unknown flag or command, invalid configuration, missing input).

#### Input and Output

Commands that read input follow the convention of `cat`:

```text
cat data.txt | firefly lines  # standard input
firefly lines data.txt other.txt  # files, read in the order given
firefly lines data.txt - other.txt  # "-" stands for standard input
```

Without file arguments a command reads standard input. If standard input would be read but is an interactive terminal,
the command fails with a usage error (exit code 2) and a message instead of waiting for input; `/dev/null` is not
treated as a terminal. A file that cannot be opened is a runtime error (exit code 1) that names the file.

The result of a command goes to standard output and nothing else does, so the output can be piped. Log lines and
diagnostics go to standard error, where the logger writes them (`--log-level`, `--log-format`).

The example command `firefly lines` prints the number of lines of its inputs, a last line without a newline included. It is
deletable: remove `internal` and its tests, and its entry in `CLICommands`.

#### Adding a Command That Reads Input

1. Write the constructor in `internal` (or in `internal/handler`, if the command calls a domain service) with the
   signature `NewXxxCommand(streams cli.IO, logger *slog.Logger, ...)`. `cli.IO` holds `In`, `Out`, `Err`, whether `In`
   is a terminal and the function that opens files.
2. Read the inputs with `cli.ForEachInput(streams, args, func(name string, r io.Reader) error { ... })`. It applies the
   convention above, closes the files and guards the terminal case. A command that holds a whole input in memory adds
   `cli.WithMaxBytes(n)`; an input that is larger fails with `cli.ErrInputTooLarge` (exit code 1).
3. Write results to `streams.Out` only, and log through the logger the constructor receives, which writes to stderr.
4. Append the command to `CLICommands` in `cmd`, which passes the streams and the logger.
5. Test it with fake streams: standard input, file arguments, `-`, the terminal guard, a missing file and the output
   separation, as in `internal` and `internal/cli/io_test.go`.

### Adding a Setting

1. `internal/const.go`: the default.
2. `internal/env.go`: the environment variable name.
3. `internal/flags.go`: a descriptor function (`Setting[T]` with flag name, usage, the env constant and the default
   constant) and a `Define` line in the `Register*` function of the binary or command.
4. `internal/file.go`: a field with the `yaml` tag equal to the flag name.
5. `model.go`: the field of the effective config.
6. `effective.go`: one `get(l, &dst, file.Field, internal.Descriptor())` call.
7. `cmd`: map the field onto the component's options struct.
8. `effective_test.go`: a case in the wiring table of the binary or command.

The unit tests fail until every setting of the server, the CLI and its commands is wired through flag, environment
variable and file, and until flag, env name and YAML key follow the naming convention.

### Adding a CLI Command with Settings

A command without settings needs only its constructor in `internal` (or `internal/handler`) and an entry in
`CLICommands`; `LoadCLI` hands it the raw arguments. A command with settings of its own, using `version` as the
example, needs these steps in `cmd/internal/compose/config`:

1. `internal/const.go`, `internal/env.go`, `internal/flags.go`: the default, the env name (`FIREFLY_VERSION_SHORT`) and a
   descriptor (`VersionShort()`) for each setting, as in [Adding a Setting](#adding-a-setting).
2. `internal/flags.go`: a `RegisterVersion(s *Set)` function that calls `Define` for each descriptor of the command.
3. `internal/file.go`: a section struct (`FileVersion`) and a field of that type in `File`, tagged with the command name
   (`yaml:"version"`).
4. `model.go`: a struct for the effective settings (`Version`) and a field for it in `CLIConfig`.
5. `effective.go`: a command name constant (`commandVersion`), a set helper (`versionSet()`), a `loadVersion` function
   that parses the command flags and calls `get`, and a branch for it in `LoadCLI`. Parsing `-h` in `loadVersion`
   turns the call into `help <command>`.
6. `usage.go`: a case for the command name in `WriteCLIUsage`.
7. `cmd`: pass the effective settings to the command constructor in `CLICommands`, for
   example `cli.NewVersionCommand(streams, cli.VersionOptions{Short: cfg.Version.Short})`.
8. Tests: in `internal/settings_test.go`, add the command and its register function to `commands()`; the completeness,
   env naming and YAML key tests then cover it. In `effective_test.go`, add a `check` call for its register function in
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

## API

The HTTP API is spec-first. The spec `api` declares OpenAPI 3.2.0. Probes (`/healthz/*`), `/metrics` and pprof are not part of the spec. The template
contains one example operation, `GET /v1/greetings/{name}`, with a constrained `name` (pattern, length) and an `Error`
schema for its 400 and 500 responses.

Tool support for 3.2 is partial. vacuum lints a 3.2 document, and oapi-codegen and the validator (kin-openapi v0.154)
accept `openapi: 3.2.0` and handle everything the example uses. kin-openapi rejects some constructs that are new in
3.2: `$self`, `summary`, `kind` and `parent` on tags, `name` on servers, `summary` on responses,
`components.mediaTypes` and the `querystring` parameter location. Keep the spec to features that exist in 3.0 and 3.1
until the libraries support these, or the validation fails when the application starts.

- **Code generation:** `make generate` runs oapi-codegen (configuration in `api`, driver in
  `internal/handler/api/generate.go`) and writes `internal/handler/api/api.gen.go`: models, the strict server interface,
  the route registration for `net/http` and the embedded spec. The generated file is committed; CI fails if generating
  changes anything.
- **Handler:** `NewAPIHTTP` in `internal` takes the one value that implements the generated
  `StrictServerInterface` for every operation (`greetingHTTP` in `greeting_http.go` in the example), registers all routes
  of the spec on the API mux once and puts the request validation middleware (`oapi-codegen/nethttp-middleware`,
  validating against the embedded spec with kin-openapi) in front of them. A request that does not match the spec, for
  example a name that violates the pattern, gets a 400 response with the `Error` body of the spec and never reaches
  the handler. The validation applies to the spec routes only, so probes, metrics and pprof are not affected.
- **Wiring:** the compose factory `GreetingRoutes` returns the registration, and `RunServer` passes it to
  `APIHandler`. The routes run through the middleware chain; the metrics label of a request is the matched pattern
  (`/v1/greetings/{name}`).
- **Spec lint:** `make lint-api` (part of `make lint`) runs vacuum with its recommended ruleset. Errors and warnings
  fail the run; informational findings do not.
- **Coverage:** `*.gen.go` files are removed from the unit coverage profile, because they are generated.

### Adding an Operation

1. Add the path and operation to `api` with an `operationId`, parameter constraints and the `Error`
   schema for failures.
2. Run `make generate` and commit the result. The generated `StrictServerInterface` gains a method.
3. Implement the method on the value that `NewAPIHTTP` receives (`greetingHTTP` in the example; a project with several
   components uses one value that embeds or delegates to their handlers); it calls the domain service and maps the
   result to the generated response types.
4. Run `make lint-api` and add unit tests for the valid and the invalid requests.

### Removing the Examples

Example API: delete the greeting operation from `api`, `internal/handler/greeting_http.go` with its test,
`GreetingRoutes` in `cmd/internal/compose` with its use in `RunServer`, and `TestGreetings` in
`test/e2e/server_test.go`, then run `make generate`. A spec needs at least one operation, so add the first real one
before generating. A project without an HTTP API also removes `api`, `internal/handler/api`, `api_http.go` and its
tests, the `lint-api` target and its use by `lint`, oapi-codegen and vacuum in `tools/go.mod`, and the OpenAPI
libraries (`go mod tidy`).

Example command: delete `internal` with its tests, its entry in `CLICommands` and `TestLines` in
`test/e2e/cli_test.go`.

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
