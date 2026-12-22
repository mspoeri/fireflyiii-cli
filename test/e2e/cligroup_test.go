//go:build e2e

package e2e_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/stretchr/testify/suite"
)

const (
	// pageLimit is the page size of [groupSuite.allPages].
	pageLimit = "100"
	// inputDir is the directory in the CLI container where the files of [cliInput] are mounted, read-only.
	inputDir = "/in"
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

// batchLine is one line of the output of a `--batch` run (section 7 of docs/architecture.md). Unknown keys fail the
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

// run runs `firefly args...` against f with empty standard input and returns the output and exit code.
func (s *groupSuite) run(f *firefly, args ...string) dockerResult {
	s.T().Helper()

	return s.runWith(f, cliInput{}, args...)
}

// runWith runs `firefly args...` in the CLI image on the test network against f, with the input in.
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

// Section headers of an operation help (section 7 of docs/architecture.md, "Operation Help").
const (
	helpArguments  = "Arguments:"
	helpFlags      = "Flags:"
	helpBodyFields = "Body fields (JSON from stdin or files):"
	helpRawBody    = "Body: raw bytes from stdin or one file"
	// helpIndent is the indent of an entry line; descriptions and value lists are indented by two of them and more.
	helpIndent = "  "
	// helpDetail is the indent of the description line and of the value list of an entry.
	helpDetail = "        "
	// helpOneOf starts the value list of an enum flag, after helpDetail.
	helpOneOf = "one of: "
)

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
}

// batchFlag returns the entry of `--batch`, the last flag of every operation that supports batch mode.
func batchFlag() helpFlag {
	return helpFlag{entry: "--batch"}
}

// operationHelp is the layout of `firefly help <group> <verb>` apart from the summary and the description texts.
type operationHelp struct {
	// usage is the whole usage line.
	usage string
	// args are the path arguments as `<name>`, in path order.
	args []string
	// flags are the entries of the Flags section in order.
	flags []helpFlag
	// body are the top-level body fields of a JSON body in spec order; nil for an operation without a JSON body.
	body []string
	// rawBody tells whether the operation takes a binary body.
	rawBody bool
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
// line and, for an enum flag, by its `one of:` line.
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
// stderr. Patterns match the stderr lines of section 8 of docs/architecture.md, for example
// `(?m)^error: firefly api: not found: `.
func (s *groupSuite) requireFailure(res dockerResult, exitCode int, pattern string) {
	s.T().Helper()

	s.Require().Equal(exitCode, res.exitCode, "exit code; stderr:\n%s", res.stderr)
	s.Require().Empty(res.stdout, "stdout of a failed run")
	s.Require().Regexp(pattern, res.stderr)
}

// requireUsage requires exit code 2, nothing on stdout and line as one whole line on stderr. line is one of the exact
// usage-class wordings of section 7 of docs/architecture.md, such as
// `error: usage error: no command given, see 'firefly help about'`.
func (s *groupSuite) requireUsage(res dockerResult, line string) {
	s.T().Helper()

	s.Require().Equal(2, res.exitCode, "exit code; stderr:\n%s", res.stderr)
	s.Require().Empty(res.stdout, "stdout of a failed run")
	s.Require().Contains(strings.Split(strings.TrimSuffix(res.stderr, "\n"), "\n"), line, "stderr:\n%s", res.stderr)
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

// allPages runs the list command `firefly group verb --page N --limit pageLimit positional...` for every page and
// returns the items of data of all pages, so that a test finds its own object wherever the server sorts it.
func (s *groupSuite) allPages(f *firefly, group, verb string, positional ...string) []any {
	s.T().Helper()

	var all []any
	for page := 1; ; page++ {
		args := append([]string{group, verb, "--page", strconv.Itoa(page), "--limit", pageLimit}, positional...)
		doc := s.requireJSON(s.run(f, args...))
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
