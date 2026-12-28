//go:build e2e

package e2e_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"maps"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/stretchr/testify/suite"
)

const (
	// pageLimit is the page size of [groupSuite.allPages].
	pageLimit = "100"
	// inputDir is the directory in the CLI container where the files of [cliInput] are mounted, read-only.
	inputDir = "/in"
	// dryRun is the flag of every operation that changes something: it prints the request instead of sending it.
	dryRun = "--dry-run"
	// confirmFlag is the flag without which `data destroy`, `data purge` and `users delete` refuse to run.
	confirmFlag = "--yes"
	// allFlag is the flag of every operation that answers with one page of a list: it prints the entries of all pages.
	allFlag = "--all"
	// readOnlyFlag is the global flag that refuses every operation that changes something; envReadOnly is its variable.
	readOnlyFlag = "--read-only"
	envReadOnly  = "FIREFLY_READ_ONLY"
	// unknownID is an object id that no instance of a test run reaches.
	unknownID = "999999999"
	// notAnID is the reason to refuse an ID.
	notAnID = "an ID is a number from 1 to 2147483646, written in digits only"
)

// cliInput is what one CLI run gets besides its arguments.
type cliInput struct {
	// stdin is piped into the standard input of the CLI.
	stdin string
	// env overrides or adds variables of the CLI environment of the instance, for example a wrong FIREFLY_TOKEN.
	env map[string]string
	// files maps file names to contents. They are written to a temporary directory mounted at inputDir; the CLI
	// arguments name them by [inputPath].
	files map[string]string
}

// inputPath returns the path in the CLI container of the file name of [cliInput.files].
func inputPath(name string) string {
	return inputDir + "/" + name
}

// batchLine is one line of the output of a `--batch` run (docs/reference.md, "Batch output"). Unknown keys fail the
// decoding, so a line that carries more than the contract, such as an HTTP status, fails the test.
type batchLine struct {
	Input  string              `json:"input"`
	Line   int                 `json:"line"`
	Result string              `json:"result"`
	Kind   string              `json:"kind"`
	Error  string              `json:"error"`
	Body   json.RawMessage     `json:"body"`
	Fields map[string][]string `json:"fields"`
}

// groupSuite is embedded by the suite of every command group. It runs the CLI image against an instance of env and
// reads its JSON output.
type groupSuite struct {
	suite.Suite

	env    *fireflyEnv
	client *http.Client
}

func (s *groupSuite) SetupSuite() {
	requireImage(s.T(), envCLIImage)
	s.client = &http.Client{Timeout: httpTimeout}
}

// run runs `ff3 args...` against f with empty standard input and returns the output and exit code.
func (s *groupSuite) run(f *firefly, args ...string) dockerResult {
	s.T().Helper()

	return s.runWith(f, cliInput{}, args...)
}

// runWith runs `ff3 args...` in the CLI image on the test network against f, with the input in.
func (s *groupSuite) runWith(f *firefly, in cliInput, args ...string) dockerResult {
	s.T().Helper()

	env := f.cliEnv()
	maps.Copy(env, in.env)
	opts := containerOptions{network: s.env.network, env: env, stdin: in.stdin}
	if len(in.files) > 0 {
		opts.volumes = []string{s.writeInputs(in.files) + ":" + inputDir + ":ro"}
		// The directory is not readable by others; the CLI user reads it through the group of the test process.
		opts.groupAdd = strconv.Itoa(os.Getgid())
	}

	return runContainer(s.T(), image(s.T(), envCLIImage), opts, args...)
}

// writeInputs writes files into a new directory of the test, readable by owner and group, and returns its path.
func (s *groupSuite) writeInputs(files map[string]string) string {
	s.T().Helper()

	dir := filepath.Join(s.T().TempDir(), "in")
	s.Require().NoError(os.Mkdir(dir, 0o750))
	root, err := os.OpenRoot(dir)
	s.Require().NoError(err)
	for name, content := range files {
		file, err := root.Create(name)
		s.Require().NoError(err)
		_, err = file.WriteString(content)
		s.Require().NoError(err)
		s.Require().NoError(file.Close())
	}
	s.Require().NoError(root.Close())

	return dir
}

// requireJSON requires exit code 0 and exactly one JSON value on stdout, and returns it decoded.
func (s *groupSuite) requireJSON(res dockerResult) any {
	s.T().Helper()

	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)

	return s.decodeJSON([]byte(res.stdout))
}

// requireJSONStream requires exit code 0 and returns the JSON values on stdout in order, one per request of a run
// with several inputs.
func (s *groupSuite) requireJSONStream(res dockerResult) []any {
	s.T().Helper()

	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
	dec := json.NewDecoder(strings.NewReader(res.stdout))
	dec.UseNumber()
	var values []any
	for {
		var v any
		err := dec.Decode(&v)
		if errors.Is(err, io.EOF) {
			return values
		}
		s.Require().NoError(err, "decode JSON: %s", res.stdout)
		values = append(values, v)
	}
}

// Section headers of an operation help.
const (
	helpArguments  = "Arguments:"
	helpFlags      = "Flags:"
	helpBodyFields = "Body fields (JSON from stdin or files):"
	helpRawBody    = "Body: raw bytes from stdin or one file"
	helpExamples   = "Examples:"
	// helpIndent is the indent of an entry line; descriptions and value lists are indented by two of them and more.
	helpIndent = "  "
	// helpDetail is the indent of the description line and of the value list of an entry.
	helpDetail = "        "
	// helpOneOf starts the value list of an enum flag, after helpDetail.
	helpOneOf = "one of: "
	// helpKey starts the line with the batch query key of a flag, after helpDetail.
	helpKey = "batch query key: "
	// helpRequired follows the name of a body field that ff3 requires.
	helpRequired = " (required: without it Firefly III loses the current value, which 'get' shows)"
)

// missingFields returns the message for a body that lacks the fields names, which ff3 requires for the operation.
func missingFields(names ...string) string {
	return "missing fields: " + strings.Join(names, ", ") +
		"; without them Firefly III loses the current values"
}

