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
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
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
}

// SetupTest starts a server of its own for every test, which TearDownTest closes.
func (s *WireSuite) SetupTest() {
	// The handler runs beside the test and must not use the suite but for the list.
	t, started := s.T(), make(chan struct{}, 1)
	s.got, s.started = nil, started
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
		fmt.Fprint(w, "{}")
	}))
}

func (s *WireSuite) TearDownTest() { s.server.Close() }

// run runs the CLI with the given standard input and returns the output.
func (s *WireSuite) run(ctx context.Context, stdin io.Reader, args ...string) (string, error) {
	s.T().Helper()
	var stdout, stderr bytes.Buffer
	err := compose.RunCLI(ctx, compose.CLIProcess{
		Args:      append([]string{"--url", s.server.URL, "--token", "t0k3n"}, args...),
		LookupEnv: func(string) (string, bool) { return "", false },
		ReadFile:  os.ReadFile,
		OpenFile:  func(name string) (io.ReadCloser, error) { return os.Open(filepath.Clean(name)) },
		StatFile:  func(name string) (fs.FileInfo, error) { return os.Stat(filepath.Clean(name)) },
		Stdin:     stdin,
		Stdout:    &stdout,
		Stderr:    &stderr,
	})

	return stdout.String(), err
}

// only returns the one request since the last call.
func (s *WireSuite) only(command string) request {
	s.T().Helper()
	s.Require().Len(s.got, 1, command)
	got := s.got[0]
	s.got = nil

	return got
}

// call is one call of an operation, for the command line and for a batch.
type call struct {
	args     []string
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
		if parameter["in"] == "path" {
			if strings.HasSuffix(strings.ToLower(name), "id") {
				values = []string{"7"}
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
			fields = append(fields, fmt.Sprintf("%q:null", name))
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
	routes := d.routes()
	operations := handler.FireflySpecs(
		compose.FireflyAdapter(slog.New(slog.DiscardHandler), config.Firefly{}).Operations())
	s.Len(operations, len(routes), "every operation of the spec has a command")

	for i := range operations {
		operation := &operations[i]
		r, ok := routes[operation.OperationID]
		s.Require().True(ok, "%s is not in the spec", operation.OperationID)
		c := s.call(d, operation, &r)
		command := strings.Join(c.args, " ")

		stdout, err := s.run(s.T().Context(), strings.NewReader(c.body), c.args...)

		s.Require().NoError(err, command)
		s.Equal("{}\n", stdout, command)
		single := s.only(command)
		s.compare(&c, &r, &single, command)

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
		stdout, err = s.run(s.T().Context(), bytes.NewReader(line), operation.Group, operation.Verb, "--batch")
		s.Require().NoError(err, "%s", line)
		s.JSONEq(`{"input":"-","line":1,"result":"ok","kind":"json","body":{}}`, stdout, "%s", line)
		s.Equal(single, s.only(command), "the batch line %s must give the same request", line)
	}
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
