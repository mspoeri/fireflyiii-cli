//go:build integration

package compose_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
)

// request is what the server got.
type request struct {
	method, path string // the path as sent, with its escapes
	query        url.Values
	header       http.Header
	body         string
	err          error // of reading the body
}

// WireSuite runs the real composition in this process against a local server and checks the requests that arrive. How
// the program behaves over time, with a server that fails, and at its end is covered by ProcessSuite in cmd/ff3.
type WireSuite struct {
	suite.Suite

	server  *httptest.Server
	started chan struct{} // gets a value when a request has reached the handler, unless one is waiting
	got     []request     // since the start of the test
	// answer returns the answer to the request number n since the start of the test, "{}" if it is nil.
	answer func(n int) string
}

// SetupTest starts a server of its own for every test, which TearDownTest closes.
func (s *WireSuite) SetupTest() {
	// The handler runs beside the test and must not use the suite but for the list.
	t, started := s.T(), make(chan struct{}, 1)
	s.got, s.started, s.answer = nil, started, nil
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		body, err := io.ReadAll(r.Body)
		query, queryErr := url.ParseQuery(r.URL.RawQuery)
		if queryErr != nil {
			t.Errorf("query: %v", queryErr)
		}
		// The program waits for the answer, so nothing else touches the list now.
		s.got = append(s.got, request{
			method: r.Method, path: r.URL.EscapedPath(), query: query, header: r.Header, body: string(body), err: err,
		})
		w.Header().Set("Content-Type", "application/json")
		if s.answer == nil {
			fmt.Fprint(w, "{}")
		} else {
			fmt.Fprint(w, s.answer(len(s.got)))
		}
	}))
}

func (s *WireSuite) TearDownTest() { s.server.Close() }

// run runs the CLI with the given standard input against the server and returns the output.
func (s *WireSuite) run(ctx context.Context, stdin io.Reader, args ...string) (string, error) {
	s.T().Helper()
	stdout, _, err := s.runRaw(ctx, stdin, append([]string{"--url", s.server.URL, "--token", "t0k3n"}, args...)...)

	return stdout, err
}

// runRaw runs the CLI without settings of its own and returns standard output and standard error.
func (*WireSuite) runRaw(ctx context.Context, stdin io.Reader, args ...string) (string, string, error) {
	var stdout, stderr bytes.Buffer
	err := compose.RunCLI(ctx, &compose.CLIProcess{
		Args:      args,
		LookupEnv: func(string) (string, bool) { return "", false },
		ReadFile:  os.ReadFile,
		OpenFile:  func(name string) (io.ReadCloser, error) { return os.Open(filepath.Clean(name)) },
		StatFile:  func(name string) (fs.FileInfo, error) { return os.Stat(filepath.Clean(name)) },
		Stdin:     stdin,
		Stdout:    &stdout,
		Stderr:    &stderr,
	})

	return stdout.String(), stderr.String(), err
}

// only returns the one request since the last call.
func (s *WireSuite) only(command string) request {
	s.T().Helper()
	s.Require().Len(s.got, 1, command)
	got := s.got[0]
	s.got = nil

	return got
}

// uselessOperations returns the operations that ff3 refuses in any case, see TestUselessOperations.
func uselessOperations() []string {
	return []string{"validateActionExpression", "listExchangeRatesByCurrency"}
}

// operations returns the commands with their operations of the spec, except for [uselessOperations], and requires that
// each side has all of the other.
func (s *WireSuite) operations(d *spec) iter.Seq2[*cli.OperationSpec, *route] {
	s.T().Helper()
	routes := d.routes()
	specs := handler.FireflySpecs(
		compose.FireflyAdapter(slog.New(slog.DiscardHandler), config.Firefly{}).Operations())
	s.Len(specs, len(routes), "every operation of the spec has a command")

	return func(yield func(*cli.OperationSpec, *route) bool) {
		for i := range specs {
			r, ok := routes[specs[i].OperationID]
			s.Require().True(ok, "%s is not in the spec", specs[i].OperationID)
			if slices.Contains(uselessOperations(), specs[i].OperationID) {
				continue
			}
			if !yield(&specs[i], &r) {
				return
			}
		}
	}
}

// afterLookups returns the last request since the last call. The ones before it must be lookups;
// ReportIDSuite and the tests in lookup_integration_test.go cover which ones.
func (s *WireSuite) afterLookups(command string) request {
	s.T().Helper()
	s.Require().NotEmpty(s.got, command)
	last := len(s.got) - 1
	for _, lookup := range s.got[:last] {
		s.Equal(http.MethodGet, lookup.method, command)
		s.Regexp(`^/api/v1/[a-z-]+(/[^/]+)?$`, lookup.path, command)
	}
	s.got = s.got[last:]

	return s.only(command)
}

// answerLookups returns an answer function for the call c, whose own requests get what answer returns. Every lookup
// gets an asset account, which every report accepts, and as any other entry it has nothing that a request could
// delete. A list that is looked up is not empty.
func (s *WireSuite) answerLookups(c *call, r *route, answer func(got *request) string) func(n int) string {
	return func(n int) string {
		got := &s.got[n-1]
		if got.method == r.method && s.decodePath(got.path) == c.path {
			return answer(got)
		}
		if got.path == "/api/v1/transaction-links" || got.path == "/api/v1/search/transactions" {
			return `{"data":[{"id":"1","attributes":{"link_type_id":"7"}}],"meta":{"pagination":` +
				`{"total":1,"count":1,"per_page":50,"current_page":1,"total_pages":1}}}`
		}
		id := strings.TrimLeft(got.path[strings.LastIndex(got.path, "/")+1:], "0") // some have zeros in front

		return `{"data":{"type":"accounts","id":"` + id + `","attributes":{"type":"asset"}}}`
	}
}

