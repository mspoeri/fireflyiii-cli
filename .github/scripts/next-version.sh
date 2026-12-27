#!/usr/bin/env bash
# Prints "version=vX.Y.Z" and "source=computed|override" for a pull request, to be appended to "$GITHUB_OUTPUT".
#
# Usage: next-version.sh <base-ref> <head-ref>
# Environment (optional, untrusted pull request input):
#   PR_BODY   description of the pull request, only used for the override
#
# Override: a line "release-version: vX.Y.Z" in PR_BODY replaces the computed version. The value must be a plain
# version without leading zeros and with at most six digits per part, greater than every existing vX.Y.Z tag.
#
# Computed version: the latest vX.Y.Z tag reachable from <base-ref> is bumped according to the conventional commits
# between that tag and <base-ref> plus the commits of the pull request (<base-ref>..<head-ref>), which land on the
# base branch one by one:
#   breaking change (type!: in a subject or a BREAKING CHANGE: / BREAKING-CHANGE: footer) -> major
#   feat                                                                                  -> minor
#   anything else                                                                         -> patch
# While the latest tag is v0.Y.Z, a breaking change raises the minor version instead: only the override leads to v1.0.0.
# Commit bodies of bot authors are ignored: they quote upstream release notes.
# Without any tag the version is v0.1.0.
set -euo pipefail

base_ref="${1:?usage: next-version.sh <base-ref> <head-ref>}"
head_ref="${2:?usage: next-version.sh <base-ref> <head-ref>}"

fail() {
  echo "Error: $*" >&2
  exit 1
}

for ref in "${base_ref}" "${head_ref}"; do
  git rev-parse --verify --quiet "${ref}^{commit}" >/dev/null || fail "unknown commit '${ref}'"
done
pr_body="${PR_BODY:-}"
pr_body="${pr_body//$'\r'/}"

semver_re='^v(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$'

# Highest of the given versions, one per line on stdin.
highest() {
  sort -V | tail -n 1
}

all_tags=$(git tag --list 'v*' | grep -E "${semver_re}" || true)
highest_tag=$(highest <<<"${all_tags}")

overrides=$(grep -E '^release-version:' <<<"${pr_body}" || true)
if [[ -n "${overrides}" ]]; then
  if [[ "$(wc -l <<<"${overrides}")" -ne 1 ]]; then
    fail "the pull request description contains more than one 'release-version:' line"
  fi
  override="${overrides#release-version:}"
  override="${override#"${override%%[![:space:]]*}"}"
  override="${override%"${override##*[![:space:]]}"}"
  if ! [[ "${override}" =~ ${semver_re} ]]; then
    fail "invalid release-version '${override}', expected the form vX.Y.Z"
  fi
  if [[ -n "${highest_tag}" ]]; then
    top=$(printf '%s\n%s\n' "${highest_tag}" "${override}" | highest)
    if [[ "${top}" != "${override}" || "${override}" == "${highest_tag}" ]]; then
      fail "release-version ${override} must be greater than the latest tag ${highest_tag}"
    fi
  fi
  echo "version=${override}"
  echo "source=override"
  exit 0
fi

last_tag=$(git tag --merged "${base_ref}" --list 'v*' | grep -E "${semver_re}" | highest || true)

if [[ -z "${last_tag}" ]]; then
  version="v0.1.0"
else
  subjects=""
  bodies=""
  for range in "${last_tag}..${base_ref}" "${base_ref}..${head_ref}"; do
    commits=$(git rev-list "${range}")
    while read -r commit; do
      if [[ -z "${commit}" ]]; then
        continue
      fi
      subjects+="$(git show --no-patch --format=%s "${commit}")"$'\n'
      author_email=$(git show --no-patch --format=%ae "${commit}")
      if [[ "${author_email}" != *'[bot]@users.noreply.github.com' ]]; then
        bodies+="$(git show --no-patch --format=%b "${commit}")"$'\n'
      fi
    done <<<"${commits}"
  done

  bump="patch"
  if grep -qE '^feat(\([^)]*\))?:' <<<"${subjects}"; then
    bump="minor"
  fi
  if grep -qE '^[a-z]+(\([^)]*\))?!:' <<<"${subjects}" || grep -qE '^BREAKING[ -]CHANGE: ' <<<"${bodies}"; then
    bump="major"
  fi

  IFS=. read -r major minor patch <<<"${last_tag#v}"
  if [[ "${bump}" == "major" && "${major}" -eq 0 ]]; then
    bump="minor"
  fi
  case "${bump}" in
    major) major=$((major + 1)) minor=0 patch=0 ;;
    minor) minor=$((minor + 1)) patch=0 ;;
    patch) patch=$((patch + 1)) ;;
  esac
  version="v${major}.${minor}.${patch}"
  echo "Last tag ${last_tag}, ${bump} bump" >&2
fi

if grep -qxF "${version}" <<<"${all_tags}"; then
  fail "computed version ${version} already exists as a tag; set 'release-version:' in the pull request description"
fi

echo "version=${version}"
echo "source=computed"