// helpFlag is one entry of the Flags section of an operation help, without its description text, which tests do not
// assert.
type helpFlag struct {
	// entry is the entry line without its indent: `--<flag>`, then the type word unless the flag is boolean, for
	// example `--type string` or `--accounts integer (repeatable)`.
	entry string
	// oneOf is the value list of an enum flag as printed after `one of: `, in spec order; empty for other flags.
	oneOf string
	// required tells whether the description line ends with `(required)`.
	required bool
	// key is the name of the parameter in the query of a batch envelope, as printed after `batch query key: `. It is
	// empty for a flag of the same name, whose entry has no such line.
	key string
}

// accountsFlag returns the entry of the repeatable `--accounts` of the operations that filter by asset accounts.
func accountsFlag() helpFlag {
	return helpFlag{entry: "--accounts integer (repeatable)", key: "accounts[]"}
}

// batchFlag returns the entry of `--batch`, which follows the API flags of every operation that supports batch mode.
func batchFlag() helpFlag {
	return helpFlag{entry: "--batch"}
}

// operationHelp is the layout of `ff3 help <group> <verb>` apart from the summary and the description texts.
type operationHelp struct {
	// usage is the whole usage line.
	usage string
	// args are the path arguments as `<name>`, in path order.
	args []string
	// flags are the entries of the Flags section in order, without `--all` and those that the fields below stand for:
	// `--print-fields`, `--dry-run` and `--yes`. These follow in this order, and an operation without them must not list
	// them. An operation with `--page` must list `--all` in front of `--batch`.
	flags []helpFlag
	// body are the top-level body fields of a JSON body in spec order; nil for an operation without a JSON body. An
	// operation with a JSON body must list `--print-fields` and `--dry-run`.
	body []string
	// rawBody tells whether the operation takes a binary body. Such an operation must list `--dry-run`.
	rawBody bool
	// changes tells that an operation without a body changes something, so it must list `--dry-run`.
	changes bool
	// confirm tells whether the operation must list `--yes`.
	confirm bool
	// examples tells whether the help ends with two examples: a call with `--dry-run`, then the same call without it.
	examples bool
}

// allFlags returns the entries of the whole Flags section: flags with `--all`, then the ones that the other fields
// stand for.
func (h *operationHelp) allFlags() []helpFlag {
	flags := slices.Clone(h.flags)
	if slices.Contains(flags, helpFlag{entry: "--page integer"}) {
		if batch := slices.Index(flags, batchFlag()); batch >= 0 {
			flags = slices.Insert(flags, batch, helpFlag{entry: allFlag})
		}
	}
	if h.body != nil {
		flags = append(flags, helpFlag{entry: printFields})
	}
	if h.body != nil || h.rawBody || h.changes {
		flags = append(flags, helpFlag{entry: dryRun})
	}
	if h.confirm {
		flags = append(flags, helpFlag{entry: confirmFlag})
	}

	return flags
}

// requireOperationHelp requires exit code 0 and an operation help with the layout want on stdout: the usage line, a
// blank line, a summary, a blank line, then exactly the sections of want, each ended by a blank line or the end.
func (s *groupSuite) requireOperationHelp(res dockerResult, want operationHelp) {
	s.T().Helper()

	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
	lines := strings.Split(strings.TrimSuffix(res.stdout, "\n"), "\n")
	s.Require().GreaterOrEqual(len(lines), 4, "help:\n%s", res.stdout)
	s.Require().Equal(want.usage, lines[0], "usage line; help:\n%s", res.stdout)
	s.Require().Empty(lines[1], "line after the usage line; help:\n%s", res.stdout)
	s.Require().NotEmpty(lines[2], "summary; help:\n%s", res.stdout)
	s.Require().Empty(lines[3], "line after the summary; help:\n%s", res.stdout)

	want.flags = want.allFlags()
	headers, sections := s.helpSections(lines[4:])
	var wantHeaders []string
	if len(want.args) > 0 {
		wantHeaders = append(wantHeaders, helpArguments)
		s.Require().Equal(want.args, s.helpArgs(sections[helpArguments]), "arguments; help:\n%s", res.stdout)
	}
	if len(want.flags) > 0 {
		wantHeaders = append(wantHeaders, helpFlags)
		s.Require().Equal(want.flags, s.helpFlagEntries(sections[helpFlags]), "flags; help:\n%s", res.stdout)
	}
	if want.body != nil {
		wantHeaders = append(wantHeaders, helpBodyFields)
		fields := make([]string, 0, len(want.body))
		for _, field := range want.body {
			fields = append(fields, helpIndent+field)
		}
		s.Require().Equal(fields, sections[helpBodyFields], "body fields; help:\n%s", res.stdout)
	}
	if want.rawBody {
		wantHeaders = append(wantHeaders, helpRawBody)
		s.Require().Empty(sections[helpRawBody], "lines after %q; help:\n%s", helpRawBody, res.stdout)
	}
	if want.examples {
		wantHeaders = append(wantHeaders, helpExamples)
		s.Require().Len(sections[helpExamples], 2, "examples; help:\n%s", res.stdout)
		first, second := sections[helpExamples][0], sections[helpExamples][1]
		s.Require().Contains(first, " "+dryRun, "first example")
		s.Require().Equal(strings.Replace(first, " "+dryRun, "", 1), second, "second example")
	}
	s.Require().Equal(wantHeaders, headers, "sections; help:\n%s", res.stdout)
}

// helpSections splits the lines of an operation help after its summary into sections: a header line without indent,
// then its lines up to a blank line or the end. It returns the headers in order and the lines of each.
func (s *groupSuite) helpSections(lines []string) ([]string, map[string][]string) {
	s.T().Helper()

	var headers []string
	sections := map[string][]string{}
	for i := 0; i < len(lines); i++ {
		header := lines[i]
		s.Require().NotEmpty(header, "blank line %d instead of a section header in %q", i, lines)
		s.Require().False(strings.HasPrefix(header, " "), "line %q instead of a section header", header)
		s.Require().NotContains(sections, header, "section %q twice", header)
		headers = append(headers, header)
		sections[header] = []string{}
		for i+1 < len(lines) && lines[i+1] != "" {
			i++
			sections[header] = append(sections[header], lines[i])
		}
		i++
	}

	return headers, sections
}