// call is one call of an operation, for the command line and for a batch.
type call struct {
	args     []string // without --yes, see confirmed
	envelope struct {
		Path  object          `json:"path,omitempty"`
		Query object          `json:"query,omitempty"`
		Body  json.RawMessage `json:"body,omitempty"`
	}
	path  string // expected, not escaped
	query url.Values
	body  string
}

// values returns two valid values for a parameter. Text without a format has every character that means something in a
// URL.
func (d *spec) values(schema object) []string {
	if enum := listOf(schema["enum"]); len(enum) > 0 {
		return []string{text(enum[len(enum)-1]), text(enum[0])}
	}
	switch schema["type"] {
	case "integer":
		return []string{"7", "8"}
	case "number":
		return []string{"7.5", "8.25"}
	case "boolean":
		return []string{"true", "false"}
	default:
		if schema["format"] != nil {
			return []string{"2026-01-31", "2026-02-28"}
		}

		return []string{"a/b c?d=e&f#g%2Fh+ü", "é;:@$"}
	}
}

// call returns a call of the operation with every parameter that the spec knows.
func (s *WireSuite) call(d *spec, operation *cli.OperationSpec, r *route) call {
	s.T().Helper()
	c := call{path: "/api" + r.path, query: url.Values{}, args: []string{operation.Group, operation.Verb}}
	c.envelope.Path, c.envelope.Query = object{}, object{}
	path := map[string]string{}
	for _, parameter := range r.parameters {
		name, schema := text(parameter["name"]), d.resolve(mapping(parameter["schema"]))
		items := mapping(schema["items"])
		isList := items != nil
		if isList {
			schema = d.resolve(items)
		}
		values := d.values(schema)
		if !isList {
			values = values[:1]
		}
		if name == "accounts" { // several IDs in one text
			values = []string{"4, 2"}
		}
		if parameter["in"] == "path" {
			switch {
			case strings.HasSuffix(strings.ToLower(name), "id"):
				values = []string{"7"}
			case name == "name", name == "tag": // no date, as the spec says; one that starts with a number is looked up
				values = d.values(object{})
			default: // the value fits the schema
			}
			path[name], c.envelope.Path[name] = values[0], values[0]

			continue
		}
		i := slices.IndexFunc(operation.Params, func(p cli.ParamSpec) bool { return p.Name == name })
		s.Require().GreaterOrEqual(i, 0, "%v has no flag for %s", c.args, name)
		for _, value := range values {
			c.args = append(c.args, "--"+operation.Params[i].Flag+"="+value)
		}
		c.envelope.Query[name] = values
		if explode, given := parameter["explode"].(bool); isList && given && !explode {
			values = []string{strings.Join(values, ",")}
		}
		c.query[name] = values
	}
	s.Require().Len(operation.Params, len(c.query), "%v has flags that the spec does not know", c.args)
	for _, arg := range operation.Args {
		c.args = append(c.args, path[arg.Name])
	}
	c.path = replaceAll(c.path, path)
	if len(r.body) > 0 {
		fields := make([]string, 0, len(r.required))
		for _, name := range r.required {
			value := "null"
			if name == "data" { // Without a value, Firefly III deletes the preference.
				value = "false"
			}
			fields = append(fields, fmt.Sprintf("%q:%s", name, value))
		}
		c.body = "{ " + strings.Join(fields, ",") + "}" // the space would be lost if the CLI wrote the body anew
		c.envelope.Body = json.RawMessage(c.body)
	}

	return c
}

// replaceAll puts the values into the {names} of a path, and marks slashes in them, which are no separators.
func replaceAll(path string, values map[string]string) string {
	for name, value := range values {
		path = strings.ReplaceAll(path, "{"+name+"}", strings.ReplaceAll(value, "/", "<slash>"))
	}

	return path
}

// decodePath undoes the escapes of a path, segment by segment, and marks slashes as replaceAll does.
func (s *WireSuite) decodePath(path string) string {
	s.T().Helper()
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		decoded, err := url.PathUnescape(segment)
		s.Require().NoError(err)
		segments[i] = strings.ReplaceAll(decoded, "/", "<slash>")
	}

	return strings.Join(segments, "/")
}

// TestEveryOperation calls every operation with every parameter, on the command line and as a line of a batch, and
// compares the request with the spec and the overlay. It is one test: an operation is a row of its table.
func (s *WireSuite) TestEveryOperation() {
	d := s.readSpec()
	for operation, r := range s.operations(d) {
		c := s.call(d, operation, r)
		command := strings.Join(c.args, " ")
		s.answer = s.answerLookups(&c, r, func(*request) string { return "{}" })

		stdout, err := s.run(s.T().Context(), strings.NewReader(c.body), confirmed(operation, c.args)...)

		s.Require().NoError(err, command)
		s.Equal("{}\n", stdout, command)
		single := s.afterLookups(command)
		s.compare(&c, r, &single, command)

		if !operation.Batch() {
			continue
		}
		line, err := json.Marshal(c.envelope)
		s.Require().NoError(err)
		// Marshal writes the body anew, but the batch must not.
		if c.body != "" {
			var compact bytes.Buffer
			s.Require().NoError(json.Compact(&compact, []byte(c.body)))
			line = bytes.Replace(line, []byte(`"body":`+compact.String()), []byte(`"body":`+c.body), 1)
		}
		stdout, err = s.run(s.T().Context(), bytes.NewReader(line),
			confirmed(operation, []string{operation.Group, operation.Verb, "--batch"})...)
		s.Require().NoError(err, "%s", line)
		s.JSONEq(`{"input":"-","line":1,"result":"ok","kind":"json","body":{}}`, stdout, "%s", line)
		s.Equal(single, s.afterLookups(command), "the batch line %s must give the same request", line)
	}
}

