# Project Instructions

## Read Before You Change

- Go code in `cmd` or `internal`, also a new setting, command or mock: docs/architecture.md.
- `api/firefly-iii`, generated code, or the Firefly III version: docs/firefly-iii-api.md.
- Tests, or a pull request: docs/development.md.
- The release workflows, or `make dist`: docs/releases.md.
- Anything that a user sees: docs/reference.md, docs/scripting.md and docs/known-limits.md, which must stay true.

## Commands

- Run `make hooks` once per clone: the pre-commit hook then runs `make lint unit-test` for every commit that affects
  them. Never bypass it with `--no-verify`. It checks the working tree, not the index. Git does not run it for the
  commits of `git rebase`, `git cherry-pick` and `git revert`: run both once afterwards, and also when you report
  changes as done without committing.
- Go changes (including `go.mod` and `test/e2e`) are done when the hook passes, `make generate fmt integration-test vuln
  build` passes, `make generate` changes no file, and `make contract-test docker e2e-test` passes; `Dockerfile` changes
  need only `make docker e2e-test`. The contract and e2e tests need Docker; without Docker, say that they did not run
  instead of reporting done. CI runs both only on pull requests that are ready for review, not on drafts, and turns
  the pull request back into a draft when one of them fails.
- Changes to workflows, YAML, Markdown or shell scripts also need `make lint-files`, the CI file linters (needs
  `npm`, `yamllint` and `shellcheck`). It lints only tracked YAML and shell files, so `git add` new ones first; new
  Markdown files are linted untracked.
- Every test file carries a build tag (`unit`, `integration` or `e2e`), so plain `go test` finds no tests. One
  package: `go test -tags unit -race ./internal/cli/`. One suite method:
  `go test -tags unit -run TestCLI ./internal/cli/ -testify.m '^TestRun$'`.
- `test/e2e` holds two classes with the tag `e2e`: `TestContract` runs `ff3` as a program, which `make contract-test`
  builds; `TestFirefly` and `TestCLISuite` run the container image. docs/development.md "Tests" says where a test
  belongs.
- The e2e tests run the container image. `make e2e-test` does not rebuild it, and every uncommitted
  state shares one `-dirty` image tag, so a stale image passes silently: always run `make docker e2e-test` together.
  One test against a given image:
  `E2E_CLI_IMAGE=<image> go test -tags e2e -count=1 -run 'TestCLISuite/TestCommands' ./test/e2e/`.
- `make fmt` runs gofmt, gofumpt and goimports. `make lint` also reports what they would change.
  `make lint-fix` applies the fixes golangci-lint can make (for example `nlreturn`, `modernize`, `godot`).
- Tools run as `go tool -modfile=tools/go.mod <package>`; the main `go.mod` has no tool dependencies. Add one with
  `cd tools && go get -tool <package>` and a `Makefile` target.

## Decisions

- Dependencies: the standard library, `go.yaml.in/yaml/v3`, `testify`, `github.com/oapi-codegen/runtime` (for
  `internal/adapter/firefly` only; it brings `google/uuid` and `apapsch/go-jsonmerge/v2` as indirect modules),
  `github.com/zalando/go-keyring` (in production code for `cmd/ff3` and `internal/adapter/keychain` only; it brings
  `godbus/dbus/v5` and `danieljoos/wincred` as indirect modules) and `golang.org/x/term` (for `internal/cli` only; it
  brings `golang.org/x/sys`). Ask before adding a module to the main `go.mod`. There are no mocks yet; the mock setup in
  docs/architecture.md "Adding a mock" is approved. A module that is compiled into `ff3` also needs its license files in
  `internal/licenses/third_party`; docs/development.md "License texts" has the steps.
- Domain imports are limited by the depguard rules `domain-allow` (production code: standard library and
  `internal/port` only) and `domain` (also denies `net/http`, `database/sql` and the other layers, in tests too);
  docs/architecture.md "Layer rules" explains them. A library the domain needs goes into the `allow` list of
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

- `ff3` on the host reads the real `~/.config/ff3.yaml` of the user: put `--config /dev/null` in front of the command
  when you try something.
- A temporary `HOME` does not keep `ff3` away from the real macOS keychain. Without the consent of the user, never run
  a built `ff3` with the token `keychain` (flag, variable or file), `ff3 init`, or the manual check after a `go-keyring`
  upgrade (docs/development.md "Keychain"). No test may open the real keychain: only the main passes on `keyring.Get`
  and `keyring.Set`.
- The package comments of `cmd/internal/compose` and `internal/handler` describe the factory and handler shapes for
  new domain components; the `firefly` files of each layer are the example.
- Firefly III commands are generated from the spec and the overlay: a change to either needs `make generate` and the
  `-update` run of the golden test; docs/firefly-iii-api.md "Keeping the CLI in sync with the API" has the steps.
  `api/firefly-iii/v1.yaml` is upstream's file and is never edited, not even for a linter; docs/firefly-iii-api.md
  "Upgrading to a new version" replaces it.
- Hand-written code never goes into `internal/adapter/firefly/client`: it holds generated code only, and `cyclop`
  counts generated functions in the average complexity of a package.
- A new setting touches several files and docs/reference.md; docs/architecture.md "Adding a global setting" and "Adding
  a setting of one command" list them. Only a case in
  `factories_test.go` notices a value that `factories.go` does not pass on.
- `make lint` compiles the `unit`, `integration` and `e2e` tags together: test files with different tags in one
  package must not declare the same identifier. An untagged test file runs in every test target.
- The app name `ff3` also lives in `Makefile` (`APP`, `E2E_CLI_IMAGE`), `Dockerfile`,
  `.github/workflows/_container.yaml`, `_verify-contract.yaml` and `_release.yaml`, `test/e2e`, and the `forbidigo`
  exclusion in `.golangci.yaml`.
- The Homebrew tap depends on the release file names `ff3_<os>_<arch>` and repeats `make dist` to compare the bytes: a
  change of that target, its variables or its output directory can break it (docs/releases.md).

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
- The commit types decide the release version: `feat` minor, `type!:` or a `BREAKING CHANGE:` / `BREAKING-CHANGE:`
  footer major (minor while the version is 0.x), anything else patch; docs/releases.md "Version" has the override.
- Workflows use only `actions/*` and `docker/*` actions (repository Actions policy), each pinned to a full commit SHA.
- Lint rules that are easy to miss: YAML files start with `---` and stay within 120 characters; fenced code blocks in
  Markdown need a language, and table delimiter rows are spaced like the header row (`| --- | --- |`).
