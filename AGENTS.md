# Project Instructions

## Commands

- Run `make hooks` once per clone: the pre-commit hook then runs `make lint unit-test` for every commit that affects
  them. Never bypass it with `--no-verify`. It checks the working tree, not the index. Git does not run it for the
  commits of `git rebase`, `git cherry-pick` and `git revert`: run both once afterwards, and also when you report
  changes as done without committing.
- Go changes (including `go.mod` and `test/e2e`) are done when the hook passes, `make generate fmt integration-test
  vuln build` passes, `make generate` changes no file, and `make docker e2e-test` passes; the last one also applies
  to `Dockerfile` changes. CI runs e2e only on pull requests that are ready for review, not on drafts, and
  turns the pull request back into a draft when they fail. The local run needs Docker; without Docker, say that e2e
  did not run instead of reporting done.
- Changes to workflows, YAML, Markdown or shell scripts also need `make lint-files`, the CI file linters (needs
  `npm`, `yamllint` and `shellcheck`). It lints only tracked YAML and shell files, so `git add` new ones first; new
  Markdown files are linted untracked.
- Every test file carries a build tag (`unit`, `integration` or `e2e`), so plain `go test` finds no tests. One
  package: `go test -tags unit -race ./internal/cli/`. One suite method:
  `go test -tags unit -run TestCLI ./internal/cli/ -testify.m '^TestRun$'`.
- The e2e tests in `test` run the container image. `make e2e-test` does not rebuild it, and every uncommitted
  state shares one `-dirty` image tag, so a stale image passes silently: always run `make docker e2e-test` together.
  One test against a given image:
  `E2E_CLI_IMAGE=<image> go test -tags e2e -count=1 -run 'TestCLISuite/TestCommands' ./test/e2e/`.
- `make fmt` runs gofmt, gofumpt and goimports. `make lint` also reports what they would change.
  `make lint-fix` applies the fixes golangci-lint can make (for example `nlreturn`, `modernize`, `godot`).
- Tools run as `go tool -modfile=tools/go.mod <package>`; the main `go.mod` has no tool dependencies. Add one with
  `cd tools && go get -tool <package>` and a `Makefile` target.

## Decisions

- Dependencies: the standard library, `go.yaml.in/yaml/v3`, `testify` and `github.com/oapi-codegen/runtime` (for
  `internal/adapter/firefly` only; it brings `google/uuid` and `apapsch/go-jsonmerge/v2` as indirect modules). Ask
  before adding a module to the main `go.mod`. There are no mocks yet; the mock setup in
  docs/development.md "Adding mocks" is approved.
- Domain imports are limited by the depguard rules `domain-allow` (production code: standard library and
  `internal/port` only) and `domain` (also denies `net/http`, `database/sql` and the other layers, in tests too);
  docs/development.md "Layer rules" lists them. A library the domain needs goes into the `allow` list of
  `domain-allow`, after asking.
- Only unit tests count toward coverage: never add `-coverpkg` to an integration or e2e run, never feed their
  coverage into a report or gate, never exclude production code from coverage. `make unit-test` fails below
  `COVERAGE_MIN` (95%, `Makefile`): add tests instead of lowering it.
- Settings are resolved only in `cmd`; only the main reads the process environment.
  Components (`logging`, `cli`, the hexagonal layers) receive plain structs that compose factories fill.
- Environment variable names are written out in full in `config/internal/env.go`, not derived from flag names.
  `settings_test.go` enforces `FIREFLY_<FLAG>` and `FIREFLY_<COMMAND>_<FLAG>`.
- `internal` holds every driving adapter of a domain component: the CLI commands. A command
  that belongs to no domain component (like `version`) stays in `internal/cli`.
- `RunCLI` builds every adapter and domain service eagerly. An adapter that holds a resource is closed by the Run
  function that created it.
- Lint exceptions: a whole linter goes into `linters.disable` with a reason, a single check into that linter's
  `settings`, a test-only exception into `linters.exclusions.rules`. The only production-code exclusion lets the
  main read the environment.

## Gotchas

- The package comments of `cmd/internal/compose` and `internal/handler` describe the factory and handler shapes for
  new domain components; the `firefly` files of each layer are the example.
- Firefly III commands are generated from the spec and the overlay: a change to either needs `make generate` and the
  `-update` run of the golden test; docs/maintenance.md "Adding Firefly III operations" has the steps.
  `api/firefly-iii/v1.yaml` is upstream's file and is never edited, not even for a linter; docs/maintenance.md
  "Upgrading the Firefly III version" replaces it.
- Hand-written code never goes into `internal/adapter/firefly/client`: it holds generated code only, and `cyclop`
  counts generated functions in the average complexity of a package.
- A new setting touches eight places; docs/development.md "Adding a setting" lists them, plus a row in the
  settings table of docs/reference.md.
  The unit tests fail until flag, environment variable and file are wired. A setting type other than `string`,
  `bool` and `time.Duration` needs a member of `SettingValue` and a case in `Define` (`config/internal/flags.go`) and
  in `parseEnv` (`config/effective.go`).
- A CLI command with settings of its own needs further steps in the config package and its tests; docs/development.md
  "Adding a CLI command with settings" lists them.
- `make lint` compiles the `unit`, `integration` and `e2e` tags together: test files with different tags in one
  package must not declare the same identifier. An untagged test file runs in every test target.
- The app name `ff3` also lives in `Makefile` (`APPS`, `E2E_CLI_IMAGE`), `Dockerfile` (`APP`),
  `.github/workflows/_container.yaml` and `_release.yaml`, `test/e2e`, and the `forbidigo` exclusion in
  `.golangci.yaml`; a main missing from `APPS` is silently not built or released.
- The Homebrew formula is in `mspoeri/homebrew-tap`; the `homebrew` job in `push-main.yaml` opens a pull request there
  after a release and finds the lines by the release file names `ff3_<os>_<arch>`. The tap builds the release again with
  `make dist` and compares the bytes: a change of that target, its variables or its output directory can break it.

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