func (s *WireSuite) TestUselessOperations() {
	for _, args := range [][]string{
		{"rules", "validate-action-expression", "--expression", "=x"}, {"currencies", "list-exchange-rates", "EUR"},
	} {
		s.refused(input{command: args[:2], args: args[2:]}, args[1]+": invalid request: Firefly III ")
	}
}

// confirmed adds the --yes that some operations need to the arguments, which begin with the group and the verb.
func confirmed(operation *cli.OperationSpec, args []string) []string {
	if !operation.Confirm {
		return args
	}

	return slices.Insert(slices.Clone(args), 2, "--yes")
}

// compare compares the request with what the spec says.
func (s *WireSuite) compare(c *call, r *route, got *request, command string) {
	s.T().Helper()
	s.Require().NoError(got.err, command)
	s.Equal(r.method, got.method, command)
	s.Equal(c.path, s.decodePath(got.path), command)
	s.Equal(c.query, got.query, command)
	s.Equal(c.body, got.body, command)
	s.Equal("Bearer t0k3n", got.header.Get("Authorization"), command)

	accepted := strings.Split(got.header.Get("Accept"), ", ")
	s.Subset(accepted, r.answers, command)
	s.Contains(accepted, "application/json", "%s: errors are JSON", command)
	s.Contains(accepted[0], "json", "%s: only then errors are no redirects to a page", command)
	if r.method != http.MethodPost && r.method != http.MethodPut {
		return
	}
	// Without a type, the server refuses even a request without a body.
	want := "application/json"
	if len(r.body) > 0 && !slices.ContainsFunc(r.body, func(t string) bool { return strings.HasSuffix(t, "json") }) {
		want = r.body[0]
	}
	s.Equal(want, got.header.Get("Content-Type"), command)
}

// TestNothingIsSent calls every operation that changes something in the ways that must not reach the server.
// TestEveryOperation proves that the same calls send a request otherwise.
func (s *WireSuite) TestNothingIsSent() {
	d := s.readSpec()
	tested := 0
	for operation, r := range s.operations(d) {
		if !operation.Changes {
			continue
		}
		tested++
		c := s.call(d, operation, r)
		for _, in := range c.inputs(s.T(), operation) {
			s.dryRun(in)
			for _, misplaced := range in.with("--read-only") {
				s.refused(misplaced, "global flags go before the command")
			}
			confirmed := []input{in}
			if operation.Confirm {
				s.refused(in, "needs --yes")
				confirmed = in.with("--yes")
			}
			for _, in := range confirmed {
				s.refused(in, "not allowed with --read-only", "--read-only")
			}
			in.args = append([]string{"--dry-run"}, confirmed[0].args...)
			for _, repeated := range in.with("--dry-run=false") {
				s.refused(repeated, "--dry-run given more than once")
			}
		}
		s.quotedSwitch(operation, &c)
		s.forgottenArguments(&c, operation)
		for _, param := range operation.Params {
			if param.Kind == cli.ParamBool {
				continue
			}
			for _, next := range noValues() {
				flags := []string{"--" + param.Flag, next}
				in := input{command: c.args[:2], args: c.args[2:], stdin: c.body}
				for _, in := range in.with(flags...) {
					s.refused(in, "flag needs an argument: -"+param.Flag)
				}
			}
		}
	}
	s.Positive(tested)
}

// quotedSwitch puts --dry-run into the arguments of a call, one after the other, as quotes and a variable in zsh do.
func (s *WireSuite) quotedSwitch(operation *cli.OperationSpec, c *call) {
	s.T().Helper()
	first := len(c.args) - len(operation.Args)
	for i, arg := range operation.Args {
		quoted := slices.Clone(c.args)
		quoted[first+i] += " --dry-run"
		in := input{command: quoted[:2], args: quoted[2:], stdin: c.body}
		s.refused(in, "the flag --dry-run is part of another argument")
		for _, in := range in.with("--dry-run") {
			s.refused(in, "the flag --dry-run is part of another argument")
		}
		if !strings.HasSuffix(strings.ToLower(arg.Name), "id") {
			continue
		}
		quoted[first+i] = c.args[first+i] + "--dry-run"
		quoted = confirmed(operation, quoted) // the last check of the command line comes before those of the values
		s.refused(input{command: quoted[:2], args: quoted[2:], stdin: c.body}, "<"+arg.Name+">: an ID is a number")
	}
}

