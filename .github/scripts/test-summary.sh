#!/usr/bin/env bash
# Prints the results of the tests as Markdown for the job summary of "PR Passed", or as annotations.
#
# Usage, from the root of the repository, with the reports of the test jobs in build/reports:
#   test-summary.sh table           one row per suite: passed, failed, skipped, time
#   test-summary.sh list <suite>    heading, summary and all tests of the suite, grouped by test class. The summary of
#                                   the unit tests includes the coverage and the mutation tests.
#   test-summary.sh coverage        unit test coverage of the packages, and the functions below 100%
#   test-summary.sh mutation        the mutants that no unit test noticed
#   test-summary.sh errors <suite>  one ::error command per failed test, for the log of the step
# where <suite> is unit, integration or e2e. Everything but the headings and summaries is collapsed.
#
# Environment:
#   GITHUB_REPOSITORY         owner/name for the links (all but table)
#   CODE_RESULT, E2E_RESULT   results of the jobs that write the reports, optional (table, list)
#   MUTATION_REPORT           report of the mutation tests, by default build/reports/mutation.json (list, mutation)
#
# The tests are counted like in badges.sh: a test with subtests is not counted itself. The exception is a failed test
# whose subtests have all passed, otherwise nothing would show its failure.
#
# A report contains only packages and test names, so the files and lines come from the test sources in HEAD. The links
# are resolved from what gofmt makes predictable: top-level functions, suite.Run in them, also inside t.Run("<group>",
# and embedded structs. What cannot be resolved without doubt is shown without a link.
#
# The links go to the commit of the pull request. The jobs of a pull request check out a temporary merge commit, which
# nothing keeps after the pull request; the commit of the pull request is its second parent. A file that is different
# there is linked in the merge commit. This needs a checkout with fetch-depth 2, otherwise all links go to HEAD.
#
# Names and output of the tests are untrusted. They are escaped, and only appear inside <code> and <pre>, where GitHub
# does not look for mentions and references. Nothing collapsed contains a blank line, because that would end the HTML
# block and the rest would be read as Markdown.
#
# The thresholds come from the Makefile, which also applies them.
set -euo pipefail

# Bytes instead of characters, because the limit of a summary is in bytes.
export LC_ALL=C

reports=build/reports
mutation_report="${MUTATION_REPORT:-${reports}/mutation.json}"
module=$(sed -n 's/^module //p' go.mod)

fail() {
  echo "Error: $*" >&2
  exit 1
}

# Sets changed, the Go files that differ between the commit of the pull request and HEAD, and link_options, the options of
# awk for link_functions.
prepare_links() {
  local commit pr_commit
  [[ -n "${GITHUB_REPOSITORY:-}" ]] || fail "GITHUB_REPOSITORY is not set"
  commit=$(git rev-parse HEAD)
  pr_commit=$(git rev-parse --verify --quiet 'HEAD^2' || echo "${commit}")
  changed=$(git diff --name-only "${pr_commit}" HEAD -- '*.go') || pr_commit="${commit}"
  link_options=(-v "commit=${commit}" -v "pr_commit=${pr_commit}"
    -v "blob=${GITHUB_SERVER_URL:-https://github.com}/${GITHUB_REPOSITORY}/blob/")
}

