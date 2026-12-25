# Maintenance

How to upgrade the Firefly III version, merge pull requests and make releases. For building and testing, see
[Development](development.md).

- [Upgrading the Firefly III version](#upgrading-the-firefly-iii-version)
- [Adding Firefly III operations](#adding-firefly-iii-operations)
- [Pull requests](#pull-requests)
- [Releases](#releases)
- [Dependency updates](#dependency-updates)
- [One-time repository settings](#one-time-repository-settings)

## Upgrading the Firefly III version

Three files describe the API:

| File | Origin |
| --- | --- |
| `api/firefly-iii/v1.yaml` | The spec of Firefly III, byte-identical to a file of [firefly-iii/api-docs](https://github.com/firefly-iii/api-docs). The comment at the top of `client.yaml` names the file and the commit |
| `api/firefly-iii/overlay.yaml` | Corrections, applied when the client is generated: what the server does and the spec lacks or gets wrong |
| `cmd/internal/compose/testdata/commands.golden` | The resulting commands, flags and routes |

`v1.yaml` is never edited, not even for a linter or an obvious mistake, so that a comparison with upstream shows only
the changes of upstream. This compares it with the pinned file. If both are identical, it prints nothing:

```bash
docs=https://raw.githubusercontent.com/firefly-iii/api-docs
pinned=$(sed -nE 's/.*api-docs at commit ([0-9a-f]{40}).*/\1/p' api/firefly-iii/client.yaml)
file=$(grep -oE 'dist/firefly-iii-v[0-9.]+-v1\.yaml' api/firefly-iii/client.yaml)
curl -fsSL "$docs/$pinned/$file" | cmp - api/firefly-iii/v1.yaml
```

### Comparing with a newer spec

Upstream regenerates its files regularly and puts current dates into the examples, so a plain `diff` reports hundreds of
lines without a real change. This replaces every date on both sides first. `docs` is the variable from above:

```bash
norm() { sed -E 's/20[0-9]{2}-[0-9]{2}-[0-9]{2}( @ [0-9:]+)?/DATE/g'; }
new="$docs/<commit>/dist/firefly-iii-v<version>-v1.yaml"
diff <(norm < api/firefly-iii/v1.yaml) <(curl -fsSL "$new" | norm)
```

Take a commit from the history of the repository, not a branch name, so that it can be pinned.

### Steps

1. Read the comparison above. It shows what to expect in the next steps.
2. Replace the file with `curl -fsSL -o api/firefly-iii/v1.yaml "$new"`, unchanged, and update the file name and the
   commit in the comment of `client.yaml`.
3. Set `E2E_FIREFLY_IMAGE` in the `Makefile` to the new server version, with its digest, and `specOperations` in
   `test/e2e/firefly_test.go` to the number of operations in the new spec. The newest spec and the newest
   server often have different versions; both are named in the comments of `overlay.yaml`.
4. Run `make generate` and the `-update` run of
   [Adding Firefly III operations](#adding-firefly-iii-operations), and review the diffs of the generated files and of
   `commands.golden`. A removed or renamed line there breaks the scripts of users.
5. [Check every overlay action](#checking-the-overlay) by hand.
6. Run the checks of [AGENTS.md](../AGENTS.md), `make docker e2e-test` included.
7. Update the version in the [README](../README.md), and the version and the facts in [Known limits](known-limits.md)
   and [API differences](firefly-iii-api.md). The e2e tests expect most of the known server errors, so a fixed one shows
   up as a failed test.

### Which check reports what

| Check | Reports |
| --- | --- |
| `make generate` | An overlay action whose target is gone from the spec; a route that both the spec and the overlay add |
| `TestGolden` (unit) | Commands, flags or routes that were added, removed or renamed |
| `TestCompleteness` (unit) | An operation of the spec or the overlay without a command |
| `TestOverlay` (unit) | An overlay action without its effect in the generated client |
| `WireSuite` (integration) | A request that does not match the spec with the overlay; an overlay target of a form it does not know |
| `spec-routes` (e2e) | Routes that the server has and the spec with the overlay lacks, and the reverse |
| `spec-params` (e2e) | Flags that the server does not read. It does not report parameters that the spec lacks |
| The test of each group (e2e) | Different behaviour: answers, field names, error messages |

The two comparisons with the server run on their own against a fresh image:

```bash
export E2E_CLI_IMAGE=fireflyiii-cli/ff3:local
export E2E_FIREFLY_IMAGE=... E2E_POSTGRES_IMAGE=...   # the values in the Makefile
go test -tags e2e -count=1 -run '^TestFirefly$/^(spec-routes|spec-params)$' ./test/e2e/
```

### Checking the overlay

No check reports that upstream has fixed something that the overlay fixes too. If the new spec has a field that the
overlay adds, both are merged, and `make generate` and all tests pass; the overlay then hides later changes of upstream.
This lists the actions:

```bash
grep -A1 -- '- target:' api/firefly-iii/overlay.yaml
```

1. Look up the target in the new `v1.yaml`. If upstream now has what the action adds or changes, remove the action.
   Run `make generate`: the generated files should not change, except for comments.
2. If upstream still lacks it, check that the server still needs it. [API differences](firefly-iii-api.md) has the
   evidence for each action.
3. If you add or change an action, follow the [rules for the overlay](firefly-iii-api.md#rules-for-the-overlay), and
   add the evidence to that page.

## Adding Firefly III operations

Every operation of `api/firefly-iii/v1.yaml` and `overlay.yaml` is a command; no Go code is written per operation. A
unit test fails if `exclude-operation-ids` in `api/firefly-iii/operations.yaml` excludes one. For an operation that a
new version of the API adds:

1. Replace `v1.yaml` with the new version of the spec, or add the operation to `overlay.yaml` if the spec lacks it.
2. `make generate` adds the operations to `internal/adapter/firefly/client/operations.gen.go`.
3. `go test -tags unit -run TestFireflyCommandsSuite ./cmd/internal/compose/ -update` adds the commands to
   `cmd/internal/compose/testdata/commands.golden`. Review the names and flags in the diff; a name that collides or
   misleads gets an entry in `FireflyVerbOverrides` (`internal/handler/firefly_names.go`).
4. Where the server differs from the spec, add an action to `api/firefly-iii/overlay.yaml` and a test for its effect to
   `internal/adapter/firefly/client/overlay_test.go`.
5. Run the checks of [AGENTS.md](../AGENTS.md). To run only the e2e suite of one group, here `accounts`, against a fresh
   image (`make docker`):

   ```bash
   export E2E_CLI_IMAGE=fireflyiii-cli/ff3:local
   export E2E_FIREFLY_IMAGE=... E2E_POSTGRES_IMAGE=...   # the values in the Makefile
   go test -tags e2e -count=1 -run '^TestFirefly$/^(Setup|spec-routes|spec-params|accounts)$' ./test/e2e/
   ```

The unit and integration tests cover every operation of the table without a change.

## Pull requests

Every pull request runs these checks, a draft all but the last. The job "PR Passed" is green if all of them have passed:

- the file linters: actionlint, yamllint, markdownlint and shellcheck, the same as `make lint-files`;
- the code checks: generated files are up to date, lint, govulncheck, build, unit tests with a coverage summary,
  [mutation tests](development.md#mutation-tests) with a list of the survivors, integration tests;
- the commit messages;
- the release version, shown in the summary of the "Version" job;
- the build of the release binaries and images;
- the end-to-end tests (`make images e2e-test`) against exactly this build. The reports are in the artifact
  `e2e-test-reports`.

### Merging

Use "Rebase and merge" only. All commits land on main one by one, and one push is one release.

GitHub blocks the merge of a pull request with a red "PR Passed" only if a rule for `main` requires
this check, see [One-time repository settings](#one-time-repository-settings). Without the rule, GitHub refuses to merge
drafts, but a ready pull request can be merged while "PR Passed" is red or still running; it is then not released. With
or without the rule, wait for a green "PR Passed" of the newest run before merging.

### Drafts

The end-to-end tests are slow, so they run only when the pull request is ready for review. Until then
"PR Passed" is red, even if every other check is green, so that a build without end-to-end tests is never released.
"Ready for review" starts a complete new run on the same commit. Running an old draft run again does not help, because
it still counts as a draft.

If the end-to-end job fails or times out for any reason, the "Back to Draft" job turns the pull request back into a
draft. Push the fix if one is needed, mark the pull request ready again, and wait for the new run before merging. Do not
re-run the failed jobs instead, and never re-run an older run: it is expected to cancel the current one. A cancelled run
changes nothing. Pull requests from forks stay as they are, because their token is read-only.

### Forks

By default, GitHub runs the checks for a first-time contributor only after a maintainer has chosen "Approve
workflows to run" in the pull request.

### Commit messages

Every commit needs a Conventional Commit subject, `type(scope)!: subject`, with type feat, fix,
docs, style, refactor, perf, test, build, ci, chore or revert. The "Commit Messages" job lists the commits that break
the rule. It also rejects merge commits. The title of the pull request does not matter.

### Updating a branch

Use "Update with rebase", or rebase locally and force-push with lease. "Update branch" creates a
merge commit, which is rejected. For Dependabot, comment `@dependabot rebase`.

### Editing the description

This runs the checks again, on a ready pull request the end-to-end tests too, because the description can set the
version of the build. The release takes the newest run, so wait for it before merging. Edits to a merged or closed pull
request do not start new builds.

## Releases

Every merged pull request is released automatically, except those from forks.

### The version

It is the latest tag, raised by the commits since that tag plus those of the pull request:

| Commit | Raises |
| --- | --- |
| `!` after the type, or a `BREAKING CHANGE:` footer | major |
| `feat` | minor |
| everything else | patch |

The bodies of commits by bots are ignored.

To choose the version yourself, start a line of the pull request description with `release-version: vX.Y.Z`. It must be
greater than every existing version tag, otherwise the checks fail. In descriptions by bots the line is ignored.

### From build to release

The release uses the files that the pull request run has built and tested:

1. The pull request run cross-compiles the binaries once (`make dist`), with the version baked in.
2. It packages the linux binaries into images for linux/amd64 and linux/arm64 on a distroless base, and pushes them as
   `ghcr.io/<owner>/<repo>/<app>:tree-<tree-sha>-<version>`.
3. After the merge, the release workflow takes these binaries and images. It creates the tag and the GitHub release,
   with binaries for linux and darwin on amd64 and arm64, `SHA256SUMS`, `COMMIT` and generated notes, and tags the
   images `<version>` and `latest`.

A push to main releases only if it comes from a merged pull request of this repository and its tree equals the tree that
was built. Rebase the branch onto main before merging, and wait for the new run. Commits pushed directly to main
release nothing. For pull requests from forks, the images are built but not pushed.

A push to main runs the release, the update of the [Homebrew tap](#homebrew-tap) and "Build Caches", but no checks,
because the pull request run has checked the same tree.

The commit shown by `ff3 version` and in the image label `org.opencontainers.image.revision` is the head commit of
the pull request. After a rebase merge it does not exist on main, but its tree is identical. The release has it in the
file `COMMIT`, because it is needed to build the same binaries again:

```bash
make dist VERSION=<tag> COMMIT=<content of COMMIT>   # in a checkout of the tag, with the Go version of the binaries
```

`go version ff3_linux_amd64` shows the Go version of a binary.

### Homebrew tap

The formula is `Formula/ff3.rb` in the public repository
[mspoeri/homebrew-tap](https://github.com/mspoeri/homebrew-tap). After every release the "Homebrew" job writes the
version, asset IDs and checksums of the latest release into it and opens a pull request there, always from the branch
`ff3-update`. The tap checks it and merges it by itself. Everything else in the formula is edited by hand there.

**What the tap checks.** Its workflow `verify.yaml` trusts nothing that the job sends. Each check runs only if the one
before is green, and the ruleset of `main` requires the last one, "Verified":

| Check | Fails unless |
| --- | --- |
| Formula | The pull request is one commit that changes only the nine values. Runs before anything evaluates the formula |
| Release | It is the latest release and immutable, its attestation is valid, and the IDs and checksums are its own. The tag is on `main` here, and a build from it gives the same four files |
| Install | Homebrew installs the formula on Linux, and its test passes |

The logs of the tap are public. The workflow therefore hides the output of the build, and uses no cache or artifact.

**If an update does not arrive,** the release is complete, but Homebrew still installs the previous one.

- The "Homebrew" job is red: run it again. If it reports a line that it could not update, correct the formula first.
- The pull request in the tap is red: read the failed check. After a temporary failure, run it again there. If "Release"
  finds a difference, do not merge: find out first why the release is not what the source gives.
- The pull request is green, but behind `main`: run the "Homebrew" job here again. It builds the branch anew from
  `main`. Do not use "Update branch" on GitHub: the merge commit it adds turns "Formula" red.
- The next release replaces a pull request that is still open.

**Changing anything else in the tap,** for example the workflow or the structure of the formula: open a pull request
from a branch of your own. "Formula" and "Verified" stay red by design, and nothing of it is run. The exception is a
change of `verify.yaml`: GitHub runs the changed version at once, with access to the key of the Reader, so review it
before you push. Test a formula locally with `brew style`, `brew audit` and `brew install`.

Nobody can merge a red pull request, and nobody has a permanent bypass, not even the owner. To merge a reviewed one, give
the owner a bypass in the ruleset "main: verified pull requests only" for this one merge. The ruleset stays active for
everybody else, so also for the Updater:

```bash
bypass() {   # the new list of bypass actors; everything else in the ruleset stays as it is
  gh api repos/mspoeri/homebrew-tap/rulesets/30492662 |
    jq --argjson to "$1" '{name, target, conditions, rules, enforcement, bypass_actors: $to}' |
    gh api --method PUT repos/mspoeri/homebrew-tap/rulesets/30492662 --input - --jq .bypass_actors
}
(
  trap 'bypass "[]"' EXIT   # also if the merge fails or is interrupted
  trap 'exit 130' INT TERM
  bypass '[{"actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "pull_request"}]' &&
    gh pr merge <number> --repo mspoeri/homebrew-tap --admin --rebase \
      --match-head-commit <full SHA of the reviewed commit>
)
gh api repos/mspoeri/homebrew-tap/rulesets/30492662 --jq '{enforcement, bypass_actors}'
```

The last command must show `active` and `[]`; otherwise run `bypass '[]'` again. Never merge a pull request from
`ff3-update` this way.

**The two GitHub Apps.** Both are installed on one repository only:

| App | Installed on | Permissions | Client ID and private key |
| --- | --- | --- | --- |
| Updater | homebrew-tap | Contents and pull requests: write | Here: variable `TAP_UPDATER_CLIENT_ID`, secret `TAP_UPDATER_PRIVATE_KEY` |
| Reader | fireflyiii-cli | Contents and attestations: read | In the tap: variable `REPO_READER_CLIENT_ID`, secret `REPO_READER_PRIVATE_KEY` |

Never give the Updater the permission "Workflows": without it, it cannot change the checks. To replace a key, generate a
new one in the settings of the app, store it with `gh secret set <name> --repo <repository> < <file>`, delete the file,
and delete the old key in the settings of the app.

**If a key may have leaked,** delete it in the settings of the app, which stops new tokens; existing ones end within an
hour. Then create a new one.

- Updater: whoever has it can open, change and close pull requests in the tap, but only merge verified updates. Look
  through its pull requests and releases.
- Reader: whoever has it can read this repository.

**Settings of the tap:**

- Ruleset on `main`: no deletion and no force push, for nobody.
- Ruleset on `main`: only through a pull request, rebase only, up to date, with "Verified" from GitHub Actions green. No
  permanent bypass, not even for the owner. **Without this ruleset, the "Homebrew" job merges unverified.**
- Ruleset on all branches except `main` and `ff3-update`: only the owner can create, change or delete them.
- Ruleset on all tags: nobody can create, change or delete one.
- Actions: only actions by GitHub, pinned to a full commit SHA, with a read-only token by default.
- Pull requests: auto-merge is on, and only collaborators can open them.

Never rename or delete the tap or the account: somebody else could take over the name and with it the installations.

**Later:**

- Every workflow on any branch of this repository can read the key of the Updater, so everybody with write access can. An
  Actions environment that only `main` may use prevents this, but needs GitHub Pro or a public repository. It belongs in
  place before this repository becomes public.
- Once this repository is public, the Reader can go. The formula then needs no token and can use the normal download
  addresses.

### README badges

The numbers in the badges come from the latest release:

- "PR Passed" runs `.github/scripts/badges.sh`, which reads coverage, passed tests and commands from the reports of the
  run and writes them to `badges.json`. A report that is missing, incomplete or has failures turns the check red.
- The release attaches `badges.json`. shields.io reads it from
  `https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badges.json` and draws the badges.
- If the file is missing, the "Release" job warns, and the badges show an error until the next release.

### Build caches

"Build Caches" saves the Go modules, the build cache and the golangci-lint cache on main, one set for the static
analysis and one for the tests. Pull requests read the newest set, but never save one: GitHub would keep it for that
pull request only. The release binaries are built without a cache, and test results are never taken from one.

Without a cache the checks only take longer. A damaged one, for example half extracted, can fail a check with a build
error that has nothing to do with the change. Then delete the caches of `main` under Actions, Caches, and run the check
again. The next merge, or a re-run of the latest "Build Caches", writes new ones.

### If the release fails

- If the "Release" job on main is red because of a check (no green pull request run, different tree, version taken),
  nothing was released. The commits stay on main, and the next merged pull request releases them too. To release sooner,
  merge a small pull request, for example a `chore:` change.
- If the pull request run was not green, you can also re-run the run named in the error message and, once it is green,
  the "Release" job. The tree and the version are still checked, so this only works until a newer version is released.
- After a temporary failure while tagging the images or creating the release, run the job again. It removes a draft
  release that a failed upload left behind.

## Dependency updates

Dependabot checks weekly: the Go modules (the root module, `tools` and `.github/tools` separately), GitHub Actions, the
Docker base image (pinned to a digest) and the markdownlint-cli2 package. It waits three days after a publication and
groups the updates by type (patch, minor, major) per directory, so there are at most three pull requests per directory
and week.

Merge them by hand. Each is a patch release, like any other pull request: the commit subjects are `build(deps)` for the
root module and the Docker base image, `chore(deps)` for the lint tools and `ci(deps)` for GitHub Actions.

## One-time repository settings

- Pull requests: allow rebase merging only (disable merge commits and squash merging); enable "Automatically delete
  head branches" if wanted.
- Branch protection rule or ruleset for `main`: require the status check "PR Passed", require branches to be up to date
  before merging, and require a linear history. GitHub offers only checks that have succeeded in the repository during
  the past seven days. A branch protection rule does not apply to administrators unless "Do not allow bypassing the
  above settings" is on; a ruleset applies to everybody who is not in its bypass list. For the effect, see
  [Merging](#merging).
- If the repository restricts allowed actions, allow `actions/*` and `docker/*`.
- Actions: "Require actions to be pinned to a full-length commit SHA" is on. A workflow with a tag instead fails.
- Releases: "Enable release immutability" is on. The files and the tag of a published release cannot be changed, and
  GitHub attests them; the [Homebrew tap](#homebrew-tap) accepts no other release. It covers only releases after
  v0.4.3.
- A new GHCR package is private, also in a public repository. Make it public once, under Packages, Package settings,
  "Change visibility"; GitHub does not allow changing it back. The visibility applies to all tags, including the images
  built for pull requests (`tree-*`), which are not cleaned up automatically.
- Actions workflow permissions can stay at the default (read); the calling jobs grant the permissions their
  workflows need.