// TestQuotedValue has a switch inside the value of a flag. Only a changing command refuses it.
func (s *WireSuite) TestQuotedValue() {
	for _, args := range [][]string{
		{"rules", "fire", "--start", "2026-01-01 --dry-run", "5"},
		{"rule-groups", "fire", "--end", "2026-01-01 --dry-run", "5"},
		{"recurrences", "trigger", "--date", "2026-01-01 --dry-run", "1"},
		{"cron", "get", "--date", "2026-01-01 --dry-run", "abc"},
		{"data", "bulk-update-transactions", "--query", "{} --dry-run"},
		{"data", "bulk-update-transactions", "--query", "--dry-run {}"},
		{"data", "bulk-update-transactions", "--query", "--dry-run\n"},
		{"tools", "edit-transactions", "--query", "--dry-run x"},
		{"tools", "edit-transactions", "--query", "x --dry-run"},
		{"tools", "edit-transactions", "--add-tag", "--dry-run x"},
		{"tools", "edit-transactions", "--remove-tag", "x --dry-run"},
		{"tools", "edit-transactions", "--category", "--dry-run x"},
		{"tools", "edit-transactions", "--append-note", "x --dry-run"},
		{"tools", "link-transactions", "--type", "--dry-run refund", "12", "7"},
		{"tools", "link-transactions", "--type", "refund --dry-run", "12", "7"},
	} {
		for _, in := range (&input{command: args[:2], args: args[4:]}).with(args[2:4]...) {
			s.refused(in, "the flag --dry-run is part of the value of "+args[2]+"; ")
			for _, in := range in.with("--dry-run=true") {
				s.refused(in, "") // between the flag and its value, the value is missing
			}
		}
	}

	for _, query := range []string{`{"where":{"description":"pay --yes now"}}`, "--dry-run {}"} {
		_, err := s.run(s.T().Context(), nil, "data", "bulk-update-transactions", "--query="+query)
		s.Require().NoError(err)
		s.Equal([]string{query}, s.only("the literal form").query["query"])
	}
	for _, text := range []string{"pay --yes now", "--dry-run cost", "-tag:x foo"} {
		_, err := s.run(s.T().Context(), nil, "search", "transactions", "--query", text)
		s.Require().NoError(err)
		s.Equal([]string{text}, s.only("a reading command").query["query"])
	}

	list := []string{"accounts", "list"}
	for _, value := range []string{"--token SECRET", "--tokn=SECRET"} {
		s.refused(input{command: list, args: []string{"--limit", value}}, `--limit: invalid value "--tok`)
		s.refused(input{command: list, args: []string{"--type", value}}, `--type: invalid value "--tok`)
	}
	_, err := s.run(s.T().Context(), nil, "--timeout", "--token SECRET", "accounts", "list")
	s.Require().EqualError(err, `load configuration: invalid flag: invalid value "--token" for flag -timeout: parse error`)
}

// TestQuotedArgument has a switch inside an argument, next to a flag at every place, for a command that only reads.
// Behind "--", the text is the argument.
func (s *WireSuite) TestQuotedArgument() {
	for _, quoted := range []string{"a --help", "a --batch", "a --token=SECRET"} {
		in := input{command: []string{"tags", "list-transaction"}, args: []string{quoted}}
		for _, in := range in.with("--limit", "5") {
			s.refused(in, " is part of another argument")
		}
	}
	for _, args := range [][]string{
		{"--limit", "5", "--", "a --batch"},
		{"--limit=5", "--", "a --batch"},
	} {
		_, err := s.run(s.T().Context(), nil, append([]string{"tags", "list-transaction"}, args...)...)
		s.Require().NoError(err)
		got := s.only("behind --")
		s.Equal("/api/v1/tags/a --batch/transactions", s.decodePath(got.path))
		s.Equal([]string{"5"}, got.query["limit"])
	}
	before := input{command: []string{"tags", "delete"}, args: []string{"a --dry-run", "--"}}
	s.refused(before, " is part of another argument")
}

// TestBatchFiles has --batch before, between and after two files, for a changing and a reading command.
func (s *WireSuite) TestBatchFiles() {
	dir := s.T().TempDir()
	files := []string{filepath.Join(dir, "a.ndjson"), filepath.Join(dir, "b.ndjson")}
	for i, name := range files {
		s.Require().NoError(os.WriteFile(name, fmt.Appendf(nil, `{"path":{"id":"%d"}}`, i+1), 0o600))
	}
	for _, verb := range []string{"delete", "get"} {
		command := []string{"accounts", verb}
		for _, in := range (&input{command: command, args: files}).with("--batch") {
			_, err := s.run(s.T().Context(), nil, slices.Concat(in.command, in.args)...)
			s.Require().NoError(err, in.args)
			s.Require().Len(s.got, 2, in.args)
			s.Equal("/api/v1/accounts/1", s.got[0].path)
			s.Equal("/api/v1/accounts/2", s.got[1].path)
			s.got = nil
			if verb == "delete" {
				s.dryRun(in)
			}
		}
		for i, quoted := range []string{files[0] + " --dry-run", files[1] + " --batch"} {
			args := slices.Clone(files)
			args[i] = quoted
			for _, in := range (&input{command: command, args: args}).with("--batch") {
				s.refused(in, " is part of another argument")
			}
		}
	}
}

// TestDryRunAfterValue has a value that is not forgotten.
func (s *WireSuite) TestDryRunAfterValue() {
	stdout, err := s.run(s.T().Context(), nil, "rules", "fire", "--start=2026-01-01", "--dry-run", "5")

	s.Require().NoError(err)
	s.Contains(stdout, `"query":{"start":"2026-01-01"}`)
	s.Empty(s.got)
}

// forgottenArguments requires that a switch does not count as the argument whose place it takes.
func (s *WireSuite) forgottenArguments(c *call, operation *cli.OperationSpec) {
	s.T().Helper()
	switches := map[string]string{"--dry-run": "missing argument <", "--read-only": "global flags go before the command"}
	if operation.Confirm {
		switches["--yes"] = "missing argument <"
	}
	for i := range operation.Args {
		for name, text := range switches {
			args := slices.Clone(c.args[2:])
			args[len(args)-1-i] = name // the arguments are the last ones
			s.refused(input{command: c.args[:2], args: args, stdin: c.body}, text)
		}
	}
}

// noValues returns flags that no flag in front of them takes for its value.
func noValues() []string {
	return []string{"--dry-run", "--dry-run=true", "--read-only", "--yes", "--help"}
}