// helpArgs returns the entries of the Arguments section lines, each followed by exactly one description line.
func (s *groupSuite) helpArgs(lines []string) []string {
	s.T().Helper()

	var args []string
	for i := 0; i < len(lines); i += 2 {
		s.Require().True(isHelpEntry(lines[i]), "argument entry %q", lines[i])
		s.Require().Less(i+1, len(lines), "no description after argument %q", lines[i])
		s.Require().True(strings.HasPrefix(lines[i+1], helpDetail), "description of argument %q: %q", lines[i],
			lines[i+1])
		args = append(args, strings.TrimPrefix(lines[i], helpIndent))
	}

	return args
}

// helpFlagEntries returns the entries of the Flags section lines: each entry line is followed by its description
// line, for an enum flag by its `one of:` line, for a flag whose parameter has another name by the `batch query key:`
// line, and for `--batch` by further lines with its example.
func (s *groupSuite) helpFlagEntries(lines []string) []helpFlag {
	s.T().Helper()

	var flags []helpFlag
	for i := 0; i < len(lines); i++ {
		s.Require().True(isHelpEntry(lines[i]), "flag entry %q", lines[i])
		flag := helpFlag{entry: strings.TrimPrefix(lines[i], helpIndent)}
		s.Require().Less(i+1, len(lines), "no description after flag %q", lines[i])
		i++
		s.Require().True(strings.HasPrefix(lines[i], helpDetail), "description of flag %q: %q", flag.entry, lines[i])
		flag.required = strings.HasSuffix(lines[i], "(required)")
		if i+1 < len(lines) && strings.HasPrefix(lines[i+1], helpDetail+helpOneOf) {
			i++
			flag.oneOf = strings.TrimPrefix(lines[i], helpDetail+helpOneOf)
		}
		if i+1 < len(lines) && strings.HasPrefix(lines[i+1], helpDetail+helpKey) {
			i++
			flag.key = strings.TrimPrefix(lines[i], helpDetail+helpKey)
		}
		// The example line of --batch and its wording belong to [BatchExampleSuite].
		for flag == batchFlag() && i+1 < len(lines) && strings.HasPrefix(lines[i+1], helpDetail) {
			i++
		}
		flags = append(flags, flag)
	}

	return flags
}

// isHelpEntry tells whether line is an entry line of an operation help: indented by exactly [helpIndent].
func isHelpEntry(line string) bool {
	return strings.HasPrefix(line, helpIndent) && len(line) > len(helpIndent) && line[len(helpIndent)] != ' '
}

// decodeJSON requires that data holds exactly one JSON value and returns it, with numbers as [json.Number].
func (s *groupSuite) decodeJSON(data []byte) any {
	s.T().Helper()

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	s.Require().NoError(dec.Decode(&v), "decode JSON: %s", data)
	s.Require().ErrorIs(dec.Decode(new(any)), io.EOF, "more than one JSON value: %s", data)

	return v
}

// requireFailure requires the exit code exitCode, nothing on stdout and a match of the regular expression pattern on
// stderr, for example `(?m)^error: firefly api: not found: `.
func (s *groupSuite) requireFailure(res dockerResult, exitCode int, pattern string) {
	s.T().Helper()

	s.Require().Equal(exitCode, res.exitCode, "exit code; stderr:\n%s", res.stderr)
	s.Require().Empty(res.stdout, "stdout of a failed run")
	s.Require().Regexp(pattern, res.stderr)
}

// requireInvalidID requires that ff3 refused a body from stdin, because value at path, such as
// `transactions[0].source_id`, is not an ID: exit code 2 and a line that names both. The end of the line is open.
func (s *groupSuite) requireInvalidID(res dockerResult, path string, value any) {
	s.T().Helper()

	s.requireFailure(res, 2, `(?m)^error: usage error: -: invalid request: `+
		regexp.QuoteMeta(path+": invalid value "+s.jsonBody(value)+", expected "))
}

// removal is a value of an ID field that removes the link to the object.
type removal struct {
	field string
	value any
}

// name returns the name of the subtest of the removal.
func (r removal) name() string {
	return fmt.Sprintf("%s %#v", r.field, r.value)
}

// splitRemovals returns the values with which 6.7.23 removes the budget, the category and the bill of a split, of a
// transaction as of a recurrence. It refuses the category "0", see the tests of both groups.
func splitRemovals() []removal {
	return []removal{
		{"budget_id", ""},
		{"budget_id", nil},
		{"budget_id", "0"},
		{"category_id", ""},
		{"category_id", nil},
		{"bill_id", ""},
		{"bill_id", nil},
		{"bill_id", "0"},
	}
}

// newCategoryName returns a unique category name.
func newCategoryName() string {
	return "e2e category " + randomSuffix()
}

// storeCategory creates a category with a unique name on f through the API, not the CLI, and returns its id.
func (s *groupSuite) storeCategory(f *firefly) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/categories", `{"name":"`+newCategoryName()+`"}`), "id")
}

// requireUsage requires exit code 2, nothing on stdout and line as one whole line on stderr. line is the exact wording,
// such as `error: usage error: no command given, see 'ff3 help about'`.
func (s *groupSuite) requireUsage(res dockerResult, line string) {
	s.T().Helper()

	s.Require().Equal(2, res.exitCode, "exit code; stderr:\n%s", res.stderr)
	s.Require().Empty(res.stdout, "stdout of a failed run")
	s.Require().Contains(strings.Split(strings.TrimSuffix(res.stderr, "\n"), "\n"), line, "stderr:\n%s", res.stderr)
}

