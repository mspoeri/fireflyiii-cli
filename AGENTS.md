# Project Instructions

## Commands

- Go changes (including `go.mod` and `test/e2e`) are done when `make generate fmt lint unit-test integration-test
  vuln build` passes, `make generate` changes no file, and `make docker e2e-test` passes; the last one also applies
  to `Dockerfile` changes. CI runs e2e on every pull request. The local run needs Docker; without Docker, say that
  e2e did not run instead of reporting done.
- Changes to workflows, YAML, Markdown or shell scripts also need `make lint-files`, the CI file linters (needs
  `npm`, `yamllint` and `shellcheck`). It lints only tracked YAML and shell files, so `git add` new ones first; new
  Markdown files are linted untracked.
- Every test file carries a build tag (`unit`, `integration` or `e2e`), so plain `go test` finds no tests. One
  package: `go test -tags unit -race ./internal/server/`. One suite method:
  `go test -tags unit -run TestServer -testify.m '^TestValidate$' ./internal/server/`.
- The e2e tests in `test` run the container images. `make e2e-test` does not rebuild them, and every uncommitted
  state shares one `-dirty` image tag, so a stale image passes silently: always run `make docker e2e-test` together.
  One test against given images:
  `E2E_SERVER_IMAGE=<image> E2E_CLI_IMAGE=<image> go test -tags e2e -count=1 -run 'TestServerSuite/TestShutdown' ./test/e2e/`.
- `make fmt` runs gofumpt only; import grouping and the `interface{}` → `any` rewrite are checked by `make lint`.
  `make lint-fix` applies the fixes golangci-lint can make (for example `nlreturn`, `modernize`, `godot`).
- Tools run as `go tool -modfile=tools/go.mod <package>`; the main `go.mod` has no tool dependencies. Add one with
  `cd tools && go get -tool <package>` and a `Makefile` target.

## Decisions

- Dependencies: the standard library, `go.yaml.in/yaml/v3`, `prometheus/client_golang` and `testify`. Ask before
  adding a module to the main `go.mod`. The template has no mocks yet; the mock setup in README "Adding Mocks" is
  approved.
- Domain imports are limited by the depguard rules `domain-allow` (production code: standard library and
  `internal` only) and `domain` (also denies `net/http`, `database/sql` and the other layers, in tests too);
  README "Layer Rules" lists them. A library the domain needs goes into the `allow` list of `domain-allow`, after
  asking.
- Only unit tests count toward coverage: never add `-coverpkg` to an integration or e2e run, never feed their
  coverage into a report or gate, never exclude production code from coverage.
- Settings are resolved only in `cmd`; only the two mains read the process environment.
  Components (`server`, `logging`, `cli`, the hexagonal layers) receive plain structs that compose factories fill.
- Environment variable names are written out in full in `config/internal/env.go`, not derived from flag names.
  `settings_test.go` enforces `FIREFLY_<FLAG>` and `FIREFLY_<COMMAND>_<FLAG>`.
- `internal` holds every driving adapter of a domain component: HTTP handlers and CLI commands. A command
  that belongs to no domain component (like `version`) stays in `internal/cli`.
- Probes and readiness stay in `internal`. Readiness that depends on the domain (a database ping) is a checker
  interface in `internal/port`, implemented by an adapter and injected by compose through a checker field to be
  added to `server.Readiness`; no lint rule enforces this.
- `RunServer` and `RunCLI` build every adapter and domain service eagerly. An adapter that holds a resource is
  closed by the Run function that created it.
- Lint exceptions: a whole linter goes into `linters.disable` with a reason, a single check into that linter's
  `settings`, a test-only exception into `linters.exclusions.rules`. The only production-code exclusion lets the two
  mains read the environment.

## Gotchas

- The package comments of `cmd` and `internal/handler` describe the factory and handler shapes for
  new domain components; the layer packages are empty apart from `doc.go`.