// TestForgottenValue covers calls that are right but for a forgotten value, so nothing else would stop the request.
func (s *WireSuite) TestForgottenValue() {
	for _, next := range noValues() {
		for _, args := range [][]string{
			{"rules", "fire", "--start", next, "5"},
			{"rule-groups", "fire", "--end", next, "5"},
			{"recurrences", "trigger", "--date", next, "1"},
			{"cron", "get", "--date", next, "abc"},
			{"data", "bulk-update-transactions", "--query", next},
		} {
			for _, in := range (&input{command: args[:2], args: args[4:]}).with(args[2:4]...) {
				s.refused(in, "flag needs an argument: -"+args[2][2:]+", or write ")
			}
		}
		for _, name := range config.GlobalFlags() {
			if name == "read-only" { // needs no value
				continue
			}
			s.refused(input{command: []string{"rules", "fire"}, args: []string{"5"}},
				"flag needs an argument: -"+name+", or write ", "--"+name, next)
		}
	}
	for _, next := range []string{"--all", "--all=true"} {
		s.refused(input{command: []string{"accounts", "list"}, args: []string{"--date", next}},
			"flag needs an argument: -date")
	}
}

// TestAllPages calls every operation that answers with a page of a list with --all and counts the requests.
func (s *WireSuite) TestAllPages() {
	const pages = 3
	d := s.readSpec()
	answer := func(got *request) string {
		page := got.query.Get("page")

		return fmt.Sprintf(`{"data":[{"type":"x","id":"%s"}],"meta":{"pagination":{"total":%d,"count":1,"per_page":1,`+
			`"current_page":%s,"total_pages":%d}}}`, page, pages, page, pages)
	}
	tested := 0
	for operation, r := range s.operations(d) {
		if !operation.Paged {
			continue
		}
		tested++
		c := s.call(d, operation, r)
		args := slices.DeleteFunc(slices.Clone(c.args), func(arg string) bool { return strings.HasPrefix(arg, "--page=") })
		s.answer = s.answerLookups(&c, r, answer)

		stdout, err := s.run(s.T().Context(), strings.NewReader(""), append(args, "--all")...)

		s.Require().NoError(err, args)
		s.JSONEq(`{"data":[{"type":"x","id":"1"},{"type":"x","id":"2"},{"type":"x","id":"3"}],"meta":{"pagination":`+
			`{"total":3,"count":3,"per_page":3,"current_page":1,"total_pages":1}}}`, stdout, args)
		s.got = slices.DeleteFunc(s.got, func(got request) bool { return s.decodePath(got.path) != c.path })
		s.Require().Len(s.got, pages, args)
		for n := range pages {
			c.query["page"] = []string{strconv.Itoa(n + 1)}
			s.compare(&c, r, &s.got[n], fmt.Sprint(args, " page ", n+1))
		}
		s.got = nil

		for _, param := range operation.Params {
			if param.Kind != cli.ParamBool {
				for _, next := range []string{"--all", "--all=true"} {
					s.refused(input{command: args[:2], args: append(slices.Clone(args[2:]), "--"+param.Flag, next)},
						"flag needs an argument: -"+param.Flag)
				}
			}
		}
	}
	s.Positive(tested)
}

// TestDefaultType checks that every request for the list of transactions has a type, because Firefly III 6.7.25 answers
// with an empty list otherwise.
func (s *WireSuite) TestDefaultType() {
	s.answer = func(n int) string {
		current := (n-1)%2 + 1

		return fmt.Sprintf(`{"data":[{"type":"transactions","id":"%d","attributes":{"transactions":[`+
			`{"transaction_journal_id":"%d"}]}}],"meta":{"pagination":{"total":2,"count":1,"per_page":1,`+
			`"current_page":%d,"total_pages":2}}}`, current, current, current)
	}
	for name, tc := range map[string]struct {
		flags []string
		stdin string
		want  []string // the query of each request
	}{
		"without a flag": {nil, "", []string{"type=default"}},
		"an explicit type": {
			[]string{"--type", "all"}, "", []string{"type=all"},
		},
		"every page": {
			[]string{"--all"}, "", []string{"page=1&type=default", "page=2&type=default"},
		},
		"every page of an explicit type": {
			[]string{"--all", "--type", "deposit"}, "", []string{"page=1&type=deposit", "page=2&type=deposit"},
		},
		"a batch": {
			[]string{"--batch"},
			"{}\n" + `{"query":{"limit":10}}` + "\n" + `{"query":{"type":"all"}}` + "\n",
			[]string{"type=default", "limit=10&type=default", "type=all"},
		},
	} {
		s.Run(name, func() {
			s.got = nil

			_, err := s.run(s.T().Context(), strings.NewReader(tc.stdin),
				append([]string{"transactions", "list"}, tc.flags...)...)

			s.Require().NoError(err)
			sent := make([]string, 0, len(s.got))
			for _, got := range s.got {
				s.Equal("/api/v1/transactions", got.path)
				sent = append(sent, got.query.Encode())
			}
			s.Equal(tc.want, sent)
		})
	}
}

// input is one call of an operation, as the arguments behind the verb and the standard input.
type input struct {
	command []string // group and verb
	args    []string
	stdin   string
}

// with returns the call with the flags at every place behind the verb: before, between and after the arguments.
func (in *input) with(flags ...string) []input {
	inputs := make([]input, 0, len(in.args)+1)
	for i := range len(in.args) + 1 {
		args := slices.Insert(slices.Clone(in.args), i, flags...)
		inputs = append(inputs, input{command: in.command, args: args, stdin: in.stdin})
	}

	return inputs
}

// inputs returns the call for the command line and, if the operation has a batch mode, as a batch.
func (c *call) inputs(t *testing.T, operation *cli.OperationSpec) []input {
	t.Helper()
	inputs := []input{{command: c.args[:2], args: c.args[2:], stdin: c.body}}
	if operation.Batch() {
		line, err := json.Marshal(c.envelope)
		if err != nil {
			t.Fatalf("envelope: %v", err)
		}
		inputs = append(inputs, input{command: c.args[:2], args: []string{"--batch"}, stdin: string(line)})
	}

	return inputs
}

