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
# since that tag in <base-ref> and <head-ref>, which land on the base branch one by one:
#   breaking change (type!: in a subject or a BREAKING CHANGE: / BREAKING-CHANGE: footer) -> major
#   feat                                                                                  -> minor
#   anything else                                                                         -> patch
# While the latest tag is v0.Y.Z, a breaking change raises the minor version instead: only the override leads to v1.0.0.
# Commit bodies of bot authors are ignored: they quote upstream release notes.
# Without any tag the version is v0.1.0.
set -euo pipefail

base_ref="${1:?usage: next-version.sh <base-ref> <head-ref>}"
head_ref="${2:?usage: next-version.sh <base-ref> <head-ref>}"
semver_re='^v(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$'

fail() {
  echo "Error: $*" >&2
  exit 1
}

for ref in "${base_ref}" "${head_ref}"; do
  git rev-parse --verify --quiet "${ref}^{commit}" >/dev/null || fail "unknown commit '${ref}'"
done

# Highest version among the given options of git tag.
highest_tag() {
  git tag --list 'v*' "$@" | grep -E "${semver_re}" | sort -V | tail -n 1 || true
}

highest=$(highest_tag)
last_tag=$(highest_tag --merged "${base_ref}")
body="${PR_BODY:-}"
# "<value>" of each release-version line, so that a line without a value is an error and not ignored
override=$(sed -nE 's/^release-version:[[:space:]]*(.*[^[:space:]])?[[:space:]]*$/<\1>/p' <<<"${body//$'\r'/}")

if [[ -n "${override}" ]]; then
  origin=override
  version="${override:1:-1}"
  # More than one line does not match either
  [[ "${version}" =~ ${semver_re} ]] || fail "invalid release-version '${version}', expected one line vX.Y.Z"
elif [[ -z "${last_tag}" ]]; then
  origin=computed
  version=v0.1.0
else
  origin=computed
  range=("${base_ref}" "${head_ref}" "^${last_tag}")
  subjects=$(git log --format=%s "${range[@]}")
  # The body is indented by one space, so that no line of it can be taken for the line with the author
  bodies=$(git log --format='author %ae%n%w(0,1,1)%b' "${range[@]}" |
    awk '/^author/ { bot = /\[bot\]@users\.noreply\.github\.com$/; next } !bot { print substr($0, 2) }')

  IFS=. read -r major minor patch <<<"${last_tag#v}"
  bump="patch"
  if grep -qE '^feat(\([^)]*\))?:' <<<"${subjects}"; then
    bump="minor"
  fi
  if grep -qE '^[a-z]+(\([^)]*\))?!:' <<<"${subjects}" || grep -qE '^BREAKING[ -]CHANGE: ' <<<"${bodies}"; then
    bump="major"
    if [[ "${major}" -eq 0 ]]; then bump="minor"; fi
  fi
  case "${bump}" in
    major) version="v$((major + 1)).0.0" ;;
    minor) version="v${major}.$((minor + 1)).0" ;;
    patch) version="v${major}.${minor}.$((patch + 1))" ;;
  esac
  echo "Last tag ${last_tag}, ${bump} bump" >&2
fi

if [[ -n "${highest}" && "$(printf '%s\n' "${highest}" "${version}" | sort -V | tail -n 1)" != "${version}" ||
  "${highest}" == "${version}" ]]; then
  fail "version ${version} (${origin}) must be greater than the latest tag ${highest};" \
    "set 'release-version:' in the pull request description"
fi
echo "version=${version}"
echo "source=${origin}"