// requirePlanned requires that a run with `--dry-run` ended with exit code 0 and printed one line for each of want, the
// JSON of the planned requests in order. The order of the keys in a line does not matter.
func (s *groupSuite) requirePlanned(res dockerResult, want ...string) {
	s.T().Helper()

	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
	lines := strings.Split(strings.TrimSuffix(res.stdout, "\n"), "\n")
	s.Require().Len(lines, len(want), "planned requests:\n%s", res.stdout)
	for i, request := range want {
		s.Require().JSONEq(request, lines[i], "planned request %d", i+1)
	}
}

// plannedLine is the output line of `--batch --dry-run` for the valid line number of standard input.
func plannedLine(number int) batchLine {
	return batchLine{Input: "-", Line: number, Result: "planned", Kind: "dry-run"}
}

// readOnlyLine returns the usage error line of the command `group verb`, which `--read-only` refuses.
func readOnlyLine(command string) string {
	return "error: usage error: " + command +
		": not allowed with --read-only, because it changes data, see 'ff3 help'"
}

// batch returns the lines of the output of a `--batch` run, one per stdout line. It does not check the exit code.
func (s *groupSuite) batch(res dockerResult) []batchLine {
	s.T().Helper()

	var lines []batchLine
	for line := range strings.Lines(res.stdout) {
		dec := json.NewDecoder(strings.NewReader(line))
		dec.DisallowUnknownFields()
		var bl batchLine
		s.Require().NoError(dec.Decode(&bl), "batch line %q; stderr:\n%s", line, res.stderr)
		lines = append(lines, bl)
	}

	return lines
}

// field returns the value at path in v, a value decoded from JSON, and fails the test if a key is missing or a value
// on the way is not an object.
func (s *groupSuite) field(v any, path ...string) any {
	s.T().Helper()

	for i, key := range path {
		obj, ok := v.(map[string]any)
		s.Require().True(ok, "%s is not an object: %v", strings.Join(path[:i], "."), v)
		v, ok = obj[key]
		s.Require().True(ok, "no %s in %v", strings.Join(path[:i+1], "."), obj)
	}

	return v
}

// str returns the string at path in v, see [groupSuite.field].
func (s *groupSuite) str(v any, path ...string) string {
	s.T().Helper()

	value, ok := s.field(v, path...).(string)
	s.Require().True(ok, "%s is not a string in %v", strings.Join(path, "."), v)

	return value
}

// items returns the array at path in v, see [groupSuite.field]; without path, v itself must be an array.
func (s *groupSuite) items(v any, path ...string) []any {
	s.T().Helper()

	value, ok := s.field(v, path...).([]any)
	s.Require().True(ok, "%s is not an array in %v", strings.Join(path, "."), v)

	return value
}

// allPages runs the list command `ff3 group verb --page N --limit pageLimit args...` for every page and returns
// the items of data of all pages, so that a test finds its own object wherever the server sorts it. args holds further
// operation flags, then the path arguments.
func (s *groupSuite) allPages(f *firefly, group, verb string, args ...string) []any {
	s.T().Helper()

	var all []any
	for page := 1; ; page++ {
		cmd := append([]string{group, verb, "--page", strconv.Itoa(page), "--limit", pageLimit}, args...)
		doc := s.requireJSON(s.run(f, cmd...))
		all = append(all, s.items(doc, "data")...)
		total, ok := s.field(doc, "meta", "pagination", "total_pages").(json.Number)
		s.Require().True(ok, "total_pages is not a number: %v", doc)
		pages, err := total.Int64()
		s.Require().NoError(err)
		if int64(page) >= pages {
			return all
		}
	}
}

// requireSecondPage requires that `ff3 group list --limit 1 --page 2` prints the second object of the list and
// nothing else. The API tells which one that is, so --page and --limit must both reach the server. The list must hold
// at least two objects.
func (s *groupSuite) requireSecondPage(f *firefly, group string) {
	s.T().Helper()

	status, doc := s.api(f, http.MethodGet, "/v1/"+group+"?limit=2&page=1", "")
	s.Require().Equal(http.StatusOK, status, "list %s: %v", group, doc)
	first := s.items(doc, "data")
	s.Require().Len(first, 2, "a second page needs two objects")

	page := s.requireJSON(s.run(f, group, "list", "--limit", "1", "--page", "2"))

	items := s.items(page, "data")
	s.Require().Len(items, 1, "items of page 2")
	s.Equal(s.str(first[1], "id"), s.str(items[0], "id"), "the item of page 2 must be the second object")
	s.Equal(json.Number("1"), s.field(page, "meta", "pagination", "per_page"))
	s.Equal(json.Number("2"), s.field(page, "meta", "pagination", "current_page"))
}

