# Development

How to build, test and change `ff3`. [Architecture](architecture.md) explains the code and how to add settings and
commands. [AGENTS.md](../AGENTS.md) has the checks and rules that every change must follow; it is written for coding
agents and applies to everybody.

## Set up

You need Git, Make, Docker and the Go version of [go.mod](../go.mod). The contract tests, the end-to-end tests and the
mutation tests also need `jq`, the file linters `npm`, `yamllint` and `shellcheck`, the
[summary of a local run](#test-results) Python 3.9 or newer.

```sh
make hooks                        # once per clone: activates the pre-commit hook
make build                        # build/bin/ff3
make unit-test integration-test   # fast, without Docker
make lint
make contract-test                # builds the program and tests it against a real Firefly III, takes several minutes
make docker e2e-test              # builds the image and tests it against a real Firefly III
```

`make help` lists all targets.

The [pre-commit hook](../.githooks/pre-commit) runs `make lint unit-test` if the commit changes something that these two
read. A branch from before the hook has no `.githooks`, so nothing runs there and nothing warns. Rebase it onto main
first.

To try commands by hand, start a disposable Firefly III. Port 8080 must be free, or set `FIREFLY_PORT`:

```sh
eval "$(make -s firefly-up)"      # sets FIREFLY_URL, FIREFLY_TOKEN and FIREFLY_CRON_TOKEN
make run-ff3 ARGS="about get"
make firefly-down                 # removes it with all its data
```

Without these variables, `make run-ff3` uses your own `~/.config/ff3.yaml`, and so your real Firefly III. To leave the
file out, put `--config /dev/null` in front of the command in `ARGS`.

Another `HOME` leaves out the file too, but not the keychain: on macOS, a program with a temporary `HOME` still reaches
your real one. `ff3` opens it whenever the token is the word `keychain`, also from `--token` or `FIREFLY_TOKEN`, and in
`ff3 init`. So try neither with a built binary unless you mean your own keychain.

## Tests

| Tests | Run | Prove |
| --- | --- | --- |
| Unit | Single packages against fakes | Every rule and every error text; the names of the commands; the effect of every overlay action |
| Integration | The program or `RunCLI` against local servers that the test controls | The request, the help and `--print-fields` of every operation; signals, pipes, exit codes; servers that fail or stall |
| Contract | The program against a real Firefly III | That the server behaves as `ff3` expects: every command, the errors of the server, its routes, parameters and search operators |
| End-to-end | The container image against a real Firefly III | That the main journeys work with what is released |

A new test belongs in the lowest of these classes in which it can still fail for its reason:

- Unit: the reason lies in one package. Everything else is a fake.
- Integration: the reason lies in how the layers work together, or in the process itself: signals, pipes, exit codes.
- Contract: the reason is an assumption about Firefly III, which only the real server can disprove. Examples are the
  text of an error of the server, a filter that it applies, or a field that it ignores. A usage error, a help text or a
  refused input needs no contract test, because `ff3` ends there without the server. But if `ff3` refuses an input
  because the server misreads it, a contract test shows that the server does.
- End-to-end: a main journey, or a reason that only the container image can show, such as a mounted file or a signal to
  the first process of a container. These tests stay few: a new command needs a contract test, not a journey.

### Mutation tests

Coverage shows which code the unit tests run, not whether they would notice a mistake in it. `make mutation-test` checks
that with [Gremlins](https://github.com/go-gremlins/gremlins): it changes one operator at a time, for example `<` to
`<=`, and runs the unit tests that reach it. A change that no test notices has survived. CI lists the survivors in the
summary of "PR Passed".

- Not every survivor is a gap: some changes make no difference that a test could see. Add a test if the change would be
  a bug.
- The line `ERROR ... ended by --test-memory-limit` is not a failure of the run: the changed code used too much memory,
  usually because it loops.
- Gremlins does not delete statements and does not force conditions to true or false. So it does not find an error that
  is ignored without a test, or a value that is not passed on.
- Do not write a log into the repository during the run. Gremlins then takes the tests for the writer and tests one
  change at a time.

### Integration tests

`WireSuite` in `cmd/internal/compose` compares every operation with the API description: the request, the help, the
output of `--print-fields`, and the errors for a missing flag and for a value outside an enum. It reads the description
itself and shares no code with the generated client, so it finds what the generator or the adapter gets wrong. What the
description does not say is listed in `help_integration_test.go`, for example which operations need `--yes`.

`ProcessSuite` in `cmd/ff3` runs the program as a process. It builds the program itself, so the test cache of Go does
not notice changed production code. Always run it with `-count=1`:
`go test -tags integration -race -count=1 ./cmd/ff3/`.

Rules for a new test:

- It must be able to fail for a reason that a unit test cannot see. Break the production code once to prove it.
- It must not read your config file or open your [keychain](#keychain). `ProcessSuite` passes only the variables of the
  test to the program; if it needs a `HOME`, use a temporary directory. That protects only the file, not the keychain.
- Let the program and the server wait for each other, for example through a channel. Do not sleep; only a test about a
  timeout may let time pass.

### Tests in a terminal

`ff3 init` works only in a terminal. The tests get one from the program `script`, which macOS and most Linux systems
have. The helpers are `startTerminal` in `cmd/ff3/init_integration_test.go`, for the program itself, and in
`test/e2e/terminal_test.go`, for a container.

- Wait for each question before you answer it. What is typed earlier can be shown, or be lost.
- Press Enter with `\r`, as a keyboard does.
- Send a token with the marks that a terminal puts around pasted text, as `paste` in `terminal_test.go` does. Without
  them, `ff3 init` asks for a [code](architecture.md#terminal-input) first.
- For the texts and branches of the dialogue, a terminal is not needed: `init_test.go` in `internal/handler` and
  `InitWireSuite` in `cmd/internal/compose` pass the answers as lines.

### Contract tests

`make contract-test` builds the program and runs `TestContract` in `test/e2e`. Set `E2E_CLI_BINARY` to test another
binary for this machine, which the target then takes as it is. CI sets it to the linux binary that is
[released](releases.md#from-merge-to-release).

`TestContract` divides the suites among several instances of Firefly III (`contractInstances`), each with its own
PostgreSQL. The suites on different instances run in parallel, those on the same one after another. Which suites share
an instance, and in which order, differs from run to run; the log of each suite names its instance. The time of a suite
in the report includes its wait for an instance. `test/e2e/firefly/firefly.sh` starts the instances, and
`make firefly-up` uses the same script. If a test fails, the end of the logs of all shared instances is printed.

`ff3` runs as a process of your machine, without your environment: it gets only the variables that the test sets, so
your `FIREFLY_*` settings have no effect.

The run fails if the server has not answered every command that is generated from the API description at least once as
the command expects, and names the commands that are missing. A run with exit code 0 counts, or a `--batch` run with a
line that is `ok`; a preview, a help text and `--print-fields` do not. The list of commands is `commands.golden`, which a
unit test compares with the program. It does not have the commands of `tools`, so the check does not notice if one of
them has no test. A command that Firefly III never answers without an error is in `neverAnswered` in
`test/e2e/every-command_test.go`. The check is skipped if a test has failed, or if `-run`, `-skip` or `-testify.m` select
only some of the tests.

The target also runs the few tests of the helpers in `test/e2e`, which need no server. It runs every test that is not an
end-to-end test, see `E2E_TESTS` in the [Makefile](../Makefile), so a new test is never left out.

If a run was killed, remove what is left. This also hits a test run that is still active, of either class:

```sh
docker rm -f $(docker ps -aq --filter label=e2e=fireflyiii-cli)
docker network prune -f --filter label=e2e=fireflyiii-cli
docker volume prune -f --all --filter label=e2e=fireflyiii-cli   # without --all, volumes with a name stay
```

If the run needs more time, read the comment at `CONTRACT_TIMEOUT` in the [Makefile](../Makefile): the limit of the job
in CI has to grow with it.

### Newest Firefly III every night

The workflow [Nightly Contract](../.github/workflows/nightly-contract.yaml) runs the contract tests of main every night
against `fireflyiii/core:latest`, the newest stable release of Firefly III. A failure stops neither a pull request nor
a release:

- If the job "Contract Tests" fails, the new version usually behaves differently than `ff3` or a test expects.
  [Which check reports what](firefly-iii-api.md#which-check-reports-what) helps to find out what has changed.
- If the job "Find Version" fails, the registry did not answer or the tag does not exist, so nothing was tested.

The summary of the run has the version, the failed tests and the command that runs the same image locally. To test the
newest release without a run in CI:

```sh
docker pull fireflyiii/core:latest    # otherwise Docker takes an older one that it already has
make contract-test E2E_FIREFLY_IMAGE=fireflyiii/core:latest
```

- If the newest release is the image in the [Makefile](../Makefile), the tests are skipped, because every pull request
  has run them with it.
- The run fails every night until `ff3` or the tests are changed, or a newer release behaves as before.
- To test another image, for example `fireflyiii/core:develop`, start the workflow under Actions with "Run workflow".
  A run that is started like this never skips the tests.
- GitHub mails a failure to the person who last changed the `cron` line of the workflow, if their notification settings
  allow it. No issue is opened.
- GitHub disables the schedule after 60 days without activity in the repository. Enable it again under Actions.
  From then on, GitHub mails the person who has enabled it.

### End-to-end tests

`make e2e-test` tests the image that is there, which can be out of date; `make docker` builds a new one. Set
`E2E_CLI_IMAGE` to test another image. CI sets it to the image that the pull request run has pushed, which is the one
that is [released](releases.md#from-merge-to-release).

`TestFirefly` runs the journeys against a Firefly III of its own. Each is a suite: the main journeys in
`test/e2e/journey-<name>_test.go`, the default config file in `config-file_test.go` and `ff3 init` in `init_test.go`.
`TestCLISuite` looks at the image without a server. A run can take place at the same time as `make contract-test`.

### Keychain

No test may open the real keychain: it would show a dialog to the developer, or change their entries. So nothing is left
in it after a test run, also after one that was killed.

| Tests | Keychain |
| --- | --- |
| Unit, and `KeychainWireSuite` and `InitWireSuite` in `cmd/internal/compose` | Functions of the test in place of `keyring.Get` and `keyring.Set`, which only `cmd/ff3/main.go` passes on |
| `ProcessSuite` in `cmd/ff3` | None. The program has the real functions, so a test stops `ff3 init` at the question for the token, and never sets the token to `keychain` |
| `TestContract` in `test/e2e` | None. The program has the real functions here too, so a contract test never runs `ff3 init` and never sets the token to `keychain` |
| `InitSuite` in `test/e2e/init_test.go` | A GNOME Keyring in a Debian container, with the program from the image under test. It installs the packages from the Debian mirror, so it needs the internet |

No automatic test covers the keychain of macOS. After an upgrade of `github.com/zalando/go-keyring`, check it by hand on
a Mac. This uses your login keychain, with an entry for a disposable Firefly III:

```sh
make build
eval "$(make -s firefly-up)"
url=$FIREFLY_URL config=$(mktemp -d)/ff3.yaml
printf %s "$FIREFLY_TOKEN" | pbcopy
unset FIREFLY_URL FIREFLY_TOKEN                    # they would win over the file
echo "$url"
build/bin/ff3 --config "$config" init              # type this address, then paste the token
cat "$config"
build/bin/ff3 --config "$config" about get
security delete-generic-password -s ff3 -a "$url"
build/bin/ff3 --config "$config" about get
make firefly-down
```

It worked if `init` reports that the token is in the keychain, the file has the line `token: keychain`, the first
`about get` prints the version, and the second one fails with `the keychain has no token for`.

So far, only `go-keyring` alone has stored, read and deleted an entry on a real Mac. Not tried there yet:

- `ff3 init` with the real keychain, as in the steps above
- A locked keychain, and a dialog that the user cancels. Their exit codes in `internal/adapter/keychain/keychain.go`
  come from the error codes of `security`.
- Ctrl-C while a dialog is open

### Writing contract tests

Each command group has a file `test/e2e/<group>_test.go` with a suite, which `TestContract` runs as the subtest
`TestContract/<group>`. Select groups with an anchored expression, otherwise `budgets` also matches `budget-limits`:

```sh
make build
export E2E_CLI_BINARY="$PWD/build/bin/ff3"
export E2E_FIREFLY_IMAGE=... E2E_POSTGRES_IMAGE=...   # the values in the Makefile
go test -tags e2e -count=1 -run '^TestContract$/^(Setup|budgets)$' ./test/e2e/
```

A contract test calls `ff3`, not only the API, so that a wrong name in the API description fails here. The API is for
creating objects and for checking the result. The rules of this section apply to end-to-end tests too.

Two kinds of tests send the request that they are about without `ff3`:

- `Setup`, which checks the test instance.
- Tests of what the server does with an input that `ff3` refuses: `no-effect` for fields and flags that the server
  ignores, `refused` for values and bodies that it misreads, and single tests of a group, for example of
  `preferences store` without `data`. If such a test fails, the server has changed, and `ff3` may no longer need to
  refuse the input. Name the check in `ff3` that the test justifies.

What `ff3` decides on its own needs no server: the lines of `--batch`, several inputs in one run and the refusal of a
wrong value have unit and integration tests, once for all commands. A contract test of a group does not repeat them.

A command whose only argument is the ID of an object gets a line in `not-found_test.go`, which shows that the server
answers an unknown ID with 404. The commands of `webhooks` are the exception, because the server answers 401: their
cases are in `webhooks_test.go`.

Suites share an instance and its user, so a test must not notice what the others left:

- Give every object a unique name (`randomSuffix()`), and check only objects that the test has created. Do not check the
  length of a list, a total or the first entry.
- For `insight`, `chart` and `summary`, use accounts of your own (`--accounts`) or a period that no other test uses.
  Call `chart get-account-overview` with `--accounts` or `--preselected`, otherwise it creates a preference.
- Never change or delete the owner. Their token is the only login. Tests of `users` create a second user.
- Change link types, currencies and exchange rates only if the test has created them.
- Give an active rule a trigger that matches only transactions of the test. It stays, and it would change those of
  others.
- Create webhooks as inactive, or with a local address that refuses the connection. Firefly III really sends them.

A test of a command that changes the whole instance, such as `data destroy`, `cron get` or `currencies set-primary`,
needs an instance of its own: `fresh(t)`. Search for `fresh(` to see which ones do.

Some objects have no `store` command in a group of their own:

| Object | Comes from |
| --- | --- |
| Available budget | The first budget limit of a month |
| Budget limit | `budgets store-limit` on a budget of the test |
| Object group | `object_group_title` of a bill or a piggy bank |
| Transaction journal | A transaction; `transaction_journal_id` of the split |
| Event of a piggy bank | `piggy-banks update` with another `current_amount` |
| Event of a transaction | `transactions store` with the `piggy_bank_id` of a piggy bank of the test |
| Webhook message and attempt | A triggered webhook; the attempt follows after the answer |

A test of a command checks the exit code and at least one value that it can predict. For errors, check the text or the
`kind` of a batch line. If Firefly III has an error, expect the error, so that the test fails when it is fixed.

## Linting

`.golangci.yaml` enables all linters, so a linter that a golangci-lint upgrade adds is active at once. Every exception
has its reason in that file.

## License texts

The package `internal/licenses` embeds its `LICENSE`, its `NOTICE` and the files in its directory `third_party` in the
program, and `ff3 licenses` prints them. So every release file, image and Homebrew installation contains them.

`LICENSE` exists twice, because GitHub looks for it in the root, and Go embeds only regular files below the package.
Change both together; a unit test compares them.

A module that is compiled into `ff3` for Linux or macOS needs a copy of its license files in
`third_party/<module path>`. If one is missing or differs, the unit test names the directory to copy it from. Check
first that a new license is compatible with the AGPL.

No test notices these changes:

- A module is no longer compiled in: delete its directory.
- A new version of Go changes its license or contains code by others: update `third_party/go`.
- A module contains code under another license. The test compares only the files in the root of a module. Copy a license
  file from a directory below it to the same path in `third_party`, and name a license that is only in the head of a
  source file in `NOTICE`. `github.com/zalando/go-keyring` has both: `internal/shellescape/LICENSE` and
  `keyring_darwin.go`. Look at them when you upgrade it.
- A module has a file `PATENTS`, as those below `golang.org/x` do: copy it too.
- The API description is replaced: write its file name and commit into `NOTICE`.
- `third_party/github.com/oapi-codegen/oapi-codegen/v2` belongs to the generator, whose templates are part of the
  generated client. It is not a linked module.

## Container images

The `Dockerfile` copies a finished binary from `build/dist` into a distroless image. There is no Go toolchain in the
image build. `make docker` builds binary and image for the architecture of the host and loads the image into the local
daemon.

A build for several platforms cannot be loaded and has to be pushed:

```sh
make docker PLATFORM=linux/amd64,linux/arm64 DOCKER_FLAGS=--push IMAGE_PREFIX=ghcr.io/<owner>/<repo>
```

## Pull requests

Every pull request runs the checks above, and "PR Passed" is green if all of them have passed. The checks test exactly
the files that are [released](releases.md) after the merge.

Every commit lands on main as it is, and its type decides the [version](releases.md#version). So each commit is a change
of its own, and corrections belong in the commit that they correct. The title of the pull request does not matter.
[AGENTS.md](../AGENTS.md#pull-requests-and-ci) has the rules and the commands.

### Test results

"PR Passed" has one summary of the run: the results of all suites, and for each suite its tests, grouped by package and
test class, with links to the source. The unit tests also have the coverage and the result of the mutation tests. The
summary does not affect the result of the job.

The lists are collapsed, but the tests of a suite with failures are open. Classes with failed tests come first and show
the output; they are open too, unless more than ten tests of the suite have failed. The first failures of each suite are
also annotations of the run.

- A test with subtests is not counted itself, as in the badge of the README.
- "Did not run" means that the job was skipped, as the contract and end-to-end tests are on a draft. "No report" means
  that it ended without one. "Report incomplete" means that the report cannot be trusted, so it has no totals.
- "Job failed, tests passed" for the contract or end-to-end tests means that the job failed outside the tests, or that
  the report is from an earlier attempt of the run.
- Subtests have no link. A class or method has none if `.github/scripts/test-summary.py` does not find it without doubt.
  It finds suites that `suite.Run(t, …)` starts directly in the test function or in a `t.Run("<group>", …)` of it, and
  their methods, also those of embedded structs of the same package.
- Long output is cut. The artifacts `*-test-reports` of the run have all of it, and the coverage of every function in
  `unit-coverage.txt`. The artifact `mutation-report` has all mutants.

To see the list of a local run:

```sh
GITHUB_REPOSITORY=mspoeri/fireflyiii-cli .github/scripts/test-summary.py list unit > build/unit-tests.md
```

### Drafts

The contract and end-to-end tests are slow, so they run only when the pull request is ready for review. Until then
"PR Passed" is red, even if every other check is green, so that a build without these tests is never released. "Ready
for review" starts a complete new run. Running an old draft run again does not help, because it still counts as a draft.

If the contract or end-to-end tests fail, the pull request becomes a draft again. Push the fix, if one is needed, mark
the pull request ready again and wait for the new run. Do not use "Re-run" on failed jobs or on an older run instead.
Only one run of a pull request is active at a time, so a re-run cancels a newer run, which is the one that counts.

### Updating a branch

Use "Update with rebase", or rebase locally and force-push with lease. "Update branch" creates a merge commit, which is
rejected. For Dependabot, comment `@dependabot rebase`.

### Merging

Use "Rebase and merge", and only when "PR Passed" of the newest run is green. Each merge is a release, also that of an
update by Dependabot.

An edit of the description runs all checks again, because the description can set the version. Wait for that run too.

### Forks

For now, only collaborators can open pull requests. Everybody else opens an
[issue](https://github.com/mspoeri/fireflyiii-cli/issues) instead.

GitHub runs the checks for a first-time contributor only after a maintainer has chosen "Approve workflows to run". A
pull request from a fork is not turned back into a draft, and its merge releases nothing, because its token is
read-only. For the same reason its image is not pushed: the end-to-end job packages one from the binaries of the run.

### Clearing the build cache

Pull requests read the Go caches of main. If a check fails with a build error that has nothing to do with the change,
delete the caches of main under Actions, Caches, and run the check again. The next merge writes new ones.
