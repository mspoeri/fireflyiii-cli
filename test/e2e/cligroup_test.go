//go:build e2e

package e2e_test

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"strconv"
	"strings"

	"github.com/stretchr/testify/suite"
)

// pageLimit is the page size of [groupSuite.allPages].
const pageLimit = "100"

// cliInput is what one CLI run gets besides its arguments.
type cliInput struct {
	// stdin is piped into the standard input of the CLI.
	stdin string
	// env overrides or adds variables of the CLI environment of the instance, for example a wrong FIREFLY_TOKEN.
	env map[string]string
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

	return runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{
		network: s.env.network,
		env:     env,
		stdin:   in.stdin,
	}, args...)
}

// requireJSON requires exit code 0 and exactly one JSON value on stdout, and returns it decoded.
func (s *groupSuite) requireJSON(res dockerResult) any {
	s.T().Helper()

	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)

	return s.decodeJSON([]byte(res.stdout))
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