// api sends method /api+path with the JSON body, empty for none, from the test process to f with the owner's token
// and returns the status code and the decoded body, nil for an empty one. Tests use it for fixtures and for checks
// that must not depend on the CLI under test.
func (s *groupSuite) api(f *firefly, method, path, body string) (int, any) {
	s.T().Helper()

	req, err := http.NewRequestWithContext(s.T().Context(), method, f.hostURL+"/api"+path, strings.NewReader(body))
	s.Require().NoError(err)
	req.Header.Set("Accept", fireflyMediaType)
	req.Header.Set("Authorization", "Bearer "+f.token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.client.Do(req)
	s.Require().NoError(err)
	data, err := io.ReadAll(resp.Body)
	s.Require().NoError(err)
	s.Require().NoError(resp.Body.Close())
	if len(data) == 0 {
		return resp.StatusCode, nil
	}

	return resp.StatusCode, s.decodeJSON(data)
}

// raw sends method /api+path with the body bytes to f from the test process with the owner's token, as the content
// of an upload or for a binary answer (a download or an export), and returns the status code and the answer bytes.
func (s *groupSuite) raw(f *firefly, method, path string, body []byte) (int, []byte) {
	s.T().Helper()

	req, err := http.NewRequestWithContext(s.T().Context(), method, f.hostURL+"/api"+path, bytes.NewReader(body))
	s.Require().NoError(err)
	// 6.7.23 answers a download with only application/octet-stream in Accept with 406 Not Acceptable.
	req.Header.Set("Accept", attachmentMediaType+", application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Content-Type", attachmentMediaType)
	resp, err := s.client.Do(req)
	s.Require().NoError(err)
	data, err := io.ReadAll(resp.Body)
	s.Require().NoError(err)
	s.Require().NoError(resp.Body.Close())

	return resp.StatusCode, data
}

// apiStore sends POST /api+path with the JSON body to f through the API, not the CLI, requires success and returns
// the stored object, the data of the answer.
func (s *groupSuite) apiStore(f *firefly, path, body string) any {
	s.T().Helper()

	status, res := s.api(f, http.MethodPost, path, body)
	s.Require().Equal(http.StatusOK, status, "POST %s %s: %v", path, body, res)

	return s.field(res, "data")
}

// apiData returns the data of GET /api+path on f, read through the API, or nil if the server answers 404.
func (s *groupSuite) apiData(f *firefly, path string) any {
	s.T().Helper()

	status, res := s.api(f, http.MethodGet, path, "")
	if status == http.StatusNotFound {
		return nil
	}
	s.Require().Equal(http.StatusOK, status, "GET %s: %v", path, res)

	return s.field(res, "data")
}

// apiAll returns the items of data of every page of the list GET /api+path?query on f, read through the API.
func (s *groupSuite) apiAll(f *firefly, path string, query url.Values) []any {
	s.T().Helper()

	query = maps.Clone(query)
	if query == nil {
		query = url.Values{}
	}
	query.Set("limit", pageLimit)
	var all []any
	for page := 1; ; page++ {
		query.Set("page", strconv.Itoa(page))
		status, res := s.api(f, http.MethodGet, path+"?"+query.Encode(), "")
		s.Require().Equal(http.StatusOK, status, "GET %s: %v", path, res)
		all = append(all, s.items(res, "data")...)
		total, ok := s.field(res, "meta", "pagination", "total_pages").(json.Number)
		s.Require().True(ok, "total_pages is not a number: %v", res)
		pages, err := total.Int64()
		s.Require().NoError(err)
		if int64(page) >= pages {
			return all
		}
	}
}

// ids returns the ids of the JSON:API objects in items.
func (s *groupSuite) ids(items []any) []string {
	s.T().Helper()

	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, s.str(item, "id"))
	}

	return ids
}

// equalDecimal asserts that the decimal string got has the value want. PostgreSQL returns stored amounts and rates
// with the scale of their column ("1.500000000000"), while a write answers with the value as sent ("1.5").
func (s *groupSuite) equalDecimal(want, got string, msgAndArgs ...any) {
	s.T().Helper()

	wantRat, ok := new(big.Rat).SetString(want)
	s.Require().True(ok, "want %q is not a decimal", want)
	gotRat, ok := new(big.Rat).SetString(got)
	s.Require().True(ok, "value %q is not a decimal", got)
	if len(msgAndArgs) == 0 {
		msgAndArgs = []any{"value %q, want %q", got, want}
	}
	s.Zero(wantRat.Cmp(gotRat), msgAndArgs...)
}

// jsonBody returns v encoded as JSON, for request bodies and CLI inputs built from maps.
func (s *groupSuite) jsonBody(v any) string {
	s.T().Helper()

	data, err := json.Marshal(v)
	s.Require().NoError(err)

	return string(data)
}

// unknownFields returns the keys of the object v that are not in known, sorted and joined as in the message of the
// strict body check ("a, b, c").
func (s *groupSuite) unknownFields(v any, known []string) string {
	s.T().Helper()

	obj, ok := v.(map[string]any)
	s.Require().True(ok, "not an object: %v", v)
	var unknown []string
	for _, key := range slices.Sorted(maps.Keys(obj)) {
		if !slices.Contains(known, key) {
			unknown = append(unknown, key)
		}
	}

	return strings.Join(unknown, ", ")
}

// newAccountName returns a unique account name.
func newAccountName() string {
	return "e2e account " + randomSuffix()
}

// assetAccount returns the JSON body of an asset account named name, with the fields the server requires.
func assetAccount(name string) string {
	return `{"name":"` + name + `","type":"asset","account_role":"defaultAsset"}`
}

// storeAccount creates an asset account with a unique name on f through the API, not the CLI, and returns its id.
func (s *groupSuite) storeAccount(f *firefly) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/accounts", assetAccount(newAccountName())), "id")
}

// withoutNullValues returns v, a value decoded from JSON, without its null values at any depth, as
// `jq 'del(..|nulls)'` does: null members of objects and null elements of arrays are dropped. 6.7.23 rejects an
// explicit null in several fields that the spec marks nullable, for example auto_budget_type of a budget, end_date of
// a bill and object_group_id of a piggy bank, so a read-modify-write body drops them.
func withoutNullValues(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, value := range v {
			if value != nil {
				out[key] = withoutNullValues(value)
			}
		}

		return out
	case []any:
		out := make([]any, 0, len(v))
		for _, value := range v {
			if value != nil {
				out = append(out, withoutNullValues(value))
			}
		}

		return out
	default:
		return v
	}
}

// withdrawal returns the body of a transaction with one withdrawal split of amount on date (YYYY-MM-DD) from the
// asset account sourceID to an expense account that the server creates, named after the unique description.
func withdrawal(sourceID, description, date, amount string) map[string]any {
	return map[string]any{"transactions": []any{map[string]any{
		"type":             "withdrawal",
		"description":      description,
		"date":             date,
		"amount":           amount,
		"source_id":        sourceID,
		"destination_name": description + " shop",
	}}}
}

// storeTransaction creates the transaction body on f through the API, not the CLI, and returns the id of the
// transaction group and the journal id of its first split.
func (s *groupSuite) storeTransaction(f *firefly, body map[string]any) (string, string) {
	s.T().Helper()

	group := s.apiStore(f, "/v1/transactions", s.jsonBody(body))
	splits := s.items(group, "attributes", "transactions")
	s.Require().NotEmpty(splits, "no split in %v", group)

	return s.str(group, "id"), s.str(splits[0], "transaction_journal_id")
}

