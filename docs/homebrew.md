# Homebrew tap

The formula of `ff3` is in the public repository [mspoeri/homebrew-tap](https://github.com/mspoeri/homebrew-tap). After
every release, the "Homebrew" job in `.github/workflows/push-main.yaml` opens a pull request there with the new version,
always from the branch `ff3-update`. The tap checks it and merges it by itself.

## What the checks guarantee

The tap checks every update itself. "Verified", which the ruleset of the tap requires, is green only if

- the pull request is a single commit that changes nothing but the version, asset IDs and checksums. This is checked
  before anything evaluates the formula, because a formula is a program;
- they belong to the latest release, which is immutable and attested by GitHub;
- the tag of the release is on `main` of this repository, and a build from it gives the same files;
- Homebrew installs the formula on Linux, and its test passes.

The build is repeated with `make dist`, so a change of that target can turn "Release" red. The logs of the tap are
public. Therefore the workflow hides the output of the build and uses no cache or artifact.

## If an update does not arrive

The release is complete, but Homebrew still installs the previous one.

- The "Homebrew" job is red: run it again. If it reports a line that it could not update, correct the formula first.
- The pull request in the tap is red: read the failed check. After a temporary failure, run it again there. If "Release"
  finds a difference, do not merge: find out first why the release is not what the source gives.
- The pull request is green, but behind `main`: run the "Homebrew" job here again. It builds the branch anew. Do not use
  "Update branch" on GitHub: the merge commit it adds turns "Formula" red.

The next release replaces a pull request that is still open.

## Changing the tap

For any other change, open a pull request from a branch of your own. It stays red by design, and none of its code is
run. The exception is a change of `verify.yaml`: GitHub runs the changed version at once, with access to the key of the
Reader, so review it before you push. Test a formula locally with `brew style`, `brew audit` and `brew install`.

Nobody can merge a red pull request, not even the owner. To merge a reviewed one, see
[Merging a change of the tap](#merging-a-change-of-the-tap).

## Access

Two GitHub Apps connect the repositories. Each is installed on one of them only:

| App | Installed on | Permissions | Client ID and private key |
| --- | --- | --- | --- |
| Updater | homebrew-tap | Contents and pull requests: write | Here: variable `TAP_UPDATER_CLIENT_ID`, secret `TAP_UPDATER_PRIVATE_KEY` |
| Reader | fireflyiii-cli | Contents and attestations: read | In the tap: variable `REPO_READER_CLIENT_ID`, secret `REPO_READER_PRIVATE_KEY` |

Never give the Updater the permission "Workflows": without it, it cannot change the checks.

Every workflow on any branch of this repository can read the key of the Updater, so everybody with write access to this
repository can too.

### Replacing a key

1. Generate a new key in the settings of the app.
2. Store it with `gh secret set <name> --repo <repository> < <file>`, and delete the file.
3. Delete the old key in the settings of the app.

If a key may have leaked, delete it first. This stops new tokens; existing ones end within an hour. With the key of the
Updater, somebody can open, change and close pull requests in the tap, but only merge verified updates. Look through its
pull requests and releases. With the key of the Reader, somebody can read this repository.

## Settings of the tap

- Ruleset on `main`: only through a pull request, rebase only, up to date, with "Verified" from GitHub Actions green,
  and no permanent bypass. **Without this ruleset, the "Homebrew" job merges unverified.**
- Ruleset on `main`: no deletion and no force push, for nobody.
- Ruleset on all branches except `main` and `ff3-update`: only the owner can create, change or delete them.
- Ruleset on all tags: nobody can create, change or delete one.
- Actions: only actions by GitHub, pinned to a full commit SHA, with a read-only token by default.
- Pull requests: auto-merge is on, and only collaborators can open them.

Never rename or delete the tap or the account: somebody else could take over the name and with it the installations.

## Merging a change of the tap

This gives the owner a bypass in the ruleset "main: verified pull requests only" for one merge. The ruleset stays active
for everybody else, so also for the Updater:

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
