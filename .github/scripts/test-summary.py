#!/usr/bin/env python3
"""Prints the results of the tests as Markdown for the job summary of "PR Passed", as annotations, or as badge values.

Usage, from the root of the repository, with the reports of the test jobs in build/reports:
  test-summary.py table           one row per suite: passed, failed, skipped, time
  test-summary.py list <suite>    heading, summary and all tests of the suite, grouped by test class. The summary of the
                                  unit tests includes the coverage and the mutation tests.
  test-summary.py details         coverage of the packages, functions below 100% and mutants that no unit test noticed
  test-summary.py errors <suite>  one ::error command per failed test, for the log of the step
  test-summary.py badges          the values of the README badges as JSON. Fails if a report is missing, incomplete or
                                  contains a failure, so that no wrong number is published.
where <suite> is unit, integration, contract or e2e. Everything but the headings and summaries is collapsed.

Environment: GITHUB_REPOSITORY, owner/name for the links (list, details, errors); CODE_RESULT, CONTRACT_RESULT and
E2E_RESULT, results of the jobs that write the reports, optional. The thresholds come from the Makefile, which also
applies them.

Needs Python 3.9 or newer and nothing outside of its standard library.

A test with subtests is not counted itself. The exception is a failed test whose subtests have all passed, otherwise
nothing would show its failure.

A report contains only packages and test names, so the files and lines come from the test sources. The links are
resolved from what gofmt makes predictable: top-level functions, suite.Run in them, also inside t.Run("<group>", and
embedded structs. What cannot be resolved without doubt is shown without a link.

The links go to the commit of the pull request. The jobs of a pull request check out a temporary merge commit, which
nothing keeps after the pull request; the commit of the pull request is its second parent. A file that is different
there is linked in the merge commit. This needs a checkout with fetch-depth 2, otherwise all links go to HEAD.

Names and output of the tests are untrusted. They are escaped, and only appear inside <code> and <pre>, where GitHub
does not look for mentions and references. Nothing collapsed contains a blank line, because that would end the HTML
block and the rest would be read as Markdown.
"""
import json
import math
import os
import re
import subprocess
import sys
from collections import defaultdict
from html import unescape
from pathlib import Path

REPORTS = Path("build/reports")
TITLES = {"unit": "Unit tests", "integration": "Integration tests", "contract": "Contract tests",
          "e2e": "End-to-end tests"}
OWN_JOBS = {"contract": "CONTRACT_RESULT", "e2e": "E2E_RESULT"}  # Suites whose job does nothing else
MEANINGS = {"passed": "Passed", "failed": "**Failed**", "empty": "**No test passed**", "skipped": "Did not run",
            "incomplete": "**Report incomplete**", "missing": "**No report**"}
MAX_SUMMARY = 1_000_000  # Bytes; GitHub drops a summary above 1 MiB (1048576)
MAX_OUTPUTS = 400_000    # All output together, so that there is room for the names
MAX_OUTPUT = 8000        # Output of one test
MAX_MESSAGE = 1000       # Output in an annotation
MAX_OPEN = 10            # Failed tests of a suite up to which its classes are open
MAX_ERRORS = 10          # GitHub shows no more annotations per step
MAX_ITEMS = 1000         # Functions or mutants, about 350 KB


def read(path):
    return Path(path).read_text(encoding="utf-8", errors="replace")


def git(*args):
    return subprocess.run(["git", *args], check=True, stdout=subprocess.PIPE, encoding="utf-8").stdout


MODULE = re.search(r"^module (.*)", read("go.mod"), re.M)[1]


def relative(path):
    """The path of a package or file in the module."""
    return "." if path == MODULE else path[len(MODULE) + 1:] if path.startswith(MODULE + "/") else path


def threshold(name):
    return float(re.search(rf"^{name} := (.*)", read("Makefile"), re.M)[1])


def html(text):
    for char, entity in ("&", "&amp;"), ("<", "&lt;"), (">", "&gt;"), ('"', "&quot;"), ("\n", "&#10;"):
        text = text.replace(char, entity)
    return text