// storeAttachment creates an attachment record without content for the object attachableType attachableID on f
// through the API, not the CLI, and returns its id.
func (s *groupSuite) storeAttachment(f *firefly, attachableType, attachableID string) string {
	s.T().Helper()

	body := s.jsonBody(map[string]string{
		"filename":        "e2e-" + randomSuffix() + ".txt",
		"attachable_type": attachableType,
		"attachable_id":   attachableID,
	})

	return s.str(s.apiStore(f, "/v1/attachments", body), "id")
}

// storePiggyBank creates a piggy bank with a unique name on the asset account accountID on f through the API, not the
// CLI, and returns its id. The body is the one the server needs (docs/firefly-iii-api.md, "Body fields"): account_id in
// accounts and a currency.
func (s *groupSuite) storePiggyBank(f *firefly, accountID string) string {
	s.T().Helper()

	body := s.jsonBody(map[string]any{
		"name":                      "e2e piggy bank " + randomSuffix(),
		"accounts":                  []any{map[string]string{"account_id": accountID, "current_amount": "0"}},
		"target_amount":             "100",
		"start_date":                "2026-01-01",
		"transaction_currency_code": seededPrimaryCurrency,
	})

	return s.str(s.apiStore(f, "/v1/piggy-banks", body), "id")
}

// notFoundLine is the stderr line of a run whose object does not exist: the server answers 404 with the JSON message
// "Resource not found" (docs/reference.md, "Error messages").
const notFoundLine = `(?m)^error: firefly api: not found: Resource not found$`

// requireNotFound requires exit code 1, nothing on stdout and [notFoundLine] on stderr.
func (s *groupSuite) requireNotFound(res dockerResult) {
	s.T().Helper()

	s.requireFailure(res, 1, notFoundLine)
}

// withSplit returns the transaction body, a body built by [withdrawal], with fields set on its first split.
func (s *groupSuite) withSplit(body, fields map[string]any) map[string]any {
	s.T().Helper()

	splits, ok := body["transactions"].([]any)
	s.Require().True(ok, "no splits in %v", body)
	split, ok := splits[0].(map[string]any)
	s.Require().True(ok, "split is not an object: %v", splits[0])
	maps.Copy(split, fields)

	return body
}

// withoutNulls returns the keys of the object v whose values are not null, with their values without nulls at any
// depth, see [withoutNullValues]: a read-modify-write body stripped to keys, as `jq '{<keys>} | del(..|nulls)'` does.
func (s *groupSuite) withoutNulls(v any, keys []string) map[string]any {
	s.T().Helper()

	obj, ok := v.(map[string]any)
	s.Require().True(ok, "not an object: %v", v)
	out := map[string]any{}
	for _, key := range keys {
		if value, ok := obj[key]; ok && value != nil {
			out[key] = withoutNullValues(value)
		}
	}

	return out
}

// requirePaged requires that a list pages by one item: for page 1, 2, ... up to its total_pages, list(page) returns
// the decoded output of the list command with `--page page --limit 1`, which must hold at most one item, per_page 1
// and current_page page. The items of all pages must contain own, the ids of at least two objects of the test, so a
// second page is read. Neither the number of pages nor the number of items is asserted.
func (s *groupSuite) requirePaged(own []string, list func(page string) any) {
	s.T().Helper()

	s.Require().GreaterOrEqual(len(own), 2, "a second page needs at least two own objects")
	var ids []string
	for page := 1; ; page++ {
		doc := list(strconv.Itoa(page))
		items := s.items(doc, "data")
		s.Require().LessOrEqual(len(items), 1, "items of page %d: %v", page, doc)
		s.Require().Equal(json.Number("1"), s.field(doc, "meta", "pagination", "per_page"), "per_page: %v", doc)
		s.Require().Equal(json.Number(strconv.Itoa(page)), s.field(doc, "meta", "pagination", "current_page"),
			"current_page: %v", doc)
		ids = append(ids, s.ids(items)...)
		total, ok := s.field(doc, "meta", "pagination", "total_pages").(json.Number)
		s.Require().True(ok, "total_pages is not a number: %v", doc)
		pages, err := total.Int64()
		s.Require().NoError(err)
		if int64(page) >= pages {
			break
		}
	}
	s.Require().Subset(ids, own, "the own objects must be on the pages")
}

// newBudgetName returns a unique budget name.
func newBudgetName() string {
	return "e2e budget " + randomSuffix()
}

// storeBudget creates a budget with a unique name on f through the API, not the CLI, and returns its id.
func (s *groupSuite) storeBudget(f *firefly) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/budgets", `{"name":"`+newBudgetName()+`"}`), "id")
}

// storeBudgetLimit creates a limit of amount from start to end (YYYY-MM-DD) in the primary currency on the budget
// budgetID on f through the API, not the CLI, and returns its id. 6.7.23 refuses dates from 2038-01-17 on.
func (s *groupSuite) storeBudgetLimit(f *firefly, budgetID, start, end, amount string) string {
	s.T().Helper()

	body := s.jsonBody(map[string]string{
		"start": start, "end": end, "amount": amount, "currency_code": seededPrimaryCurrency,
	})

	return s.str(s.apiStore(f, "/v1/budgets/"+budgetID+"/limits", body), "id")
}

// newBillName returns a unique bill (subscription) name.
func newBillName() string {
	return "e2e bill " + randomSuffix()
}

// bill returns the JSON body of an active monthly bill named name of 10 to 20 in the primary currency, first due on
// date (YYYY-MM-DD). The server stores a bill without active as inactive.
func bill(name, date string) map[string]any {
	return map[string]any{
		"name":          name,
		"amount_min":    "10",
		"amount_max":    "20",
		"date":          date,
		"repeat_freq":   "monthly",
		"active":        true,
		"currency_code": seededPrimaryCurrency,
	}
}