// dryRun requires that a dry run of the call succeeds without a request, wherever --dry-run stands.
func (s *WireSuite) dryRun(in input) {
	s.T().Helper()
	for _, dry := range in.with("--dry-run") {
		args := slices.Concat(dry.command, dry.args)

		stdout, err := s.run(s.T().Context(), strings.NewReader(in.stdin), args...)

		s.Require().NoError(err, args)
		s.Contains(stdout, `"result":"planned"`, args)
		s.Require().Empty(s.got, args)
	}
}

// refused requires that the call fails as a usage error with the given text, without a request.
func (s *WireSuite) refused(in input, text string, globalFlags ...string) {
	s.T().Helper()
	args := slices.Concat(globalFlags, in.command, in.args)

	stdout, err := s.run(s.T().Context(), strings.NewReader(in.stdin), args...)

	s.Require().ErrorIs(err, apperror.ErrUsage, args)
	s.Require().ErrorContains(err, text, args)
	s.NotContains(err.Error(), "SECRET", args)
	s.Empty(stdout, args)
	s.Require().Empty(s.got, args)
}

// unsendable is a call that is refused because of its input, with the reasons, which are the same in most cases.
type unsendable struct {
	single, batch       input
	reason, batchReason string
}

// inBatch sets another reason for the batch line and returns the call.
func (u *unsendable) inBatch(reason string) *unsendable {
	u.batchReason = reason

	return u
}

// unsendables returns calls for every check of the input that protects data on the server: the text of the JSON,
// duplicate fields, the fields that must not be missing, the dates, and empty filters.
func unsendables() map[string]*unsendable {
	const (
		notUTF8  = "invalid JSON: not valid UTF-8; save the input as UTF-8 without a byte order mark"
		noDay    = `invalid value "2026-02-30", this day does not exist`
		noDate   = "invalid value "
		wantDate = "expected a date YYYY-MM-DD"
		lost     = "; without them Firefly III loses the current values"
	)
	call := func(group, verb, body, envelope, reason string, args ...string) *unsendable {
		command := []string{group, verb}

		return &unsendable{
			single: input{command: command, args: args, stdin: body},
			batch:  input{command: command, args: []string{"--batch"}, stdin: envelope},
			reason: reason, batchReason: reason,
		}
	}

	return map[string]*unsendable{
		"text that is not UTF-8": call("categories", "update", "{\"name\":\"K\xfcche\"}",
			"{\"path\":{\"id\":7},\"body\":{\"name\":\"K\xfcche\"}}", notUTF8, "7"),
		"an unpaired surrogate": call("categories", "update", `{"name":"K\ud800che"}`,
			`{"path":{"id":7},"body":{"name":"K\ud800che"}}`, `invalid JSON: unpaired surrogate \ud800`, "7"),
		"a duplicate field": call("categories", "store", `{"name":"a","name":"b"}`,
			`{"body":{"name":"a","name":"b"}}`, "duplicate fields: name"),
		"a user without role and blocked": call("users", "update", `{"email":"a@example.com"}`,
			`{"path":{"id":7},"body":{"email":"a@example.com"}}`, "missing fields: role, blocked"+lost, "7"),
		"a preference without data": call("preferences", "store", `{"name":"a"}`,
			`{"body":{"name":"a"}}`, "missing fields: data"+lost),
		"a preference with empty data": call("preferences", "store", `{"name":"a","data":" "}`,
			`{"body":{"name":"a","data":" "}}`, "data: empty value; send a value, because Firefly III"),
		"an ID with more than a number": call("accounts", "delete", "", `{"path":{"id":"7 --dry-run"}}`,
			"an ID is a number from 1 to 2147483646, written in digits only", "7x"),
		"a day in the body": call("bills", "store", `{"date":"2026-02-30"}`,
			`{"body":{"date":"2026-02-30"}}`, "date: "+noDay),
		"a day in a flag": call("recurrences", "trigger", "",
			`{"path":{"id":7},"query":{"date":"2026-02-30"}}`, noDay, "--date", "2026-02-30", "7"),
		"a day in an argument": call("exchange-rates", "delete-on-date", "",
			`{"path":{"from":"EUR","to":"USD","date":"2026-02-30"}}`, noDay, "EUR", "USD", "2026-02-30"),
		"no date in a flag": call("recurrences", "trigger", "",
			`{"path":{"id":7},"query":{"date":"tomorrow"}}`, noDate+`"tomorrow", `+wantDate, "--date", "tomorrow", "7"),
		"no date in an argument": call("exchange-rates", "delete-on-date", "",
			`{"path":{"from":"EUR","to":"USD","date":"2026-01-0x"}}`, noDate+`"2026-01-0x", `+wantDate,
			"EUR", "USD", "2026-01-0x"),
		"a part of a location": call("transactions", "update", `{"transactions":[{"latitude":1.5}]}`,
			`{"path":{"id":7},"body":{"transactions":[{"latitude":1.5}]}}`,
			"transactions[0]: a location needs latitude, longitude and zoom_level", "7"),
		"an action without a value": call("rules", "update", `{"actions":[{"type":"clear_category"}]}`,
			`{"path":{"id":7},"body":{"actions":[{"type":"clear_category"}]}}`,
			`actions[0]: value is missing, and Firefly III fails without it; send "value": ""`, "7"),
		"a start later than the end": call("rules", "fire", "",
			`{"path":{"id":7},"query":{"start":"2026-02-01","end":"2026-01-31"}}`,
			"--start: 2026-02-01 is later than the end 2026-01-31", "--start", "2026-02-01", "--end", "2026-01-31", "7",
		).inBatch("query start: 2026-02-01 is later than the end 2026-01-31"),
		// Without the filter, the rule would change the transactions of every account or of every day.
		"an empty filter by account": call("rules", "fire", "",
			`{"path":{"id":7},"query":{"accounts[]":[]}}`,
			"--accounts: empty value; leave it out to send no filter", "--accounts=", "7",
		).inBatch("query accounts[]: empty list; leave the key out to send no filter"),
		"an empty filter by day": call("rules", "fire", "",
			`{"path":{"id":7},"query":{"start":""}}`,
			"--start: empty value; leave it out to send no filter", "--start=", "7",
		).inBatch("query start: empty value; leave it out to send no filter"),
	}
}