def size(text):
    return len(text.encode())


def number(text):
    try:
        return float(text)
    except (TypeError, ValueError):
        return 0


def duration(seconds):
    if seconds >= 60:
        return f"{int(seconds // 60)} min {int(seconds % 60)} s"
    return f"{seconds:.1f} s" if seconds > 0 else "0.0 s"  # A test that ran into the timeout has the time -0.000000


def timed(seconds):
    """The time after a comma, left out if it would be 0.0 s, as for most unit tests."""
    return ", " + duration(seconds) if seconds >= 0.05 else ""


def meaning(status):
    return MEANINGS.get(status) or f"**J{status[1:]}**, tests passed"  # "job failed", "job cancelled"


# --- Reports of gotestsum

class Case:
    def __init__(self, folder, name):
        self.folder, self.name = folder, name
        self.seconds, self.state, self.output, self.counted = 0, "passed", "", True


class Report:
    """The report of a suite. It is read without an XML parser, which would stop at the first error."""

    def __init__(self, suite):
        self.suite, self.cases, self.seconds, self.passed, self.failed, self.skipped = suite, [], 0, 0, 0, 0
        job = os.environ.get(OWN_JOBS.get(suite, "CODE_RESULT")) or ""
        path = REPORTS / f"{suite}-tests.xml"
        if not path.exists():
            self.status = "skipped" if job in ("", "skipped") else "missing"
            return
        cases, expected, seen, bad, package, case = {}, "", 0, 0, "", None
        text = read(path)
        for tag, attributes, content in re.findall(
                r"<(testsuites?|testcase|skipped|failure|error)\b([^>]*)>([^<]*)", text):
            attribute = defaultdict(str, re.findall(r'(\w+)="([^"]*)"', attributes))
            if tag == "testsuites":
                expected, self.seconds = attribute["tests"], number(attribute["time"])
                bad += number(attribute["failures"]) + number(attribute["errors"])
            elif tag == "testsuite":
                package = attribute["name"]
            elif tag == "testcase":
                # For a package that failed without a failed test, for example in the build, gotestsum adds a test case
                # TestMain. It has no package and is not in the total.
                seen += attribute["classname"] != ""
                key = attribute["classname"] or package, unescape(attribute["name"])
                case = cases.setdefault(key, Case(relative(key[0]), re.sub(r"[\t\n]", " ", key[1])))
                case.seconds = number(attribute["time"])
            elif case and tag == "skipped":
                case.state, case.output = "skipped", unescape(attribute["message"])
            elif case:
                case.state, case.output = "failed", unescape(content)
                bad += 1
        above, above_failed = set(), set()  # The tests above any test, and above a failed one
        for (package, name), case in cases.items():
            parents = {(package, name[:slash.start()]) for slash in re.finditer("/", name)}
            above |= parents
            if case.state == "failed":
                above_failed |= parents
        for key, case in cases.items():
            case.counted = key not in (above_failed if case.state == "failed" else above)
            if case.counted:
                setattr(self, case.state, getattr(self, case.state) + 1)
        self.cases = [case for case in cases.values() if case.name]
        if "</testsuites>" not in text or expected != str(seen):
            self.status = "incomplete"
        elif bad:
            self.status = "failed"
        elif not self.passed:
            self.status = "empty"
        # The report can be from an earlier attempt of the run. The other suites share a result with the linters.
        elif suite in OWN_JOBS and job not in ("", "success"):
            self.status = "job " + ("failed" if job == "failure" else job)
        else:
            self.status = "passed"


# --- Links. A location is (path, line), or None if there is none or more than one.