// storeBill creates the bill of [bill] with a unique name, due monthly from date, on f through the API endpoint
// /v1/<group> (bills or subscriptions, the same objects), not the CLI, and returns its id and name.
func (s *groupSuite) storeBill(f *firefly, group, date string) (string, string) {
	s.T().Helper()

	name := newBillName()

	return s.str(s.apiStore(f, "/v1/"+group, s.jsonBody(bill(name, date))), "id"), name
}

// storeBillRule creates a rule group and in it a rule whose action links a journal to the bill named billName, on f
// through the API, not the CLI, and returns the rule id. Its trigger matches no journal of the run.
func (s *groupSuite) storeBillRule(f *firefly, billName string) string {
	s.T().Helper()

	group := s.str(s.apiStore(f, "/v1/rule-groups", `{"title":"e2e rule group `+randomSuffix()+`"}`), "id")
	body := s.jsonBody(map[string]any{
		"title":         "e2e rule " + randomSuffix(),
		"rule_group_id": group,
		"trigger":       "store-journal",
		"triggers":      []any{map[string]string{"type": "description_contains", "value": randomSuffix()}},
		"actions":       []any{map[string]string{"type": "link_to_bill", "value": billName}},
	})

	return s.str(s.apiStore(f, "/v1/rules", body), "id")
}

// transactionTypeFilter is the value list of the query enum TransactionTypeFilter, the --type flag of the
// list-transaction operations, in spec order.
const transactionTypeFilter = "all, withdrawal, withdrawals, expense, deposit, deposits, income, transfer, " +
	"transfers, opening_balance, reconciliation, special, specials, default"

// storeExpenseAccount creates an expense account with a unique name on f through the API, not the CLI, and returns its
// id.
func (s *groupSuite) storeExpenseAccount(f *firefly) string {
	s.T().Helper()

	body := `{"name":"e2e expense account ` + randomSuffix() + `","type":"expense"}`

	return s.str(s.apiStore(f, "/v1/accounts", body), "id")
}

// recurrence returns the body of a recurring withdrawal titled title, on the first day of every month of 2030, of 1
// from the asset account sourceID to the expense account destinationID, with the fields of RecurrenceStore only. The
// description is set because 6.7.23 rejects an update of a recurrence whose description is empty.
func recurrence(title, sourceID, destinationID string) map[string]any {
	return map[string]any{
		"type":         "withdrawal",
		"title":        title,
		"description":  "e2e recurrence description",
		"first_date":   "2030-01-01",
		"repeat_until": "2030-12-31",
		"repetitions":  []any{map[string]any{"type": "monthly", "moment": "1"}},
		"transactions": []any{map[string]any{
			"description": title + " transaction", "amount": "1", "source_id": sourceID, "destination_id": destinationID,
		}},
	}
}

// storeRecurrence creates the recurrence of [recurrence] with a unique title between own accounts on f through the
// API, not the CLI, and returns its id and title.
func (s *groupSuite) storeRecurrence(f *firefly) (string, string) {
	s.T().Helper()

	title := "e2e recurrence " + randomSuffix()
	body := s.jsonBody(recurrence(title, s.storeAccount(f), s.storeExpenseAccount(f)))

	return s.str(s.apiStore(f, "/v1/recurrences", body), "id"), title
}

// newRuleGroupTitle returns a unique rule group title.
func newRuleGroupTitle() string {
	return "e2e rule group " + randomSuffix()
}

// storeRuleGroup creates a rule group with a unique title on f through the API, not the CLI, and returns its id.
func (s *groupSuite) storeRuleGroup(f *firefly) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/rule-groups", `{"title":"`+newRuleGroupTitle()+`"}`), "id")
}

// newRuleTitle returns a unique rule title.
func newRuleTitle() string {
	return "e2e rule " + randomSuffix()
}

// rule returns the body of a rule titled title in the rule group groupID, run on the journal event trigger (a value
// of RuleTriggerType), whose only trigger matches the journals whose description contains marker and whose only action
// sets their notes to notes. With a unique marker it matches only the test's own journals.
func rule(title, groupID, trigger, marker, notes string) map[string]any {
	return map[string]any{
		"title":         title,
		"rule_group_id": groupID,
		"trigger":       trigger,
		"triggers":      []any{map[string]any{"type": "description_contains", "value": marker}},
		"actions":       []any{map[string]any{"type": "set_notes", "value": notes}},
	}
}

// storeRule creates the rule of [rule] with a unique title in the rule group groupID on f through the API, not the
// CLI, run on update-journal, so that storing a journal does not run it. It returns the rule id.
func (s *groupSuite) storeRule(f *firefly, groupID, marker, notes string) string {
	s.T().Helper()

	body := s.jsonBody(rule(newRuleTitle(), groupID, "update-journal", marker, notes))

	return s.str(s.apiStore(f, "/v1/rules", body), "id")
}

// splitNotes returns the notes of the first split of the transaction group id on f, read through the API; nil if it
// has none.
func (s *groupSuite) splitNotes(f *firefly, id string) any {
	s.T().Helper()

	splits := s.items(s.apiData(f, "/v1/transactions/"+id), "attributes", "transactions")
	s.Require().NotEmpty(splits, "transaction %s has no split", id)

	return s.field(splits[0], "notes")
}

// newLinkTypeName returns a unique link type name.
func newLinkTypeName() string {
	return "e2e link type " + randomSuffix()
}

// linkType returns the JSON body of a link type named name, with inward and outward descriptions derived from it,
// because the server wants each of the three to be unique.
func linkType(name string) string {
	return `{"name":"` + name + `","inward":"` + name + ` inward","outward":"` + name + ` outward"}`
}

// storeLinkType creates a link type with a unique name on f through the API, not the CLI, and returns its id.
func (s *groupSuite) storeLinkType(f *firefly) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/link-types", linkType(newLinkTypeName())), "id")
}

// transactionPair stores two withdrawals on date (YYYY-MM-DD) from a new own asset account on f through the API, not
// the CLI, and returns their transaction group ids and the journal ids of their first splits, which a transaction link
// connects.
func (s *groupSuite) transactionPair(f *firefly, date string) ([]string, []string) {
	s.T().Helper()

	account := s.storeAccount(f)
	groups, journals := make([]string, 2), make([]string, 2)
	for i := range groups {
		groups[i], journals[i] = s.storeTransaction(f, withdrawal(account, "e2e linked "+randomSuffix(), date, "1"))
	}

	return groups, journals
}