- A new setting touches eight places; README "Adding a Setting" lists them, plus a row in the README settings table.
  The unit tests fail until flag, environment variable and file are wired. A setting type other than `string`,
  `bool` and `time.Duration` needs a member of `SettingValue` and a case in `Define` (`config/internal/flags.go`) and
  in `parseEnv` (`config/effective.go`).
- A CLI command with settings of its own needs further steps in the config package and its tests; README "Adding a
  CLI Command with Settings" lists them.
- Register routes with method and path patterns (`GET /things/{id}`), not by dispatching on `r.URL.Path`: the
  metrics `route` label is the matched pattern's path part, so a catch-all route collapses all requests into one
  label.
- `make lint` compiles the `unit`, `integration` and `e2e` tags together: test files with different tags in one
  package must not declare the same identifier. An untagged test file runs in every test target.
- The app names `server` and `firefly` also live in `Makefile` (`APPS`, `E2E_SERVER_IMAGE`, `E2E_CLI_IMAGE`),
  `.github/workflows/_container.yaml`, `_release.yaml` and `_e2e.yaml`, `test/e2e`, and the `forbidigo` exclusion in
  `.golangci.yaml`; a main missing from `APPS` is silently not built or released. README "Adopting the Template"
  lists the places for renaming the module path or the `FIREFLY_` prefix.

## Code Rules

- `_ = x.Close()` fails (`errcheck` `check-blank`); only `fmt.Fprint*` and `(http.ResponseWriter).Write` are exempt.
- No named results (`nonamedreturns`). By convention, not lint, the doc comment names the returned values, and since
  a deferred `Close` can then only log its error, code closes explicitly where the error must reach the caller.
- Production code returns sentinel errors or wraps with `fmt.Errorf("<context>: %w", err)`: no `errors.New` inside
  functions, no `fmt.Errorf` without `%w` (`err113`). Errors from packages outside the module are wrapped
  (`wrapcheck`).
- Factories and constructors return concrete types, not interfaces or type parameters (`ireturn`); a generic helper
  writes through a pointer, like `get` in `config/effective.go`.
- No `fmt.Print*`, `print`, `println` (`forbidigo`): write to an injected `io.Writer` or the logger.
- Every package has exactly one `// Package <name>` comment; exported declarations have doc comments; standard-library
  identifiers in doc comments are doc links such as `[os.ReadFile]` (`godoclint`).
- In testify suites: `s.Require()` for error assertions, never `s.Assert().X`; suite helpers call `s.T().Helper()`
  (`testifylint`).

## Pull Requests and CI

- Pull requests are merged with "Rebase and merge", so every commit lands on `main` as written. CI rejects a pull
  request with a merge commit or with a commit subject that is not `type(scope)!: subject`, with type `feat`, `fix`,
  `docs`, `style`, `refactor`, `perf`, `test`, `build`, `ci`, `chore` or `revert` (scope and `!` optional; reword a
  `git revert` subject to `revert: …`). Keep branches current by rebasing, not by merging the base branch in (the
  default of GitHub's "Update branch").
- Each commit is one logical change. An unrelated bug found while working gets its own `fix:` commit instead of
  going into the feature commit.
- A correction to a commit already in the branch (review feedback, own mistake) is folded into that commit:
  `git commit --fixup=<sha>`, then `git fetch origin <base>` (fetching only the base keeps the lease check intact),
  `GIT_SEQUENCE_EDITOR=: git rebase -i --autosquash origin/<base>` (runs without an editor) and
  `git push --force-with-lease`. CI rejects any `fixup!` or `squash!` commit left in the branch.
- The release version comes from the commits since the last tag plus the pull request's commits: `feat` minor,
  `type!:` or a `BREAKING CHANGE:` / `BREAKING-CHANGE:` footer major, anything else patch. A line
  `release-version: vX.Y.Z` in the pull request description overrides it, unless a bot account opened the pull
  request.
- Workflows use only `actions/*` and `docker/*` actions (repository Actions policy), each pinned to a full commit SHA.
- Lint rules that are easy to miss: YAML files start with `---` and stay within 120 characters; fenced code blocks in
  Markdown need a language, and table delimiter rows are spaced like the header row (`| --- | --- |`).