class Links:
    def __init__(self):
        if not os.environ.get("GITHUB_REPOSITORY"):
            sys.exit("Error: GITHUB_REPOSITORY is not set")
        self.head = self.commit = git("rev-parse", "HEAD").strip()
        self.changed = set()  # Go files that differ between the commit of the pull request and HEAD
        parents = git("rev-list", "--parents", "--max-count=1", "HEAD").split()[1:]
        if len(parents) > 1:
            try:
                self.changed = set(git("diff", "--name-only", parents[1], "HEAD", "--", "*.go").splitlines())
                self.commit = parents[1]
            except subprocess.CalledProcessError:
                print("Warning: the commit of the pull request cannot be compared", file=sys.stderr)
        server = os.environ.get("GITHUB_SERVER_URL") or "https://github.com"
        self.blob = f"{server}/{os.environ['GITHUB_REPOSITORY']}/blob"

    def link(self, text, at):
        """The text as code, linked to the location."""
        text = f"<code>{html(text)}</code>"
        if not at or not re.match(r"[A-Za-z0-9_./-]+:[0-9]+\Z", f"{at[0]}:{at[1]}"):
            return text
        commit = self.head if at[0] in self.changed else self.commit
        return f'<a href="{self.blob}/{commit}/{at[0]}#L{at[1]}">{text}</a>'


class Sources:
    """The test functions, suites and methods of the test sources."""

    def __init__(self):
        self.places = {}                 # Locations of functions, groups, types and methods
        self.scopes = {}                 # Package of a test function: a directory can contain the packages x and x_test
        self.suites = defaultdict(list)  # Suites that a test function starts, by group; "name()" for a constructor
        self.constructs = {}             # Type that a function returns
        self.embedded = {}               # Types that a struct embeds
        for path in git("ls-files", "*_test.go").splitlines():
            if os.path.exists(path):
                self.read(path, read(path))

    def read(self, path, text):
        folder = os.path.dirname(path) or "."
        package = re.search(r"^package (\w+)", text, re.M)
        scope = folder, package and package[1]

        def place(key, match):
            self.places[key] = None if key in self.places else (path, text.count("\n", 0, match.start()) + 1)

        for match in re.finditer(r"^func \((?:\w+ )?\*?(\w+)\) (Test\w*)\(\) \{", text, re.M):
            place((scope, match[1], match[2]), match)
        for match in re.finditer(r"^func (\w+)\(.*\) \*?(\w+) \{$", text, re.M):
            self.constructs[scope, match[1]] = match[2]
        for match in re.finditer(r"^type (\w+) struct \{$(.*?)^}", text, re.M | re.S):
            place((scope, match[1]), match)
            self.embedded[scope, match[1]] = re.findall(r"^\t\*?(\w+)$", match[2], re.M)
        statement = re.compile(
            r'^\tt\.Run\("([^"\\]*)", func\(t \*testing\.T\) \{$|^\t(}\))|'
            r"^(\t\t?)suite\.Run\(t, (?:new\((\w+)\)\)$|&(\w+)\{|(\w+\())", re.M)
        for match in re.finditer(r"^func (Test\w*)\([a-z]+ \*testing\.T\) \{$.*?^}", text, re.M | re.S):
            test, group = (folder, match[1]), ""
            place(test, match)
            self.scopes[test] = scope
            for line in statement.finditer(text, match.start(), match.end()):
                if line[1] is not None:
                    group = line[1].replace(" ", "_")  # As Go does
                    place((*test, group), line)
                elif line[2]:
                    group = ""
                elif (line[3] == "\t\t") == bool(group):
                    self.suites[(*test, group)].append(line[4] or line[5] or line[6] + ")")

    def method(self, scope, kind, name):
        """Location of the method of a type or of the types that it embeds."""
        if (scope, kind, name) in self.places:
            return self.places[scope, kind, name]
        found = [at for base in self.embedded.get((scope, kind), []) for at in [self.method(scope, base, name)] if at]
        return found[0] if len(found) == 1 else None

    def resolve(self, case):
        """Splits the name of a test into class, method and subtest. Returns the name of the class, the part of the name
        that belongs to the class, the location of the class; the method and its location; and the subtest."""
        function, _, rest = case.name.partition("/")
        first = rest.partition("/")[0]
        test = case.folder, function
        scope, class_at = self.scopes.get(test), self.places.get(test)
        shown, run, method, method_at, suites = function, function, "", None, []
        if class_at and first and (*test, first) in self.suites:
            suites, run = self.suites[(*test, first)], f"{function}/{first}"
            rest = rest.partition("/")[2]
        elif class_at and first and (*test, first) in self.places:
            method, method_at = first, self.places[(*test, first)]
        elif class_at:
            suites = self.suites.get((*test, ""), [])
        # Without a suite, only a name like that of a method is taken for one; everything else is a subtest
        if not method and (suites or rest.startswith("Test")):
            method = rest.partition("/")[0]
        suites = [self.constructs.get((scope, kind[:-2])) if kind.endswith("()") else kind for kind in suites]
        found = [(kind, self.method(scope, kind, method)) for kind in suites if kind]
        if len(suites) > 1:
            found = [(kind, at) for kind, at in found if at]
        if len(found) == 1:
            shown, method_at = found[0]
            class_at = self.places.get((scope, shown))
        elif suites:
            method_at = None  # No suite or more than one has the method
        return shown, run, class_at, method, method_at, rest[len(method) + 1:] if method else rest