# Awk functions for links. The program fills the set changed_files.
# shellcheck disable=SC2016  # Awk code
link_functions='
  function html(text) {
    gsub(/&/, "\\&amp;", text); gsub(/</, "\\&lt;", text); gsub(/>/, "\\&gt;", text); gsub(/"/, "\\&quot;", text)
    gsub(/\n/, "\\&#10;", text)
    return text
  }
  # The text as code, linked to a location "<path>:<line>". Without a valid location there is no link.
  function link(text, at,    position) {
    text = "<code>" html(text) "</code>"
    if (at !~ /^[A-Za-z0-9_.\/-]+:[0-9]+$/) return text
    split(at, position, ":")
    return "<a href=\"" blob (position[1] in changed_files ? commit : pr_commit) "/" position[1] "#L" position[2] \
      "\">" text "</a>"
  }'

# Reads the report of a suite, in which gotestsum writes one element per line, and prints tab-separated:
#   report  <status>  <passed>  <failed>  <skipped>  <seconds>
#   case    <package>  <name>  <seconds>  <passed|failed|skipped>  <counted: 1 or 0>  <output>
# Names and output are still escaped as in XML, so they contain no tabs or line breaks. The awk function meaning
# explains the status. Without a report there is only a status.
read_report() {
  local result="${CODE_RESULT:-}" job=success
  # The e2e report can be from an earlier attempt of the run. The other suites share a job result with the linters.
  if [[ "$1" == e2e ]]; then
    result="${E2E_RESULT:-}" job="${E2E_RESULT:-success}"
  fi
  if [[ ! -f "${reports}/$1-tests.xml" ]]; then
    if [[ "${result:-skipped}" == skipped ]]; then printf 'report\tskipped\n'; else printf 'report\tmissing\n'; fi
    return
  fi
  awk -v job="${job}" '
    function attribute(name) {
      if (!match($0, " " name "=\"[^\"]*\"")) return ""
      return substr($0, RSTART + length(name) + 3, RLENGTH - length(name) - 4)
    }
    # Adds every test above the test to the set.
    function add_parents(set, test,    i) {
      for (i = index(test, "\t") + 1; i < length(test); i++)
        if (substr(test, i, 1) == "/") set[substr(test, 1, i - 1)] = 1
    }
    { gsub(/^[ \t]+/, ""); gsub(/\t/, " ") }
    /^<testsuites / {
      expected = attribute("tests"); seconds = attribute("time"); bad = attribute("failures") + attribute("errors")
    }
    /^<testsuite / { suite = attribute("name") }
    /^<testcase / {
      # For a package that failed without a failed test, for example in the build, gotestsum adds a test case TestMain.
      # It has no package and is not in the total.
      package = attribute("classname")
      if (package == "") { package = suite; added++ }
      current = package "\t" attribute("name")
      seen++
      if (!(current in state)) { order[++count] = current; state[current] = "passed" }
      time[current] = attribute("time")
    }
    /^<skipped/ { state[current] = "skipped"; output[current] = attribute("message") }
    /^<(failure|error)[ >]/ {
      bad++
      state[current] = "failed"
      sub(/^<[^>]*>/, ""); sub(/<\/(failure|error)>$/, "")
      output[current] = $0
    }
    /^<\/testsuites>/ { complete = 1 }
    END {
      for (i = 1; i <= count; i++) {
        add_parents(parents, order[i])
        if (state[order[i]] == "failed") add_parents(failed_below, order[i])
      }
      for (i = 1; i <= count; i++) {
        test = order[i]
        counted[test] = state[test] == "failed" ? !(test in failed_below) : !(test in parents)
        if (counted[test]) total[state[test]]++
      }
      status = "passed"
      if (!complete || expected !~ /^[0-9]+$/ || expected + added != seen) status = "incomplete"
      else if (bad > 0) status = "failed"
      else if (!total["passed"]) status = "empty"
      else if (job != "success") status = "job " (job == "failure" ? "failed" : job)
      print "report\t" status "\t" total["passed"] + 0 "\t" total["failed"] + 0 "\t" total["skipped"] + 0 "\t" seconds
      for (i = 1; i <= count; i++) {
        test = order[i]
        if (test !~ /\t$/) print "case\t" test "\t" time[test] "\t" state[test] "\t" counted[test] + 0 "\t" output[test]
      }
    }' "${reports}/$1-tests.xml"
}

# Awk functions shared by the table and the list.
# shellcheck disable=SC2016  # Awk code
shared_functions='
  function meaning(status) {
    if (status == "passed") return "Passed"
    if (status == "failed") return "**Failed**"
    if (status == "empty") return "**No test passed**"
    if (status == "incomplete") return "**Report incomplete**"
    if (status == "skipped") return "Did not run"
    if (status == "missing") return "**No report**"
    return "**J" substr(status, 2) "**, tests passed"   # "job failed", "job cancelled"
  }
  function duration(seconds) {
    if (seconds <= 0) return "0.0 s"   # A test that ran into the timeout has the time -0.000000
    if (seconds >= 60) return int(seconds / 60) " min " int(seconds % 60) " s"
    return sprintf("%.1f s", seconds)
  }'

table() {
  {
    read_report unit | sed -n '1s/^report/Unit/p'
    read_report integration | sed -n '1s/^report/Integration/p'
    read_report e2e | sed -n '1s/^report/End-to-end/p'
  } | awk -F '\t' "${shared_functions}"'
    BEGIN {
      print "## Test results\n"
      print "| Suite | Result | Passed | Failed | Skipped | Time |"
      print "| --- | --- | ---: | ---: | ---: | ---: |"
    }
    $2 == "skipped" || $2 == "missing" || $2 == "incomplete" {
      print "| " $1 " | " meaning($2) " | - | - | - | - |"
      next
    }
    {
      print "| " $1 " | " meaning($2) " | " $3 " | " $4 " | " $5 " | " duration($6) " |"
      passed += $3; failed += $4; skipped += $5; seconds += $6
    }
    END { print "| Total | | " passed + 0 " | " failed + 0 " | " skipped + 0 " | " duration(seconds) " |" }'
}

threshold() {
  sed -n "s/^$1 := //p" Makefile
}

# Prints the coverage per package as "<percent>  <package>  <uncovered>  <statements>", lowest first. The statements are
# counted and the profile is checked as in badges.sh.
read_coverage() {
  awk -v module="${module}" '
    NR == 1 { if ($1 != "mode:") exit 1; next }
    NF != 3 || $2 $3 !~ /^[0-9]+$/ { broken = 1 }
    { statements[$1] = $2; if ($3 > 0) covered[$1] = 1 }
    END {
      for (block in statements) {
        package = block
        sub(/\/[^\/]*$/, "", package)
        package = package == module ? "." : substr(package, length(module) + 2)
        total[package] += statements[block]; all += statements[block]
        if (!(block in covered)) missed[package] += statements[block]
      }
      if (broken || !all) exit 1
      for (package in total) if (total[package])
        print 100 * (total[package] - missed[package]) / total[package] "\t" package "\t" missed[package] + 0 "\t" \
          total[package]
    }' "${reports}/unit-coverage.out" | sort -t $'\t' -k1,1n -k2,2
}

# One line about the coverage for the summary of the unit tests.
coverage_note() {
  local packages
  if [[ ! -f "${reports}/unit-coverage.out" ]]; then
    echo "**Coverage: no report**"
  elif ! packages=$(read_coverage); then
    echo "**Coverage: report broken**"
  else
    awk -F '\t' -v min="$(threshold COVERAGE_MIN)" '
      { missed += $3; total += $4 }
      END {
        percent = sprintf("%.1f", 100 * (total - missed) / total)
        print (percent + 0 < min + 0 ? "**Coverage: " percent "%, below the threshold of " min "%**" : \
          "Coverage: " percent "% (threshold " min "%)") ", " missed " of " total " statements uncovered"
      }' <<<"${packages}"
  fi
}

# One line about the mutation tests for the summary of the unit tests, with the checks of "make mutation-test".
mutation_note() {
  if [[ ! -f "${mutation_report}" ]]; then
    echo "**Mutation tests: no report**"
    return
  fi
  jq -er --argjson min "$(threshold MUTATION_EFFICACY_MIN)" --argjson min_tested "$(threshold MUTATION_TESTED_MIN)" '
    [.test_efficacy, .verdict.tested, .mutants_killed, .mutants_lived, .mutants_not_covered, .mutants_timed_out,
      .mutants_run_timed_out, .mutants_errored] as $numbers
    | if ($numbers | all(type == "number")) and (.files | type) == "array"
        and all(.files[]; .mutations | type == "array") then . else error("data missing") end
    # Rounded down below the threshold, so that 89.96 is not shown as 90
    | "\(.test_efficacy * 10 | (if . < $min * 10 then floor else round end) / 10)%" as $efficacy
    | (if .test_efficacy < $min then "**Mutation test efficacy: \($efficacy), below the threshold of \($min)%**"
      elif .verdict.tested < $min_tested then
        "**Mutation tests: only \(.verdict.tested) mutants tested, the minimum is \($min_tested)**"
      elif .verdict.pass != true then "**Mutation tests failed: \(.verdict.reasons // [] | join(", "))**"
      else "Mutation test efficacy: \($efficacy) (threshold \($min)%)" end)
    + ", \(.mutants_killed) killed, \(.mutants_lived) survived, \(.mutants_not_covered) not covered, "
    + "\(.mutants_timed_out + .mutants_run_timed_out) timed out, \(.mutants_errored) without a verdict"
  ' "${mutation_report}" || echo "**Mutation tests: report broken**"
}

# collapse <title> [<html>]: reads "<path>  <line>  <name>  <remark>", tab-separated, and prints the HTML and then the
# list, grouped by file in the order of the input, collapsed. Prints nothing if there is neither.
collapse() {
  prepare_links
  html="${2:-}" awk -F '\t' -v title="$1" -v changed="${changed//$'\n'/ }" "${link_options[@]}" "${link_functions}"'
    BEGIN {
      max_items = 1000   # About 350 KB; GitHub drops a summary above 1 MiB
      n = split(changed, names, " ")
      for (i = 1; i <= n; i++) changed_files[names[i]] = 1
    }
    NF < 4 { next }
    ++total > max_items { next }
    {
      if (!($1 in items)) files[++count] = $1
      items[$1] = items[$1] "<li>" link($3, $1 ":" $2) " " html($4) "</li>\n"
    }
    END {
      if (!total && ENVIRON["html"] == "") exit
      if (total > max_items) print title ": only the first " max_items " of " total " entries are listed.\n"
      print "<details><summary>" title "</summary>" ENVIRON["html"]
      if (total) print "<ul>"
      for (i = 1; i <= count; i++) print "<li><code>" html(files[i]) "</code><ul>\n" items[files[i]] "</ul></li>"
      if (total) print "</ul>"
      print "</details>\n"
    }'
}

# Prints nothing without a usable profile, because the summary of the unit tests says so.
coverage() {
  local packages functions="" html
  [[ -f "${reports}/unit-coverage.out" ]] && packages=$(read_coverage) || return 0
  html=$(awk -F '\t' '
    BEGIN {
      print "<table><tr><th>Package</th><th align=\"right\">Coverage</th>" \
        "<th align=\"right\">Uncovered statements</th></tr>"
    }
    {
      printf "<tr><td><code>%s</code></td><td align=\"right\">%.1f%%</td><td align=\"right\">%d of %d</td></tr>\n",
        $2, 100 * ($4 - $3) / $4, $3, $4
    }
    END { print "</table>" }' <<<"${packages}")
  # The output of "make coverage": "<module>/<path>:<line>:  <function>  <percent>%"
  if [[ -s "${reports}/unit-coverage.txt" ]]; then
    functions=$(awk -F '[:\t]+' -v module="${module}" '
      $1 != "total" { print $4 + 0 "\t" substr($1, length(module) + 2) "\t" $2 "\t" $3 "\t" $4 }
      ' "${reports}/unit-coverage.txt" | sort -t $'\t' -k1,1n -k2,2 -k3,3n | cut -f 2-)
    html+=$(awk -F '\t' '
      { $4 == "100.0%" ? full++ : below++ }
      END { print "<p>Functions below 100%: " below + 0 ", fully covered: " full + 0 "</p>" }' <<<"${functions}")
  else
    html+="<p>The list of the functions is missing.</p>"
  fi
  awk -F '\t' '$4 != "100.0%"' <<<"${functions}" | collapse "Coverage by package" "${html}"
}

mutation() {
  local mutants
  mutants=$(jq -r '
    [.files[] | .file_name as $file | .mutations[] | select(.status == "LIVED") | . + {file: $file}]
    | sort_by(.file, .line, .column)[]
    | [.file, .line, .function, "\(.type), line \(.line), column \(.column)"] | @tsv
  ' "${mutation_report}" 2>/dev/null) || return 0   # The summary of the unit tests says so
  collapse "Mutants that no unit test noticed" <<<"${mutants}"
}

# Prints the files with other lines in the commit of the pull request, and the lines of the test sources that the links
# are resolved from.
sources() {
  awk 'NF { print "changed\t" $0 }' <<<"${changed}"
  git grep -nE \
    '^(package|func|type|}|[[:space:]]+(suite\.Run|t\.Run|}\)|\*?[A-Za-z0-9_]+$))' HEAD -- '*_test.go' |
    sed $'s/^/source\t/'
}

# tests <list|errors> <suite>
tests() {
  local notes=""
  prepare_links
  if [[ "$1 $2" == "list unit" ]]; then
    notes="$(coverage_note)"$'\n\n'"$(mutation_note)"
  fi
  {
    sources || echo "Warning: the test sources cannot be read, links are missing" >&2
    read_report "$2"
  } | notes="${notes}" awk -F '\t' -v mode="$1" -v kind="$2" -v module="${module}" "${link_options[@]}" \
    "${shared_functions}${link_functions}"'
    BEGIN {
      max_summary = 1000000   # GitHub drops a summary above 1 MiB (1048576)
      max_outputs = 400000    # All output together, so that there is room for the names
      max_output = 8000       # Output of one test
      max_message = 1000      # Output in an annotation
      max_open = 10           # Failed tests of a suite up to which its classes are open
      max_errors = 10         # GitHub shows no more annotations per step
      title["unit"] = "Unit tests"
      title["integration"] = "Integration tests"
      title["e2e"] = "End-to-end tests"
    }

    # --- Test sources. A location is "<path>:<line>", or empty if there is more than one.

    function locate(map, key) {
      if (key in map) map[key] = ""
      else map[key] = path ":" line
    }
    # The identifier at the start of the text.
    function identifier(text) { match(text, /^[A-Za-z0-9_]*/); return substr(text, 1, RLENGTH) }

    $1 == "changed" { changed_files[$2] = 1; next }
    $1 == "source" {
      code = substr($0, length("source\tHEAD:") + 1)
      match(code, /^[^:]*:[0-9]+:/)
      split(substr(code, 1, RLENGTH), position, ":")
      code = substr(code, RLENGTH + 1)
      line = position[2]
      if (position[1] != path) {
        path = position[1]
        dir = path
        if (!sub(/\/[^\/]*$/, "", dir)) dir = "."
        test = type = group = ""
      }
      # A directory can contain the packages x and x_test, which can use the same names
      if (code ~ /^package /) scope = dir "\t" identifier(substr(code, length("package ") + 1)) "\t"
      else if (code ~ /^}/) test = type = group = ""
      else if (code ~ /^func Test[A-Za-z0-9_]*\([a-z]+ \*testing\.T\) \{/) {
        test = dir "\t" identifier(substr(code, length("func ") + 1))
        locate(functions, test)
        scopes[test] = scope
        if (code ~ /}$/) test = ""
      }
      else if (code ~ /^func \(([A-Za-z0-9_]+ )?\*?[A-Za-z0-9_]+\) Test[A-Za-z0-9_]*\(\) \{/) {
        sub(/^func \(([A-Za-z0-9_]+ )?\*?/, "", code)
        receiver = identifier(code)
        locate(methods, scope receiver "\t" identifier(substr(code, length(receiver ") ") + 1)))
      }
      else if (code ~ /^func [A-Za-z0-9_]+\(.*\) \*?[A-Za-z0-9_]+ \{$/) {
        name = identifier(substr(code, length("func ") + 1))
        sub(/^.*\) \*?/, "", code)
        constructs[scope name] = identifier(code)
      }
      else if (code ~ /^type [A-Za-z0-9_]+ struct \{$/) {
        type = scope identifier(substr(code, length("type ") + 1))
        locate(types, type)
      }
      else if (type != "" && code ~ /^\t\*?[A-Za-z0-9_]+$/) {
        gsub(/[\t*]/, "", code)
        embedded[type] = embedded[type] " " code
      }
      else if (test != "" && code ~ /^\tt\.Run\("[^"\\]*", func\(t \*testing\.T\) \{$/) {
        group = substr(code, length("\tt.Run(\"") + 1)
        group = substr(group, 1, index(group, "\"") - 1)
        gsub(/ /, "_", group)   # As Go does
        locate(groups, test "\t" group)
        grouped[test] = 1
      }
      else if (code ~ /^\t}\)/) group = ""
      else if (test != "" && code ~ (group == "" ? "^\tsuite" : "^\t\tsuite") "\\.Run\\(t, ") {
        sub(/^\t+suite\.Run\(t, /, "", code)
        if (code ~ /^new\([A-Za-z0-9_]+\)\)$/) code = identifier(substr(code, length("new(") + 1))
        else if (code ~ /^&[A-Za-z0-9_]+\{/) code = identifier(substr(code, 2))
        else if (code ~ /^[A-Za-z0-9_]+\(/) code = identifier(code) "()"
        else code = "?"
        suites[test "\t" group] = suites[test "\t" group] " " code
      }
      next
    }

    # Location of the method of a type or of the types that it embeds.
    function find_method(scope, type, method,    names, n, i, found, at) {
      if ((scope type "\t" method) in methods) return methods[scope type "\t" method]
      n = split(embedded[scope type], names, " ")
      for (i = 1; i <= n; i++) {
        at = find_method(scope, names[i], method)
        if (at != "" && found != "") return ""
        if (at != "") found = at
      }
      return found
    }

    # Splits the name of a test into class, method and subtest. Sets class (the name shown), class_run (the part of the
    # name that belongs to the class), class_at, method, method_at and subtest.
    function resolve(dir, name,    parts, n, test, names, count, i, scope, at, found, rest) {
      n = split(name, parts, "/")
      test = dir "\t" parts[1]
      class = class_run = parts[1]
      class_at = functions[test]
      method = method_at = ""
      rest = substr(name, length(class_run) + 2)
      if (class_at != "") {
        scope = scopes[test]
        if (n > 1 && (test "\t" parts[2]) in suites) {
          class_run = parts[1] "/" parts[2]
          count = split(suites[test "\t" parts[2]], names, " ")
          rest = substr(name, length(class_run) + 2)
        }
        else if (n > 1 && (test "\t" parts[2]) in groups) {
          method = parts[2]
          method_at = groups[test "\t" parts[2]]
        }
        else count = split(suites[test "\t"], names, " ")
      }
      if (method == "") {
        method = rest
        sub(/\/.*/, "", method)
        # Without a suite, only a name like that of a method is taken for one; everything else is a subtest
        if (!count && method !~ /^Test/) method = ""
      }
      for (i = 1; i <= count; i++) {
        if (names[i] ~ /\(\)$/) names[i] = constructs[scope substr(names[i], 1, length(names[i]) - 2)]
        at = method == "" ? "" : find_method(scope, names[i], method)
        if (at != "") { method_at = at; found = found " " names[i] }
      }
      if (count == 1) found = " " names[1]
      if (found ~ /^ [^ ]+$/) {
        class = substr(found, 2)
        class_at = types[scope class]
      }
      else if (count) method_at = ""   # No suite or more than one has the method
      subtest = method == "" ? rest : substr(rest, length(method) + 2)
    }

    # --- Output

    function decode(text) {
      gsub(/&#x9;/, "\t", text); gsub(/&#xA;/, "\n", text); gsub(/&#xD;/, "", text)
      gsub(/&#34;|&quot;/, "\"", text); gsub(/&#39;|&apos;/, "\047", text)
      gsub(/&lt;/, "<", text); gsub(/&gt;/, ">", text); gsub(/&amp;/, "\\&", text)
      gsub(/[\001-\010\013-\037\177]/, "", text)
      return text
    }
    function command(text) {
      gsub(/%/, "%25", text); gsub(/\r/, "%0D", text); gsub(/\n/, "%0A", text)
      return text
    }
    function property(text) {
      text = command(text)
      gsub(/:/, "%3A", text); gsub(/,/, "%2C", text)
      return text
    }
    # The output of a test without the progress lines of go test, cut after max bytes.
    function shorten(text, max,    lines, n, i, result) {
      n = split(decode(text), lines, "\n")
      for (i = 1; i <= n; i++) {
        if (lines[i] ~ /^=== (RUN|PAUSE|CONT|NAME) / || lines[i] ~ /^ *--- (FAIL|SKIP|PASS): .*s\)$/) continue
        if (result == "" && lines[i] ~ /^[ \t]*$/) continue
        if (length(result) + length(lines[i]) > max) {
          result = result substr(lines[i], 1, max - length(result))
          sub(/[\300-\377][\200-\277]*$/, "", result)   # Can be half a character
          return result "\n[cut, the report in the artifact " kind "-test-reports has everything]"
        }
        result = result lines[i] "\n"
      }
      sub(/[ \t\n]+$/, "", result)
      return result
    }
    # The output of a test that has not passed.
    function details(id,    text) {
      if (state[id] == "passed" || state[id] == "") return ""
      text = html(shorten(output[id], max_output))
      if (text != "") {
        if (outputs + length(text) > max_outputs) { left_out++; text = "[left out]" }
        outputs += length(text)
        text = "<pre>" text "</pre>"
      }
      return text
    }
    # What follows the name of a test: nothing if it has passed.
    function outcome(id) {
      return state[id] == "passed" || state[id] == "" ? "" : " <b>" state[id] "</b>" details(id)
    }
    function numbers(passed, failed, skipped) {
      return (failed ? "<b>" failed " failed</b>" (passed || skipped ? ", " : "") : "") \
        (passed || !failed && !skipped ? passed + 0 " passed" (skipped ? ", " : "") : "") \
        (skipped ? skipped " skipped" : "")
    }
    function count_of(number, noun, plural) { return number + 0 " " noun (number == 1 ? "" : plural) }
    # The time of a class or method, left out if it would be 0.0 s, as for most unit tests.
    function timed(seconds) { return seconds >= 0.05 ? ", " duration(seconds) : "" }

    # --- Report

    $1 == "report" { status = $2; summary = numbers($3, $4, $5) timed($6); failures = $4; next }
    $1 == "case" {
      dir = $2 == module ? "." : index($2, module "/") == 1 ? substr($2, length(module) + 2) : $2
      name = decode($3)
      gsub(/[\t\n]/, " ", name)
      resolve(dir, name)

      if (mode == "errors") {
        if (!($5 == "failed" && $6)) next
        if (++errors >= max_errors && failures > max_errors) {
          if (errors == max_errors)
            print "::error title=" title[kind] "::" failures - errors + 1 " more tests have failed, see the summary"
          next
        }
        at = method_at != "" ? method_at : class_at
        split(at, position, ":")
        if (position[1] in changed_files) at = ""   # GitHub shows annotations in the commit of the pull request
        text = shorten($7, max_message)
        print "::error " (at == "" ? "" : "file=" property(position[1]) ",line=" position[2] ",") \
          "title=" property(at == "" ? dir " " name : name) "::" command(text == "" ? "The test has failed" : text)
        next
      }

      id = dir "\t" class_run "\t" class
      if (!(id in class_name)) {
        class_order[++class_count] = id
        class_name[id] = link(class, class_at)
        class_dir[id] = dir
        if (class != class_run) class_path[id] = "<p>Runs as <code>" html(class_run) "</code></p>"
      }
      if ($6) { class_total[id, $5]++; shown[id] = 1 }
      if ($5 == "failed") { class_failed[id] = 1; shown[id] = 1 }
      if (method == "" && subtest == "") {
        # The time of a function that also runs other classes says nothing about this one
        if (!((dir "\t" class_run) in grouped)) class_time[id] = $4
        state[id] = $5; output[id] = $7
        next
      }
      parent = id "\t" method
      if (!(parent in known)) {
        known[parent] = 1
        method_order[id, ++method_count[id]] = parent
        method_name[parent] = method == "" ? "" : link(method, method_at)
      }
      if (subtest == "") {
        method_time[parent] = $4; methods_time[id] += $4
        state[parent] = $5; output[parent] = $7
      }
      else if ($6 || $5 == "failed") {
        entry = parent "\t" ++subtest_count[parent]
        subtest_name[entry] = subtest; state[entry] = $5; output[entry] = $7
      }
    }

    function list(items) { return items == "" ? "" : "<ul>\n" items "</ul>" }
    # The HTML of a class.
    function render(id,    items, subtests, i, j, parent, entry, seconds) {
      for (i = 1; i <= method_count[id]; i++) {
        parent = method_order[id, i]
        subtests = ""
        for (j = 1; j <= subtest_count[parent]; j++) {
          entry = parent "\t" j
          subtests = subtests "<li><code>" html(subtest_name[entry]) "</code>" outcome(entry) "</li>\n"
        }
        if (method_name[parent] == "") items = items subtests
        else items = items "<li>" method_name[parent] timed(method_time[parent]) outcome(parent) \
          list(subtests) "</li>\n"
      }
      seconds = id in class_time ? class_time[id] : methods_time[id]
      return "<details" (id in class_failed && failures <= max_open ? " open" : "") "><summary>" class_name[id] ": " \
        numbers(class_total[id, "passed"], class_total[id, "failed"], class_total[id, "skipped"]) \
        (state[id] == "failed" && !class_total[id, "failed"] ? ", <b>failed</b>" : "") \
        timed(seconds) "</summary>" class_path[id] details(id) list(items) "</details>\n"
    }

    END {
      if (mode == "errors") exit
      for (pass = 1; pass <= 2; pass++)
        for (i = 1; i <= class_count; i++) {
          id = class_order[i]
          if (!(id in shown) || (id in class_failed) != (pass == 1)) continue
          dir = class_dir[id]
          shown_count++
          if (!(dir in dirs)) { dirs[dir] = 1; dir_count++ }
          text = render(id)
          if (size + length(text) > max_summary) {
            cut++
            continue
          }
          size += length(text)
          if (!(dir in packages)) package_order[++package_count] = dir
          packages[dir] = packages[dir] text
        }
      print "### " title[kind] "\n"
      summary = summary ", " count_of(shown_count, "test class", "es") " in " count_of(dir_count, "package", "s")
      if (status == "skipped" || status == "missing") summary = meaning(status)
      else if (status == "incomplete")
        summary = meaning(status) ". Only the tests that it contains are listed, more can have failed."
      else if (status == "failed" && !failures)
        summary = meaning(status) ", but the report names no failed test: " summary
      else if (status == "empty" && !shown_count) summary = meaning(status)
      else if (status != "passed" && status != "failed") summary = meaning(status) ": " summary
      print summary "\n"
      if (ENVIRON["notes"] != "") print ENVIRON["notes"] "\n"
      if (left_out) print "The output of " left_out " tests is left out, because the summary would be too large.\n"
      if (cut) print cut " test classes are left out, because the summary would be too large.\n"
      if (!package_count) exit
      print "<details" (failures ? " open" : "") "><summary>Tests by class</summary>"
      print "<p>Tests without a remark have passed.</p>\n<dl>"
      for (i = 1; i <= package_count; i++) {
        dir = package_order[i]
        print "<dt><code>" html(dir) "</code></dt><dd>"
        printf "%s", packages[dir]
        print "</dd>"
      }
      print "</dl></details>"
    }'
}

case "${1:-} ${2:-}" in
  "table " | "coverage " | "mutation ") "$1" ;;
  "list unit" | "list integration" | "list e2e" | "errors unit" | "errors integration" | "errors e2e")
    tests "$1" "$2"
    ;;
  *) fail "usage: test-summary.sh table | list <suite> | coverage | mutation | errors <suite>" ;;
esac