// TestDryRunRefuses requires that a dry run refuses an input with the error and the output of the real run.
func (s *WireSuite) TestDryRunRefuses() {
	for name, tc := range unsendables() {
		s.Run(name, func() {
			s.refused(tc.single, tc.reason)
			for _, in := range []input{tc.single, tc.batch} {
				ctx, dryArgs := s.T().Context(), slices.Concat(in.command, []string{"--dry-run"}, in.args)

				wantOut, want := s.run(ctx, strings.NewReader(in.stdin), slices.Concat(in.command, in.args)...)
				s.Require().Error(want)
				out, err := s.run(ctx, strings.NewReader(in.stdin), dryArgs...)

				s.Require().EqualError(err, want.Error())
				s.Equal(errors.Is(want, apperror.ErrUsage), errors.Is(err, apperror.ErrUsage), "exit code")
				s.Equal(wantOut, out)
				s.Empty(s.got)
			}
			var line struct {
				Result string `json:"result"`
				Error  string `json:"error"`
			}
			out, err := s.run(s.T().Context(), strings.NewReader(tc.batch.stdin),
				slices.Concat(tc.batch.command, []string{"--dry-run"}, tc.batch.args)...)
			s.Require().Error(err)
			s.Require().NoError(json.Unmarshal([]byte(out), &line), out)
			s.Equal("invalid", line.Result)
			s.Contains(line.Error, tc.batchReason)
		})
	}
}

// TestFailingSearch requires that a search on which Firefly III would fail is not sent. [unsendables] has only commands
// that change something.
func (s *WireSuite) TestFailingSearch() {
	const reason = `Firefly III fails on the operator "created_on"; use created_at_on`
	command := []string{"search", "transactions"}

	s.refused(input{command: command, args: []string{"--query", "created_on:today"}}, "--query: "+reason)

	stdout, err := s.run(s.T().Context(), strings.NewReader(`{"query":{"query":"created_on:today"}}`),
		"search", "transactions", "--batch")

	s.Require().Error(err)
	s.Contains(stdout, `"result":"invalid"`)
	s.Contains(stdout, "query query: Firefly III fails on the operator")
	s.Empty(s.got)
}

// TestReadOnlyComesFirst requires that read-only mode is reported and not the mistake in the input.
func (s *WireSuite) TestReadOnlyComesFirst() {
	for _, tc := range unsendables() {
		for _, in := range []input{tc.single, tc.batch} {
			s.refused(in, "not allowed with --read-only", "--read-only")
		}
	}
}

// TestMistakeBeforeReadOnly requires that a mistake on the command line is reported and not the read-only mode.
func (s *WireSuite) TestMistakeBeforeReadOnly() {
	for want, args := range map[string][]string{
		"categories delete: missing argument <id>":          {"categories", "delete"},
		`categories delete: unexpected argument "b"`:        {"categories", "delete", "7", "b"},
		"recurrences trigger: missing flag --date":          {"recurrences", "trigger", "7"},
		"data destroy: needs --yes":                         {"data", "destroy", "--objects=tags"},
		"flag provided but not defined: -bogus":             {"categories", "delete", "7", "--bogus"},
		"attachments upload: --batch not supported":         {"attachments", "upload", "--batch"},
		`unknown command "categories frob"`:                 {"categories", "frob"},
		"categories delete: --dry-run given more than once": {"categories", "delete", "7", "--dry-run", "--dry-run"},
	} {
		s.refused(input{command: args[:2], args: args[2:]}, want, "--read-only")
	}
}

// TestCutOffWarning has a list with a second page. The warning about it follows the settings of the log.
func (s *WireSuite) TestCutOffWarning() {
	const page = `{"data":[{"type":"categories","id":"1"}],"meta":{"pagination":{"total":2,"count":1,"per_page":1,` +
		`"current_page":1,"total_pages":2}}}`
	s.answer = func(int) string { return page }
	list := func(settings ...string) string {
		args := slices.Concat([]string{"--url", s.server.URL, "--token", "t0k3n"}, settings, []string{"categories", "list"})
		stdout, stderr, err := s.runRaw(s.T().Context(), nil, args...)
		s.Require().NoError(err, settings)
		s.Equal([]string{page, ""}, strings.Split(stdout, "\n"), "%v: the log must not change the output", settings)

		return stderr
	}

	s.Regexp(`^time=\S+ level=WARN msg="list is cut off" shown=1 total=2 hint="use --all for the whole list"\n$`, list())
	s.Empty(list("--log-level", "error"))
	var line object
	s.Require().NoError(json.Unmarshal([]byte(list("--log-format", "json")), &line))
	s.NotEmpty(line["time"])
	delete(line, "time")
	s.Equal(object{
		"level": "WARN", "msg": "list is cut off", "shown": 1.0, "total": 2.0, "hint": "use --all for the whole list",
	}, line)
}

// TestSearchWarnings searches in a batch. Each line with an operator that Firefly III ignores gets a warning, also if a
// line before had the same one.
func (s *WireSuite) TestSearchWarnings() {
	const lines = `{"query":{"query":"tagg_is:a"}}` + "\n" + `{"query":{"query":"tag_is:a"}}` + "\n" +
		`{"query":{"query":"tagg_is:b"}}` + "\n"

	stdout, stderr, err := s.runRaw(s.T().Context(), strings.NewReader(lines),
		"--url", s.server.URL, "--token", "t0k3n", "search", "transactions", "--batch")

	s.Require().NoError(err)
	s.Equal(3, strings.Count(stdout, `"result":"ok"`), stdout)
	s.Regexp(`^(time=\S+ level=WARN msg="search operator ignored by Firefly III" operator=tagg_is\n){2}$`, stderr)
}