# --- Output

def shorten(case, limit, suite):
    """The output of a test without the progress lines of go test, cut after limit bytes."""
    text = re.sub(r"[\x00-\x08\x0b-\x1f\x7f]", "", case.output)
    text = "\n".join(line for line in text.split("\n")
                     if not re.match(r"=== (RUN|PAUSE|CONT|NAME) | *--- (FAIL|SKIP|PASS): .*s\)$", line))
    text = re.sub(r"\A([ \t]*\n)+", "", text).rstrip(" \t\n")
    if size(text) > limit:
        text = text.encode()[:limit].decode(errors="ignore")
        text += f"\n[cut, the report in the artifact {suite}-test-reports has everything]"
    return text


def numbers(passed, failed, skipped):
    parts = [f"<b>{failed} failed</b>"] if failed else []
    if passed or not failed and not skipped:
        parts.append(f"{passed} passed")
    return ", ".join(parts + ([f"{skipped} skipped"] if skipped else []))


def table():
    print("## Test results\n\n| Suite | Result | Passed | Failed | Skipped | Time |")
    print("| --- | --- | ---: | ---: | ---: | ---: |")
    total = [0, 0, 0, 0]
    for suite, title in TITLES.items():
        report = Report(suite)
        values = [report.passed, report.failed, report.skipped, report.seconds]
        row = "- | - | - | -"
        if report.status not in ("skipped", "missing", "incomplete"):
            row = " | ".join([*map(str, values[:3]), duration(values[3])])
            total = [a + b for a, b in zip(total, values)]
        print(f"| {title[:-len(' tests')]} | {meaning(report.status)} | {row} |")
    print(f"| Total | | {' | '.join([*map(str, total[:3]), duration(total[3])])} |")


def badges():
    passed = 0
    for suite in TITLES:
        report = Report(suite)
        if report.status != "passed":
            sys.exit(f"Error: {TITLES[suite]}: {meaning(report.status)}")
        passed += report.passed
    try:
        percent, _, _ = read_coverage()
    except (FileNotFoundError, ValueError):
        sys.exit("Error: the coverage profile is missing or broken")
    # Commands for the Firefly III API, without version and help
    commands = len(re.findall("^[a-z]", read("cmd/internal/compose/testdata/commands.golden"), re.M))
    if not commands:
        sys.exit("Error: no commands found")
    print(json.dumps({"coverage": f"{percent}%", "tests": f"{passed} passed", "commands": str(commands)},
                     separators=(",", ":")))


