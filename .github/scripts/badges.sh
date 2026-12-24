#!/usr/bin/env bash
# Prints the values of the README badges as JSON, for example
#   {"coverage":"97.5%","tests":"2448 passed","commands":"248"}
#   coverage   unit test coverage as in the coverage summary
#   tests      passed unit, integration and e2e tests; a test with subtests is not counted itself, nor is a skipped one
#   commands   commands for the Firefly III API, without version and help
#
# Usage: badges.sh, from the root of the repository, after the unit, integration and e2e tests wrote their reports
#
# Fails if a report is missing, incomplete or contains a failure, so that no wrong number is published.
set -euo pipefail

reports=build/reports

fail() {
  echo "Error: $*" >&2
  exit 1
}

# Coverage of a Go cover profile, with the calculation and rounding of "go tool cover -func".
coverage() {
  awk '
    NR == 1 { if ($1 != "mode:") exit 1; next }
    NF != 3 || $2 $3 !~ /^[0-9]+$/ { broken = 1 }
    { statements[$1] = $2; if ($3 > 0) covered[$1] = 1 }
    END {
      for (block in statements) { total += statements[block]; if (block in covered) hit += statements[block] }
      if (broken || total == 0) exit 1
      printf "%.1f", 100 * hit / total
    }' "$1"
}

# Passed test cases without subtests in a JUnit report of gotestsum, which writes one element per line.
tests() {
  awk '
    function attribute(name) {
      if (!match($0, " " name "=\"[^\"]*\"")) return ""
      return substr($0, RSTART + length(name) + 3, RLENGTH - length(name) - 4)
    }
    /^<testsuites / { expected = attribute("tests"); bad = attribute("failures") + attribute("errors") }
    /^[ \t]*<testcase / { current = attribute("classname") "\t" attribute("name"); cases[current] = 1; seen++ }
    /^[ \t]*<skipped/ { skipped[current] = 1 }
    /^[ \t]*<(failure|error)[ >]/ { bad++ }
    /^<\/testsuites>/ { complete = 1 }
    END {
      if (!complete || expected !~ /^[0-9]+$/ || expected + 0 != seen || bad > 0) exit 1
      for (test in cases)
        for (i = index(test, "\t") + 1; i < length(test); i++)
          if (substr(test, i, 1) == "/") parents[substr(test, 1, i - 1)] = 1
      for (test in cases) if (!(test in parents) && !(test in skipped)) count++
      if (!count) exit 1
      print count
    }' "$1"
}

profile="${reports}/unit-coverage.out"
coverage=$(coverage "${profile}") || fail "${profile} is missing or not a valid cover profile"
total=0
for suite in unit integration e2e; do
  report="${reports}/${suite}-tests.xml"
  count=$(tests "${report}") || fail "${report} is missing or incomplete, or has failures or no passed test"
  total=$((total + count))
done
commands=$(grep -c '^[a-z]' cmd/internal/compose/testdata/commands.golden) || fail "no commands found"

printf '{"coverage":"%s%%","tests":"%d passed","commands":"%d"}\n' "${coverage}" "${total}" "${commands}"