// brokenFile is a file on a disk that fails after the first part, but not before the server has got the request.
type brokenFile struct {
	first   io.Reader
	started <-chan struct{}
	giveUp  <-chan struct{}
}

var errDisk = errors.New("input/output error")

func (f *brokenFile) Read(p []byte) (int, error) {
	if n, err := f.first.Read(p); err == nil {
		return n, nil
	}
	select {
	case <-f.started:
	case <-f.giveUp:
	}

	return 0, errDisk
}

// TestInvalidID has IDs of which Firefly III would read only the number at the start.
func (s *WireSuite) TestInvalidID() {
	const reason = "an ID is a number from 1 to 2147483646, written in digits only"
	for _, value := range []string{"1 x", "1x", "+1", "0", "2147483647"} {
		_, err := s.run(s.T().Context(), nil, "accounts", "delete", value)

		s.Require().EqualError(err, "usage error: accounts delete: <id>: "+reason, value)
	}
	line := strings.NewReader(`{"path":{"id":"1 --batch"}}`)
	stdout, err := s.run(s.T().Context(), line, "accounts", "delete", "--batch")
	s.Require().Error(err)
	s.Contains(stdout, `"error":"path id: `+reason+`"`)
	s.Empty(s.got, "nothing is sent")

	_, err = s.run(s.T().Context(), nil, "accounts", "delete", "007")
	s.Require().NoError(err)
	s.Equal("/api/v1/accounts/007", s.only("zeros at the start").path)
	_, err = s.run(s.T().Context(), strings.NewReader(`{"path":{"id":7}}`), "accounts", "delete", "--batch")
	s.Require().NoError(err)
	s.Equal("/api/v1/accounts/7", s.only("a JSON number").path)
}

// TestInvalidBodyID has IDs in bodies and in the query that Firefly III would read as another ID or as none.
func (s *WireSuite) TestInvalidBodyID() {
	const (
		reason   = ", expected an ID, written in digits only, of at most 64 bits"
		noIDList = ", expected IDs separated by commas, written in digits only"
	)
	for _, in := range []struct {
		stdin, want string
		args        []string
	}{
		{
			`{"transactions":[{"source_id":"1e0"}]}`,
			`-: invalid request: transactions[0].source_id: invalid value "1e0"` + reason,
			[]string{"transactions", "store"},
		},
		{
			`{"transactions":[{"id":null}]}`, `-: invalid request: transactions[0].id: invalid value null` + reason,
			[]string{"recurrences", "update", "1"},
		},
		{
			`{"transactions":[{"id":"abc"}]}`, `-: invalid request: transactions[0].id: invalid value "abc"` + reason,
			[]string{"recurrences", "update", "1"},
		},
		{
			"", `insight expense-total: --accounts: invalid value "0"` + reason,
			[]string{"insight", "expense-total", "--start=2026-01-01", "--end=2026-01-31", "--accounts=1", "--accounts=0"},
		},
		{
			"",
			`data export-transactions: --accounts: invalid value "abc"` + noIDList,
			[]string{"data", "export-transactions", "--start=2026-01-01", "--end=2026-01-31", "--accounts=abc"},
		},
	} {
		_, err := s.run(s.T().Context(), strings.NewReader(in.stdin), in.args...)

		s.Require().EqualError(err, "usage error: "+in.want)
		s.Empty(s.got, "nothing is sent")
	}

	line := `{"body":{"transactions":[{"source_id":"1e0"}]}}`
	stdout, err := s.run(s.T().Context(), strings.NewReader(line), "transactions", "store", "--batch")
	s.Require().Error(err)
	s.Contains(stdout, `transactions[0].source_id: invalid value \"1e0\"`+reason)
	s.Empty(s.got, "nothing is sent")
}

// TestMissingBatchFile has a second input that does not exist, such as a mistyped switch.
func (s *WireSuite) TestMissingBatchFile() {
	lines := filepath.Join(s.T().TempDir(), "ids.ndjson")
	s.Require().NoError(os.WriteFile(lines, []byte(`{"path":{"id":"1"}}`), 0o600))

	stdout, err := s.run(s.T().Context(), nil, "accounts", "delete", "--batch", lines, "\u2013batch")

	s.Require().ErrorIs(err, fs.ErrNotExist)
	s.Empty(stdout)
	s.Empty(s.got, "nothing is sent")
}

// TestBrokenUpload covers a file that cannot be read to its end. The server stores whatever ends properly, so the
// request must break off. The file fails only when the server handles the request: before that, the server would drop
// the broken connection without calling the handler. A file that fails late cannot be made for a real process, so the
// test runs here.
func (s *WireSuite) TestBrokenUpload() {
	ctx, cancel := context.WithTimeout(s.T().Context(), 15*time.Second)
	defer cancel()
	file := &brokenFile{
		first: strings.NewReader(strings.Repeat("x", 1<<20)), started: s.started, giveUp: ctx.Done(),
	}

	stdout, err := s.run(ctx, file, "attachments", "upload", "7")

	s.Require().ErrorIs(err, errDisk)
	s.Empty(stdout)
	// The program does not wait for the server, but closing the server does.
	s.server.Close()
	s.Require().Len(s.got, 1)
	s.Require().ErrorIs(s.got[0].err, io.ErrUnexpectedEOF)
}

func TestWire(t *testing.T) {
	suite.Run(t, new(WireSuite))
}