def errors(suite):
    links, sources, report = Links(), Sources(), Report(suite)

    def command(text):
        return text.replace("%", "%25").replace("\r", "%0D").replace("\n", "%0A")

    def prop(text):
        return command(text).replace(":", "%3A").replace(",", "%2C")

    failed = [case for case in report.cases if case.state == "failed" and case.counted]
    shown = failed if len(failed) <= MAX_ERRORS else failed[:MAX_ERRORS - 1]
    for case in shown:
        _, _, class_at, _, method_at, _ = sources.resolve(case)
        at = method_at or class_at
        place, title = "", f"{case.folder} {case.name}"
        if at and at[0] not in links.changed:  # GitHub shows annotations in the commit of the pull request
            place, title = f"file={prop(at[0])},line={at[1]},", case.name
        print(f"::error {place}title={prop(title)}::"
              f"{command(shorten(case, MAX_MESSAGE, suite) or 'The test has failed')}")
    if len(shown) < len(failed):
        print(f"::error title={TITLES[suite]}::{len(failed) - len(shown)} more tests have failed, see the summary")


def read_coverage():
    """The unit test coverage in percent with one decimal, and for each package and in total the uncovered and all
    statements. The calculation is that of "go tool cover -func"."""
    mode, *lines = read(REPORTS / "unit-coverage.out").splitlines() or [""]
    blocks, covered, packages = {}, set(), defaultdict(lambda: [0, 0])
    for block, statements, count in map(str.split, lines):
        blocks[block] = int(statements)
        if int(count) > 0:
            covered.add(block)
    for block, statements in blocks.items():
        package = packages[relative(os.path.dirname(block))]
        package[0] += 0 if block in covered else statements
        package[1] += statements
    missed, total = [sum(column) for column in zip([0, 0], *packages.values())]
    if not mode.startswith("mode:") or not total:
        raise ValueError
    return f"{100 * (total - missed) / total:.1f}", packages, (missed, total)


def coverage_note():
    """One line about the coverage for the summary of the unit tests."""
    try:
        percent, _, (missed, total) = read_coverage()
    except FileNotFoundError:
        return "**Coverage: no report**"
    except ValueError:
        return "**Coverage: report broken**"
    minimum = threshold("COVERAGE_MIN")
    note = f"Coverage: {percent}% (threshold {minimum:g}%)" if float(percent) >= minimum else \
        f"**Coverage: {percent}%, below the threshold of {minimum:g}%**"
    return f"{note}, {missed} of {total} statements uncovered"


def coverage():
    """The functions below 100% as (path, line, name, remark), and a table of the packages as HTML."""
    try:
        _, packages, _ = read_coverage()
    except (FileNotFoundError, ValueError):
        return [], ""  # The summary of the unit tests says so
    text = ('<table><tr><th>Package</th><th align="right">Coverage</th>'
            '<th align="right">Uncovered statements</th></tr>\n')
    rows = [(100 * (total - missed) / total, name, missed, total)
            for name, (missed, total) in packages.items() if total]
    for percent, name, missed, total in sorted(rows):
        text += (f'<tr><td><code>{html(name)}</code></td><td align="right">{percent:.1f}%</td>'
                 f'<td align="right">{missed} of {total}</td></tr>\n')
    text += "</table>"
    path = REPORTS / "unit-coverage.txt"  # Lines "<module>/<path>:<line>:  <function>  <percent>%"
    functions = sorted(
        (float(percent), relative(file), int(line), name) for file, line, name, percent in re.findall(
            r"^(\S+?):(\d+):\s+(\S+)\s+(\d+\.\d)%$", read(path) if path.exists() else "", re.M))
    if not functions:
        return [], text + "<p>The list of the functions is missing.</p>"
    below = [(file, line, name, f"{percent}%") for percent, file, line, name in functions if percent < 100]
    text += f"<p>Functions below 100%: {len(below)}, fully covered: {len(functions) - len(below)}</p>"
    return below, text


