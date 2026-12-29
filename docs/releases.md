# Releases

Every merged pull request is released automatically, except those from forks.

After a release, the "Homebrew" job in `.github/workflows/push-main.yaml` opens a pull request with the new version in
[mspoeri/homebrew-tap](https://github.com/mspoeri/homebrew-tap). The job finds the binaries by their names in the
release, `ff3_<os>_<arch>`. The tap checks that a rebuild with `make dist` gives the same files, and merges the pull
request by itself. If the update does not arrive, run the job again.

## Version

The version is the latest tag, raised by the commits since that tag plus those of the pull request:

| Commit | Raises |
| --- | --- |
| `!` after the type, or a `BREAKING CHANGE:` footer | major, or minor while the version is 0.x |
| `feat` | minor |
| everything else, also the updates by Dependabot | patch |

A breaking change does not end 0.x: v1.0.0 has to be chosen.

To choose the version yourself, start a line of the pull request description with `release-version: vX.Y.Z`. It must be
greater than every existing version tag. In commits and descriptions by bots, footers and this line are ignored.

## From merge to release

The release contains exactly the files that the pull request run has built and tested. The merge
only publishes them. The steps are:

1. The pull request run builds the binaries with the version in them and puts the linux binaries into an image for
   amd64 and arm64. It pushes the image with the tag `tree-<tree-sha>-<version>`. The contract tests run the linux
   binary, and the end-to-end tests pull the image by its digest. Both use amd64; the arm64 and macOS files are built
   but not run.
2. After the merge, the release workflow looks for the newest run of the pull request. It continues only if the run is
   green, the tree on main equals the tree that was built, and the version is still free.
3. It creates the tag and the GitHub release with the binaries, their checksums and generated notes, and gives the
   image with the digest from that run the tags `<version>` and `latest`. The tag of step 1 does not decide, because
   another run for the same tree and version can move it, for example a re-run of an older one.

This is why a branch must be up to date with main before the merge: otherwise the tree on main is one that nobody has
tested. Commits pushed directly to main release nothing.

`ff3 version` shows the head commit of the pull request. The rebase merge gives the commit another SHA, so it does not
exist on main, but its tree is the same. The release has the SHA in the file `COMMIT`, because it is needed to build the
same binaries again:

```bash
make dist VERSION=<tag> COMMIT=<content of COMMIT>   # in a checkout of the tag, with the Go version of the binaries
```

`go version ff3_linux_amd64` shows the Go version of a binary.

The badges in the README read their numbers from `badges.json` of the latest release. The pull request run writes the
file from its test reports. If it is missing, the badges show an error until the next release.

## Failed release

- If the "Release" job on main is red because of a check (no green pull request run, different tree, version taken),
  nothing was released. The commits stay on main, and the next merged pull request releases them too. To release sooner,
  merge a small pull request, for example a `chore:` change.
- If the pull request run was not green, you can also re-run the run named in the error message and, once it is green,
  the "Release" job. The tree and the version are still checked, so this only works until a newer version is released.
- After a temporary failure while tagging the images or creating the release, run the job again. It removes a draft
  release that a failed upload left behind.

## Repository settings

The release depends on these settings, which are not part of the repository:

- Pull requests: rebase merging only, so that the checked commits are the ones that land on main.
- Ruleset or branch protection for `main`: require the check "PR Passed", an up-to-date branch and a linear history.
  Without it, a ready pull request can be merged while "PR Passed" is red or still running, and is then not released. A
  branch protection rule does not apply to administrators unless "Do not allow bypassing the above settings" is on. A
  ruleset applies to everybody who is not in its bypass list.
- Actions: allow `actions/*` and `docker/*`, pinned to a full commit SHA. Workflow permissions can stay at the default
  (read), because each job asks for what it needs.
- Releases: "Enable release immutability" is on. The files and the tag of a published release cannot be changed, and
  GitHub attests them. The Homebrew tap accepts no other release.
- Packages: a new package is private, also in a public repository. Make it public once with "Change visibility" in its
  settings. GitHub does not allow changing it back. The visibility applies to all tags, including the images of pull
  requests, which are not cleaned up automatically.