// linkAttributes returns the attributes of the transaction link id on f, read through the API, or nil if it does not
// exist.
func (s *groupSuite) linkAttributes(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/transaction-links/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// journalLinks returns the ids of the links of the journal id on f, read through the API.
func (s *groupSuite) journalLinks(f *firefly, id string) []string {
	s.T().Helper()

	return s.ids(s.apiAll(f, "/v1/transaction-journals/"+id+"/links", nil))
}

// shownLink matches one link on the page of a transaction: the text of the link type, then the other transaction in
// quotation marks, whose address ends with the id of its transaction group.
var shownLink = regexp.MustCompile(`<td>\s*([^<>"]+?)\s*"<a href="[^"]*/transactions/show/(\d+)"`)

// shownLinks returns the links that the web interface of f shows on the page of the transaction group id, each as the
// text of the link type and the id of the other transaction group, for example `(partially) refunds 7`. The
// transaction must have one split.
func (s *groupSuite) shownLinks(f *firefly, id string) []string {
	s.T().Helper()

	matches := shownLink.FindAllStringSubmatch(f.page(s.T(), "/transactions/show/"+id), -1)
	links := make([]string, 0, len(matches))
	for _, match := range matches {
		links = append(links, html.UnescapeString(match[1])+" "+match[2])
	}

	return links
}

// ownCurrency is a currency that one test created. The sums of insight, chart and summary are kept per currency, so
// the rows of an own currency hold only the test's own transactions.
type ownCurrency struct {
	id   string
	code string
}

// storeOwnCurrency creates a currency with a unique code on f through the API, not the CLI.
func (s *groupSuite) storeOwnCurrency(f *firefly) ownCurrency {
	s.T().Helper()

	body, code := newCurrency()

	return ownCurrency{id: s.str(s.apiStore(f, "/v1/currencies", body), "id"), code: code}
}

// storeCurrencyAccount creates an asset account with a unique name in the currency on f through the API, not the CLI,
// and returns its id and name. It names the currency by id: 6.7.23 limits currency_code of an account to 3 characters.
func (s *groupSuite) storeCurrencyAccount(f *firefly, currency ownCurrency) (string, string) {
	s.T().Helper()

	name := newAccountName()
	body := s.jsonBody(map[string]string{
		"name": name, "type": "asset", "account_role": "defaultAsset", "currency_id": currency.id,
	})

	return s.str(s.apiStore(f, "/v1/accounts", body), "id"), name
}

// storeRevenueAccount creates a revenue account with a unique name on f through the API, not the CLI, and returns its
// id.
func (s *groupSuite) storeRevenueAccount(f *firefly) string {
	s.T().Helper()

	body := `{"name":"e2e revenue account ` + randomSuffix() + `","type":"revenue"}`

	return s.str(s.apiStore(f, "/v1/accounts", body), "id")
}

// booking is a transaction of one split between two existing accounts.
type booking struct {
	// kind is the transaction type: withdrawal, deposit or transfer.
	kind string
	// from and to are the ids of the source and the destination account.
	from, to string
	// date is the booking date (YYYY-MM-DD).
	date   string
	amount string
	// fields are further fields of the split, such as category_id.
	fields map[string]any
}

// book creates the transactions bookings on f through the API, not the CLI.
func (s *groupSuite) book(f *firefly, bookings ...booking) {
	s.T().Helper()

	for _, b := range bookings {
		split := map[string]any{
			"type":           b.kind,
			"description":    "e2e booking " + randomSuffix(),
			"date":           b.date,
			"amount":         b.amount,
			"source_id":      b.from,
			"destination_id": b.to,
		}
		maps.Copy(split, b.fields)
		s.storeTransaction(f, map[string]any{"transactions": []any{split}})
	}
}

// storeCurrencyLimit creates a limit of amount from start to end (YYYY-MM-DD) in the currency on the budget budgetID
// on f through the API, not the CLI. It names the currency by code: 6.7.23 fails on a currency_id sent as a string.
func (s *groupSuite) storeCurrencyLimit(f *firefly, budgetID, start, end, amount string, currency ownCurrency) {
	s.T().Helper()

	s.apiStore(f, "/v1/budgets/"+budgetID+"/limits", s.jsonBody(map[string]string{
		"start": start, "end": end, "amount": amount, "currency_code": currency.code,
	}))
}

// inCurrency returns the objects of items whose currency_code is that of the currency.
func (s *groupSuite) inCurrency(items []any, currency ownCurrency) []any {
	s.T().Helper()

	var own []any
	for _, item := range items {
		if s.str(item, "currency_code") == currency.code {
			own = append(own, item)
		}
	}

	return own
}

// decimal returns the decimal string value without trailing zeros of its fraction, so that "-13.000000000000" and
// "-13" compare equal in whole maps of amounts.
func (s *groupSuite) decimal(value string) string {
	s.T().Helper()

	rat, ok := new(big.Rat).SetString(value)
	s.Require().True(ok, "value %q is not a decimal", value)

	return rat.RatString()
}

// decimals returns the object at path in v, whose values are decimal strings, with every value passed through
// [groupSuite.decimal].
func (s *groupSuite) decimals(v any, path ...string) map[string]string {
	s.T().Helper()

	obj, ok := s.field(v, path...).(map[string]any)
	s.Require().True(ok, "%s is not an object in %v", strings.Join(path, "."), v)
	out := make(map[string]string, len(obj))
	for key := range obj {
		out[key] = s.decimal(s.str(obj, key))
	}

	return out
}

// missingFlagsLine returns the usage error line of the command `group verb` for the missing required flags, such as
// `flags --start, --end`.
func missingFlagsLine(command, missing string) string {
	return "error: usage error: " + command + ": missing " + missing + ", see 'ff3 help " + command + "'"
}