def mutation_note():
    """One line about the mutation tests for the summary of the unit tests, with the checks of "make mutation-test"."""
    try:
        report = json.loads(read(REPORTS / "mutation.json"))
        verdict, efficacy, tested = report["verdict"], report["test_efficacy"], report["verdict"]["tested"]
        counts = [report["mutants_" + name] for name in (
            "killed", "lived", "not_covered", "timed_out", "run_timed_out", "errored")]
        lists = [report["files"], *(file["mutations"] for file in report["files"])]
        if any(type(value) not in (int, float) for value in [efficacy, tested, *counts]) or any(
                type(value) is not list for value in lists):
            raise ValueError
        minimum, min_tested = threshold("MUTATION_EFFICACY_MIN"), threshold("MUTATION_TESTED_MIN")
        # Rounded down below the threshold, so that 89.96 is not shown as 90
        shown = f"{math.floor(efficacy * 10 + (0 if efficacy < minimum else 0.5)) / 10:g}%"
        if efficacy < minimum:
            note = f"**Mutation test efficacy: {shown}, below the threshold of {minimum:g}%**"
        elif tested < min_tested:
            note = f"**Mutation tests: only {tested} mutants tested, the minimum is {min_tested:g}**"
        elif verdict.get("pass") is not True:
            note = f"**Mutation tests failed: {', '.join(verdict.get('reasons') or [])}**"
        else:
            note = f"Mutation test efficacy: {shown} (threshold {minimum:g}%)"
    except FileNotFoundError:
        return "**Mutation tests: no report**"
    except (AttributeError, KeyError, TypeError, ValueError):
        return "**Mutation tests: report broken**"
    killed, lived, not_covered, timed_out, run_timed_out, errored = counts
    return (f"{note}, {killed} killed, {lived} survived, {not_covered} not covered, "
            f"{timed_out + run_timed_out} timed out, {errored} without a verdict")


def survivors():
    """The mutants that no unit test noticed as (path, line, name, remark), also if the numbers are broken."""
    try:
        files = json.loads(read(REPORTS / "mutation.json"))["files"]
        lived = [(str(file.get("file_name")), mutant.get("line"), mutant.get("column"), mutant)
                 for file in files for mutant in file["mutations"] if mutant.get("status") == "LIVED"]
    except (AttributeError, FileNotFoundError, KeyError, TypeError, ValueError):
        return []  # The summary of the unit tests says so
    lived.sort(key=lambda item: (item[0], number(item[1]), number(item[2])))
    return [(path, line, str(mutant.get("function")), f"{mutant.get('type')}, line {line}, column {column}")
            for path, line, column, mutant in lived]


def details():
    links = Links()

    def collapse(title, items, text=""):
        """A collapsed list of (path, line, name, remark), grouped by file in the order of the items."""
        if not items and not text:
            return
        if len(items) > MAX_ITEMS:
            print(f"{title}: only the first {MAX_ITEMS} of {len(items)} entries are listed.\n")
        files = defaultdict(str)
        for path, line, name, remark in items[:MAX_ITEMS]:
            files[path] += f"<li>{links.link(name, (path, line))} {html(remark)}</li>\n"
        entries = "".join(f"<li><code>{html(path)}</code><ul>\n{text}</ul></li>\n" for path, text in files.items())
        print(f"<details><summary>{title}</summary>{text}")
        print((f"<ul>\n{entries}</ul>\n" if entries else "") + "</details>\n")

    collapse("Coverage by package", *coverage())
    collapse("Mutants that no unit test noticed", survivors())


class Node:
    """A class, method or subtest in the list of the tests."""

    def __init__(self, name):
        self.name, self.case, self.children, self.has_failed = name, None, {}, False
        self.counts = {"passed": 0, "failed": 0, "skipped": 0}


def tests(suite):
    links, sources, report = Links(), Sources(), Report(suite)
    outputs = left_out = 0

    def outcome(case, with_state=True):
        """What follows the name of a test: nothing if it has passed, otherwise state and output."""
        nonlocal outputs, left_out
        if not case or case.state == "passed":
            return ""
        text = html(shorten(case, MAX_OUTPUT, suite))
        if text and outputs + size(text) > MAX_OUTPUTS:
            left_out += 1
            text = "[left out]"
        outputs += size(text)
        return (f" <b>{case.state}</b>" if with_state else "") + (f"<pre>{text}</pre>" if text else "")

    def bullets(items):
        return "<ul>\n" + "".join(f"<li>{item}</li>\n" for item in items) + "</ul>" if items else ""

    classes, grouped = {}, {key[:2] for key in [*sources.suites, *sources.places] if len(key) == 3 and key[2]}
    for case in report.cases:
        shown, run, class_at, method, method_at, subtest = sources.resolve(case)
        node = classes.setdefault((case.folder, run, shown), Node(links.link(shown, class_at)))
        node.has_failed |= case.state == "failed"
        node.counts[case.state] += case.counted
        if method or subtest:
            node = node.children.setdefault(method, Node(method and links.link(method, method_at)))
        if subtest:
            if not case.counted and case.state != "failed":
                continue
            node = node.children.setdefault(subtest, Node(f"<code>{html(subtest)}</code>"))
        node.case = case

    def render(folder, run, shown, node):
        """The HTML of a class."""
        items, seconds = [], 0
        own = outcome(node.case, with_state=False)
        for method in node.children.values():
            subtests = [child.name + outcome(child.case) for child in method.children.values()]
            if method.name:
                time = method.case.seconds if method.case else 0
                seconds += time
                items.append(method.name + timed(time) + outcome(method.case) + bullets(subtests))
            else:
                items += subtests
        # The time of a function that also runs other classes says nothing about this one
        if node.case and (folder, run) not in grouped:
            seconds = node.case.seconds
        only_itself = node.case and node.case.state == "failed" and not node.counts["failed"]
        return (f"<details{' open' if node.has_failed and report.failed <= MAX_OPEN else ''}><summary>{node.name}: "
                + numbers(**node.counts) + (", <b>failed</b>" if only_itself else "") + timed(seconds) + "</summary>"
                + (f"<p>Runs as <code>{html(run)}</code></p>" if shown != run else "")
                + own + bullets(items) + "</details>\n")

    classes = {key: node for key, node in classes.items() if node.has_failed or any(node.counts.values())}
    packages, cut, total = defaultdict(str), 0, 0
    for key, node in sorted(classes.items(), key=lambda item: not item[1].has_failed):
        text = render(*key, node)
        if total + size(text) > MAX_SUMMARY:
            cut += 1
            continue
        total += size(text)
        packages[key[0]] += text

    folders, status = len({folder for folder, _, _ in classes}), report.status
    summary = (numbers(report.passed, report.failed, report.skipped) + timed(report.seconds) +
               f", {len(classes)} test class{'' if len(classes) == 1 else 'es'}"
               f" in {folders} package{'' if folders == 1 else 's'}")
    if status in ("skipped", "missing") or status == "empty" and not classes:
        summary = meaning(status)
    elif status == "incomplete":
        summary = meaning(status) + ". Only the tests that it contains are listed, more can have failed."
    elif status == "failed" and not report.failed:
        summary = f"{meaning(status)}, but the report names no failed test: {summary}"
    elif status not in ("passed", "failed"):
        summary = f"{meaning(status)}: {summary}"
    print(f"### {TITLES[suite]}\n\n{summary}\n")
    if suite == "unit":
        print(f"{coverage_note()}\n\n{mutation_note()}\n")
    if left_out:
        print(f"The output of {left_out} tests is left out, because the summary would be too large.\n")
    if cut:
        print(f"{cut} test classes are left out, because the summary would be too large.\n")
    if packages:
        print(f"<details{' open' if report.failed else ''}><summary>Tests by class</summary>")
        print("<p>Tests without a remark have passed.</p>\n<dl>")
        for folder, text in packages.items():
            print(f"<dt><code>{html(folder)}</code></dt><dd>\n{text}</dd>")
        print("</dl></details>")


COMMANDS = {("table",): table, ("details",): details, ("badges",): badges}
for name in TITLES:
    COMMANDS["list", name] = lambda suite=name: tests(suite)
    COMMANDS["errors", name] = lambda suite=name: errors(suite)

if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf-8")
    if tuple(sys.argv[1:]) not in COMMANDS:
        sys.exit("Error: usage: test-summary.py table | list <suite> | details | errors <suite> | badges")
    COMMANDS[tuple(sys.argv[1:])]()
