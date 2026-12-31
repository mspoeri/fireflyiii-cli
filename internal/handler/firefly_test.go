//go:build unit

package handler_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const mebibyte = 1 << 20

var errBroken = errors.New("broken")

// fakeAPI is a Firefly III that records the order of the calls. A body that contains "bad" fails the check. A method
// that it lacks panics.
type fakeAPI struct {
	port.FireflyAPI

	checkErr error
	// validateErr is the result of every check, if set.
	validateErr error
	// respond answers a call; the default is the JSON body {"n":<number of the call>}.
	respond func(n int, body string) (port.FireflyResult, error)
	calls   []string
	closed  int
	// last is the last request, without its body.
	last port.FireflyRequest
	// extent is the extent of every answer, and measured holds the answers for which it was asked.
	extent   port.ListExtent
	measured []string
}

// accountShape is the output of --print-fields for storeAccount.
const accountShape = `{"name":"string"}`

func (*fakeAPI) Operations() []port.FireflyOperation {
	id := []port.FireflyArg{{Name: "id"}}

	return []port.FireflyOperation{
		{
			ID: "listAccount", Resource: "accounts", Results: []port.ResultKind{port.ResultJSON},
			Params: []port.FireflyParam{{Name: "accounts[]", List: true}, {Name: "page", Kind: port.ValueInteger}},
			Paged:  true,
		},
		{
			ID: "storeAccount", Resource: "accounts", Body: port.BodyJSON,
			BodyFields: []port.FireflyField{{Name: "name", Kind: port.ValueString}},
			Results:    []port.ResultKind{port.ResultJSON}, Changes: true,
		},
		{
			ID: "deleteAccount", Resource: "accounts", Args: id, Results: []port.ResultKind{port.ResultEmpty},
			Changes: true,
		},
		{ID: "uploadAttachment", Resource: "attachments", Args: id, Body: port.BodyBinary, Changes: true},
		{
			ID: "getCron", Resource: "cron", Results: []port.ResultKind{port.ResultJSON}, Changes: true,
			Args: []port.FireflyArg{{Name: "key", Mask: "[key]"}, {Name: "id"}},
			Params: []port.FireflyParam{
				{Name: "accounts[]", List: true}, {Name: "start_date"}, {Name: "force", Kind: port.ValueBoolean},
			},
		},
	}
}

func (f *fakeAPI) Check() error { return f.checkErr }

func (f *fakeAPI) read(req port.FireflyRequest) string {
	f.last = req
	f.last.JSON, f.last.Upload = nil, nil
	if req.Upload == nil {
		return string(req.JSON)
	}
	data, err := io.ReadAll(req.Upload)
	if err != nil {
		return err.Error()
	}

	return string(data)
}

func (f *fakeAPI) Validate(req port.FireflyRequest) error {
	if req.Upload != nil {
		return errBroken
	}
	body := f.read(req)
	f.calls = append(f.calls, strings.TrimSpace("validate "+body))
	switch {
	case f.validateErr != nil:
		return f.validateErr
	case strings.Contains(body, "bad"):
		return &port.InvalidRequestError{Reason: "unknown fields: bad"}
	case len(req.Args) > 0 && req.Args[0] == "x":
		return &port.InvalidRequestError{Arg: "id", Reason: "no id"}
	case len(req.Query["accounts[]"]) > 0 && req.Query["accounts[]"][0] == "x":
		return &port.InvalidRequestError{Param: "accounts[]", Reason: "no account"}
	default:
		return nil
	}
}

func (f *fakeAPI) Call(_ context.Context, req port.FireflyRequest) (port.FireflyResult, error) {
	return f.answer("call ", req)
}

func (*fakeAPI) Loss(context.Context, port.FireflyRequest) (port.Loss, error) {
	return port.Loss{}, nil
}

func (f *fakeAPI) CallAll(_ context.Context, req port.FireflyRequest) (port.FireflyResult, error) {
	return f.answer("call all ", req)
}

func (f *fakeAPI) ExtentOf(answer []byte) port.ListExtent {
	f.measured = append(f.measured, string(answer))

	return f.extent
}

func (f *fakeAPI) answer(call string, req port.FireflyRequest) (port.FireflyResult, error) {
	body := f.read(req)
	f.calls = append(f.calls, strings.TrimSpace(call+body))
	n := 0
	for _, call := range f.calls {
		if strings.HasPrefix(call, "call") {
			n++
		}
	}
	if f.respond != nil {
		return f.respond(n, body)
	}

	return f.result(port.ResultJSON, strings.NewReader(`{"n":`+string(rune('0'+n))+`}`)), nil
}

// result returns a result whose Close is counted.
func (f *fakeAPI) result(kind port.ResultKind, body io.Reader) port.FireflyResult {
	return port.FireflyResult{Kind: kind, Body: closer{Reader: body, close: func() error {
		f.closed++

		return nil
	}}}
}

type closer struct {
	io.Reader

	close func() error
}

func (c closer) Close() error { return c.close() }

// brokenReader fails like an answer that breaks off.
type brokenReader struct{ err error }

func (r brokenReader) Read([]byte) (int, error) { return 0, r.err }

// endReader is an empty input that calls the function when it is read.
type endReader func()

func (r endReader) Read([]byte) (int, error) {
	r()

	return 0, io.EOF
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errBroken }

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = '0'
	}

	return len(p), nil
}

type FireflySuite struct {
	suite.Suite

	api      *fakeAPI
	readOnly bool
	files    map[string]string
	out      bytes.Buffer
	log      bytes.Buffer // from the level warn on
}

func (s *FireflySuite) reset() {
	s.api = &fakeAPI{}
	s.readOnly = false
	s.files = map[string]string{}
	s.out.Reset()
	s.log.Reset()
}

func (s *FireflySuite) SetupTest() { s.reset() }

func (s *FireflySuite) SetupSubTest() { s.reset() }

func (s *FireflySuite) streams(stdin string) cli.IO {
	open := func(name string) (io.ReadCloser, error) {
		content, ok := s.files[name]
		if !ok {
			return nil, os.ErrNotExist
		}

		return io.NopCloser(strings.NewReader(content)), nil
	}

	stat := func(name string) (fs.FileInfo, error) { return fstest.MapFS{name: {}}.Stat(name) }

	return cli.IO{In: strings.NewReader(stdin), Out: &s.out, Err: io.Discard, Open: open, Stat: stat}
}

// lines returns the output line by line.
func (s *FireflySuite) lines() []string {
	s.T().Helper()

	return strings.Split(strings.TrimSuffix(s.out.String(), "\n"), "\n")
}

// runIO runs the operation of inv with the given streams.
func (s *FireflySuite) runIO(ctx context.Context, streams cli.IO, inv cli.Invocation) error {
	s.T().Helper()
	svc := domain.NewFirefly(s.api, domain.FireflyOptions{ReadOnly: s.readOnly})
	logger := slog.New(slog.NewTextHandler(&s.log, &slog.HandlerOptions{Level: slog.LevelWarn}))
	commands := handler.NewFireflyCommands(streams, logger, svc, handler.FireflySpecs(s.api.Operations()), inv)
	for _, command := range commands {
		if command.Name == inv.Group {
			return command.Run(ctx, []string{"ignored"})
		}
	}
	s.FailNow("no such group", inv.Group)

	return nil
}

func (s *FireflySuite) run(stdin string, inv cli.Invocation) error {
	s.T().Helper()

	return s.runIO(s.T().Context(), s.streams(stdin), inv)
}

func store(inputs ...string) cli.Invocation {
	return cli.Invocation{Group: "accounts", Verb: "store", Inputs: inputs}
}

func list() cli.Invocation { return cli.Invocation{Group: "accounts", Verb: "list"} }

func upload(inputs ...string) cli.Invocation {
	return cli.Invocation{Group: "attachments", Verb: "upload", Args: []string{"1"}, Inputs: inputs}
}

func batch(verb string, inputs ...string) cli.Invocation {
	return cli.Invocation{Group: "accounts", Verb: verb, Inputs: inputs, Batch: true}
}

func (s *FireflySuite) TestCommands() {
	s.Run("one command per group with its verbs", func() {
		svc := domain.NewFirefly(s.api, domain.FireflyOptions{})
		commands := handler.NewFireflyCommands(
			cli.IO{}, slog.New(slog.DiscardHandler), svc, handler.FireflySpecs(s.api.Operations()), cli.Invocation{})

		s.Require().Len(commands, 3)
		s.Equal("accounts", commands[0].Name)
		s.Equal([]string{"delete", "list", "store"}, commands[0].Verbs)
		s.Equal("attachments", commands[1].Name)
		s.Equal("cron", commands[2].Name)
		for _, command := range commands {
			s.NotEmpty(command.Summary)
			s.Require().ErrorIs(command.Run(s.T().Context(), nil), apperror.ErrUsage)
		}
	})
}

func (s *FireflySuite) TestSettings() {
	s.Run("unusable settings stop the run before any input is read", func() {
		for _, inv := range []cli.Invocation{store(), batch("store")} {
			s.api.checkErr = port.ErrNotConfigured
			streams := s.streams("")
			streams.In = brokenReader{errBroken}

			err := s.runIO(s.T().Context(), streams, inv)

			s.Require().ErrorIs(err, apperror.ErrConfig)
			s.Require().EqualError(err, "invalid configuration: firefly not configured")
			s.Empty(s.api.calls)
		}
	})

	s.Run("the message says how to set the setting, if that helps", func() {
		for want, finding := range map[string]error{
			"token is empty; run 'ff3 init', or set FIREFLY_TOKEN or --token":         port.ErrTokenEmpty,
			"token contains a line break or another invalid character":                port.ErrTokenInvalid,
			"url is empty; run 'ff3 init', or set FIREFLY_URL or --url":               port.ErrURLEmpty,
			"url is not an http or https URL; set FIREFLY_URL or --url":               port.ErrURLInvalid,
			"url contains a query or a fragment; set FIREFLY_URL or --url without it": port.ErrURLQuery,
			"timeout is negative; set FIREFLY_TIMEOUT or --timeout (0 for no limit)":  port.ErrTimeoutNegative,
		} {
			s.api.checkErr = fmt.Errorf("%w: %w", port.ErrNotConfigured, finding)

			err := s.run("", list())

			s.Require().ErrorIs(err, apperror.ErrConfig)
			s.Require().ErrorIs(err, finding)
			s.Require().EqualError(err, "invalid configuration: firefly not configured: "+want)
		}
	})

	s.Run("another error of the check stays as it is", func() {
		s.api.checkErr = errBroken

		s.Require().Equal(errBroken, s.run("", list()))
	})
}

func (s *FireflySuite) TestReadOnly() {
	s.Run("refuses a change before missing settings and before any input is read", func() {
		for _, inv := range []cli.Invocation{store(), store("missing"), batch("store")} {
			s.readOnly = true
			s.api.checkErr = port.ErrNotConfigured
			streams := s.streams("")
			streams.In = endReader(func() { s.Fail("the input must not be read") })

			err := s.runIO(s.T().Context(), streams, inv)

			s.Require().ErrorIs(err, apperror.ErrUsage)
			s.Require().EqualError(err,
				"usage error: accounts store: not allowed with --read-only, because it changes data, see 'ff3 help'")
			s.Empty(s.api.calls)
			s.Empty(s.out.String())
		}
	})

	s.Run("allows what changes nothing", func() {
		s.readOnly = true

		s.Require().NoError(s.run("", list()))
		s.Equal([]string{"validate", "call"}, s.api.calls)
	})

	s.Run("allows a dry run and the fields of the body", func() {
		dryRun, fields := store(), store()
		dryRun.DryRun, fields.PrintFields = true, true
		for _, inv := range []cli.Invocation{dryRun, fields} {
			s.readOnly = true

			s.Require().NoError(s.run("{}", inv))
			s.NotEmpty(s.out.String())
		}
		s.Equal([]string{"validate {}"}, s.api.calls)
	})
}

func (s *FireflySuite) TestSingleOrder() {
	s.Run("every input is checked before the first request is sent", func() {
		s.files = map[string]string{"a": `{"a":1}`, "b": `{"b":1}`}

		s.Require().NoError(s.run(`{"in":1}`, store("a", "-", "b")))

		s.Equal([]string{
			`validate {"a":1}`, `validate {"in":1}`, `validate {"b":1}`, `call {"a":1}`, `call {"in":1}`, `call {"b":1}`,
		}, s.api.calls)
		s.Equal("{\"n\":1}\n{\"n\":2}\n{\"n\":3}\n", s.out.String())
		s.Equal(3, s.api.closed)
	})

	s.Run("an invalid input behind a valid one sends nothing", func() {
		s.files = map[string]string{"valid.json": `{}`, "invalid.json": `{"bad":1}`}

		err := s.run("", store("valid.json", "invalid.json"))

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Require().EqualError(err, "usage error: invalid.json: invalid request: unknown fields: bad")
		s.Equal([]string{"validate {}", `validate {"bad":1}`}, s.api.calls)
		s.Empty(s.out.String())
	})

	s.Run("an unreadable input is neither checked nor sent, and nor is a valid one next to it", func() {
		s.files = map[string]string{"valid.json": `{}`, "latin1.json": "{\"a\":\"K\xfcche\"}"}
		const want = "usage error: latin1.json: invalid request: invalid JSON: not valid UTF-8; save the input as UTF-8 " +
			"without a byte order mark"

		err := s.run("", store("latin1.json", "valid.json"))

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Require().EqualError(err, want)
		s.Empty(s.api.calls)

		s.Require().EqualError(s.run("", store("valid.json", "latin1.json")), want)
		s.Equal([]string{"validate {}"}, s.api.calls)
		s.Empty(s.out.String())
	})

	s.Run("a missing file stops the run before any check", func() {
		s.files = map[string]string{"a": `{"bad":1}`}

		err := s.run("", store("a", "missing"))

		s.Require().ErrorIs(err, os.ErrNotExist)
		s.Require().NotErrorIs(err, apperror.ErrUsage)
		s.Empty(s.api.calls)
	})

	s.Run("an input over 10 MiB stops the run", func() {
		err := s.run(strings.Repeat(" ", 10*mebibyte+1), store())

		s.Require().ErrorIs(err, cli.ErrInputTooLarge)
		s.Empty(s.api.calls)
	})

	s.Run("an input that breaks off stops the run", func() {
		streams := s.streams("")
		streams.In = brokenReader{errBroken}

		s.Require().ErrorIs(s.runIO(s.T().Context(), streams, store()), errBroken)
		s.Empty(s.api.calls)
	})

	s.Run("a terminal is no input", func() {
		for _, inv := range []cli.Invocation{store(), upload(), batch("store")} {
			streams := s.streams("")
			streams.InIsTerminal = true

			s.Require().ErrorIs(s.runIO(s.T().Context(), streams, inv), apperror.ErrUsage)
		}
	})

	s.Run("the first failing request stops the run after the results before it", func() {
		s.files = map[string]string{"a": "1", "b": "2", "c": "3"}
		s.api.respond = func(n int, _ string) (port.FireflyResult, error) {
			if n == 2 {
				return port.FireflyResult{}, &port.ResponseError{Kind: port.ErrServer}
			}

			return s.api.result(port.ResultJSON, strings.NewReader("{}\n")), nil
		}

		err := s.run("", store("a", "b", "c"))

		s.Require().EqualError(err, "firefly api: server error")
		s.Equal("{}\n", s.out.String())
		s.Len(s.api.calls, 5)
	})
}

func (s *FireflySuite) TestSingleValues() {
	s.Run("an operation without a body does not read standard input", func() {
		streams := s.streams("")
		streams.In = brokenReader{errBroken}
		inv := list()
		inv.Query = map[string][]string{"page": {"2"}}

		s.Require().NoError(s.runIO(s.T().Context(), streams, inv))
		s.Equal([]string{"validate", "call"}, s.api.calls)
		s.Equal(port.FireflyRequest{OperationID: "listAccount", Query: inv.Query}, s.api.last)
	})

	s.Run("an invalid flag value names the flag", func() {
		inv := list()
		inv.Query = map[string][]string{"accounts[]": {"x"}}

		err := s.run("", inv)

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Require().EqualError(err, "usage error: accounts list: --accounts: no account")
		s.Equal([]string{"validate"}, s.api.calls)
	})

	s.Run("any other finding names the command", func() {
		s.api.validateErr = &port.InvalidRequestError{Reason: "no"}

		s.Require().EqualError(s.run("", list()), "usage error: accounts list: invalid request: no")
	})

	s.Run("an error that is no finding stays as it is", func() {
		s.api.validateErr = errBroken

		s.Require().Equal(errBroken, s.run("", list()))
	})

	s.Run("an invalid argument names the argument", func() {
		err := s.run("", cli.Invocation{Group: "accounts", Verb: "delete", Args: []string{"x"}})

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Require().EqualError(err, "usage error: accounts delete: <id>: no id")
	})
}

func (s *FireflySuite) TestPrintFields() {
	inv := cli.Invocation{Group: "accounts", Verb: "store", PrintFields: true}

	s.Run("needs no settings, reads no input and sends nothing", func() {
		s.api.checkErr = port.ErrNotConfigured
		streams := s.streams("")
		streams.In = endReader(func() { s.Fail("the input must not be read") })

		s.Require().NoError(s.runIO(s.T().Context(), streams, inv))
		s.Equal([]string{accountShape, ""}, strings.Split(s.out.String(), "\n"), "the shape on a line of its own")
		s.Empty(s.api.calls)
	})

	s.Run("reports a failed write", func() {
		streams := s.streams("")
		streams.Out = brokenWriter{}

		s.Require().EqualError(s.runIO(s.T().Context(), streams, inv), "write output: broken")
	})
}

func (s *FireflySuite) TestDryRun() {
	const bodyLine = `{"command":"accounts store","result":"planned","path":{},"query":{},"body":`
	dry := func(inv cli.Invocation) cli.Invocation {
		inv.DryRun = true

		return inv
	}

	s.Run("needs no settings, checks the request and prints it instead of sending it", func() {
		s.api.checkErr = port.ErrNotConfigured

		s.Require().NoError(s.run("{\n  \"a\": \"<b>\", \"c\": null\n}\n", dry(store())))
		s.Equal([]string{bodyLine + `{"a":"<b>","c":null}}`}, s.lines())
		s.Equal([]string{"validate {\n  \"a\": \"<b>\", \"c\": null\n}"}, s.api.calls)
	})

	s.Run("prints the flags with their API names, and a secret argument as its mask", func() {
		s.Require().NoError(s.run("", dry(cli.Invocation{
			Group: "cron", Verb: "get", Args: []string{"s3cret", "7"},
			Query: map[string][]string{"accounts[]": {"1"}, "start_date": {"2026-01-31"}},
		})))
		s.Equal([]string{`{"command":"cron get","result":"planned","path":{"id":"7","key":"[key]"},` +
			`"query":{"accounts[]":["1"],"start_date":"2026-01-31"}}`}, s.lines())
		s.Equal([]string{"validate"}, s.api.calls)
	})

	s.Run("prints one line per input in their order", func() {
		s.files = map[string]string{"b": `{"n":1}`, "a": `{"n":2}`}

		s.Require().NoError(s.run("", dry(store("b", "a"))))
		s.Equal([]string{bodyLine + `{"n":1}}`, bodyLine + `{"n":2}}`}, s.lines())
		s.Equal([]string{`validate {"n":1}`, `validate {"n":2}`}, s.api.calls)
	})

	s.Run("an invalid input gives the error of a real run and no output", func() {
		s.files = map[string]string{"valid": `{}`, "invalid": `{"bad":1}`}
		inv := store("valid", "invalid")
		want := s.run("", inv)
		s.Require().ErrorIs(want, apperror.ErrUsage)

		s.Require().EqualError(s.run("", dry(inv)), want.Error())
		s.Empty(s.out.String())
	})

	s.Run("an invalid argument is an error, with or without an input", func() {
		for _, inv := range []cli.Invocation{upload(), {Group: "accounts", Verb: "delete"}} {
			inv.Args = []string{"x"}

			s.Require().ErrorIs(s.run("", dry(inv)), apperror.ErrUsage)
			s.Empty(s.out.String())
		}
	})

	s.Run("does not open the file of an upload", func() {
		s.Require().NoError(s.run("", dry(upload("missing"))))
		s.Equal([]string{`{"command":"attachments upload","result":"planned","path":{"id":"1"},"query":{}}`}, s.lines())
		s.Equal([]string{"validate"}, s.api.calls)
	})

	s.Run("reports a failed write", func() {
		streams := s.streams("{}")
		streams.Out = brokenWriter{}

		s.Require().EqualError(s.runIO(s.T().Context(), streams, dry(store())), "write output: broken")
	})
}

func (s *FireflySuite) TestBatchDryRun() {
	const planned = `{"input":"-","line":1,"result":"planned","kind":"dry-run"}`
	inv := batch("store")
	inv.DryRun = true

	s.Run("only valid lines are a success and need no settings", func() {
		s.api.checkErr = port.ErrNotConfigured

		s.Require().NoError(s.run(`{"body":{"a":1}}`, inv))
		s.Equal([]string{planned}, s.lines())
		s.Equal([]string{`validate {"a":1}`}, s.api.calls)
	})

	s.Run("an invalid line fails the run and does not stop it", func() {
		s.Require().EqualError(s.run(`{"body":{"a":1}}`+"\n"+`{"body":{"bad":1}}`+"\n"+`{"x":1}`+"\n", inv), errBatch)
		s.Equal([]string{
			planned,
			`{"input":"-","line":2,"result":"invalid","kind":"invalid-request","error":"unknown fields: bad"}`,
			`{"input":"-","line":3,"result":"invalid","kind":"invalid-request","error":"unknown envelope key x"}`,
		}, s.lines())
	})
}

func (s *FireflySuite) TestUpload() {
	s.Run("is checked without its body, which is read once by the call", func() {
		s.files = map[string]string{"r.pdf": "\x00raw"}

		s.Require().NoError(s.run("", upload("r.pdf")))
		s.Equal([]string{"validate", "call \x00raw"}, s.api.calls)
	})

	s.Run("may hold bytes that are no JSON text", func() {
		s.Require().NoError(s.run("\xff\\ud800", upload()))
		s.Equal([]string{"validate", "call \xff\\ud800"}, s.api.calls)
	})

	s.Run("has no size limit", func() {
		s.Require().NoError(s.run(strings.Repeat("x", 11*mebibyte), upload()))
	})

	s.Run("an invalid argument sends nothing", func() {
		inv := upload()
		inv.Args = []string{"x"}

		s.Require().EqualError(s.run("raw", inv), "usage error: attachments upload: <id>: no id")
		s.Equal([]string{"validate"}, s.api.calls)
	})

	s.Run("an input that cannot be read sends nothing", func() {
		streams := s.streams("")
		streams.In = brokenReader{errBroken}

		err := s.runIO(s.T().Context(), streams, upload())

		s.Require().EqualError(err, "read -: read input: broken")
		s.Require().NotErrorIs(err, apperror.ErrUsage)
		s.Equal([]string{"validate"}, s.api.calls)
	})

	s.Run("an empty input is sent", func() {
		s.Require().NoError(s.run("", upload()))
		s.Equal([]string{"validate", "call"}, s.api.calls)
	})

	s.Run("a failed call is no error of the input, and gets a hint if it is a rejection without a reason", func() {
		for want, answer := range map[string]*port.ResponseError{
			"rejected; the server gives no reason, for example an empty file or a file type it does not accept": {
				Kind: port.ErrRejected,
			},
			"rejected: too large": {Kind: port.ErrRejected, Message: "too large"},
			"rejected\n  file: too large": {
				Kind: port.ErrRejected, Fields: map[string][]string{"file": {"too large"}},
			},
			"server error": {Kind: port.ErrServer},
		} {
			s.api.respond = func(int, string) (port.FireflyResult, error) { return port.FireflyResult{}, answer }

			s.Require().EqualError(s.run("raw", upload()), "firefly api: "+want)
		}
	})
}

func (s *FireflySuite) TestSingleOutput() {
	respond := func(kind port.ResultKind, body io.Reader) {
		s.api.respond = func(int, string) (port.FireflyResult, error) { return s.api.result(kind, body), nil }
	}

	s.Run("bytes are copied unchanged and closed", func() {
		respond(port.ResultBinary, strings.NewReader("a\x00b"))

		s.Require().NoError(s.run("", list()))
		s.Equal("a\x00b", s.out.String())
		s.Equal(1, s.api.closed)
	})

	s.Run("an empty result prints nothing", func() {
		respond(port.ResultEmpty, strings.NewReader(""))

		s.Require().NoError(s.run("", list()))
		s.Empty(s.out.String())
	})

	s.Run("JSON over 64 MiB prints nothing", func() {
		respond(port.ResultJSON, io.LimitReader(zeros{}, 64*mebibyte+1))

		err := s.run("", list())

		s.Require().EqualError(err, "response too large: JSON body over 64 MiB, not shown")
		s.Require().NotErrorIs(err, apperror.ErrUsage)
		s.Empty(s.out.String())
		s.Equal(1, s.api.closed)
	})

	s.Run("a change with an answer over 64 MiB was made", func() {
		respond(port.ResultJSON, io.LimitReader(zeros{}, 64*mebibyte+1))

		s.Require().EqualError(s.run("{}", store()),
			"response too large: JSON body over 64 MiB, not shown (the request was applied)")
		s.Empty(s.out.String())
	})

	s.Run("an answer that breaks off is a transport error", func() {
		for _, kind := range []port.ResultKind{port.ResultJSON, port.ResultBinary} {
			respond(kind, brokenReader{&port.TransportError{Cause: errBroken}})

			s.Require().EqualError(s.run("", list()), "transport: broken")
		}
		s.Empty(s.out.String())
	})

	s.Run("a failed write is reported", func() {
		for _, kind := range []port.ResultKind{port.ResultJSON, port.ResultBinary} {
			respond(kind, strings.NewReader("{}"))
			streams := s.streams("")
			streams.Out = brokenWriter{}

			s.Require().EqualError(s.runIO(s.T().Context(), streams, list()), "write output: broken")
		}
	})

	s.Run("a failed close is reported", func() {
		s.api.respond = func(int, string) (port.FireflyResult, error) {
			return port.FireflyResult{
				Kind: port.ResultBinary, Body: closer{strings.NewReader("a"), func() error { return errBroken }},
			}, nil
		}

		s.Require().EqualError(s.run("", list()), "close response: broken")
	})
}

func (s *FireflySuite) TestAll() {
	all := list()
	all.All = true
	all.Query = map[string][]string{"accounts[]": {"3"}, "limit": {"1"}}

	s.Run("prints the document with the entries of all pages", func() {
		document := `{"data":[1, 2]}`
		s.readOnly = true
		s.api.respond = func(int, string) (port.FireflyResult, error) {
			return s.api.result(port.ResultJSON, strings.NewReader(document)), nil
		}

		s.Require().NoError(s.run("", all))

		s.Equal(document+"\n", s.out.String())
		s.Equal([]string{"validate", "call all"}, s.api.calls)
		s.Equal(port.FireflyRequest{OperationID: "listAccount", Args: all.Args, Query: all.Query}, s.api.last)
		s.Equal(1, s.api.closed)
	})

	s.Run("a value that fails its check sends nothing", func() {
		inv := all
		inv.Query = map[string][]string{"accounts[]": {"x"}}

		s.Require().EqualError(s.run("", inv), "usage error: accounts list: --accounts: no account")
		s.Equal([]string{"validate"}, s.api.calls)
	})

	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"a list that changed": {port.ErrListChanged, "the list changed while its pages were read, repeat the call"},
		"a server that ignores the page": {
			port.ErrPageIgnored,
			"the server answered with another page than the requested one: leave out --all and use a larger " +
				"--limit",
		},
		"no list":            {port.ErrNoList, "the answer is not a page of a list"},
		"a list over 64 MiB": {port.ErrListTooLarge, "the list is larger than 64 MiB, read it page by page"},
		"a refused token": {
			&port.ResponseError{Kind: port.ErrUnauthorized, Unauthenticated: true},
			"firefly api: unauthorized; check the access token",
		},
	} {
		s.Run(name+" prints nothing", func() {
			s.api.respond = func(int, string) (port.FireflyResult, error) { return port.FireflyResult{}, tc.err }

			err := s.run("", all)

			s.Require().EqualError(err, tc.want)
			s.Require().ErrorIs(err, tc.err)
			s.Require().NotErrorIs(err, apperror.ErrUsage)
			s.Empty(s.out.String())
		})
	}
}

func (s *FireflySuite) TestCutOff() {
	answer := `{"data": [1]}`
	respond := func(extent port.ListExtent) {
		s.api.extent = extent
		s.api.respond = func(int, string) (port.FireflyResult, error) {
			return s.api.result(port.ResultJSON, strings.NewReader(answer)), nil
		}
	}
	cut, complete := port.ListExtent{Shown: 1, Total: 2, Cut: true}, port.ListExtent{}

	s.Run("a page of a longer list is printed unchanged, with a warning", func() {
		respond(cut)
		inv := list()
		inv.Query = map[string][]string{"accounts[]": {"3"}}

		s.Require().NoError(s.run("", inv))

		s.Equal(answer+"\n", s.out.String())
		s.Equal([]string{s.out.String()}, s.api.measured, "the printed answer is measured")
		s.Regexp(`^time=\S+ level=WARN msg="list is cut off" shown=1 total=2 hint="use --all for the whole list"\n$`,
			s.log.String())
	})

	s.Run("a list that --limit cuts off has the same warning", func() {
		respond(cut)
		inv := list()
		inv.Query = map[string][]string{"limit": {"1"}}

		s.Require().NoError(s.run("", inv))

		s.Equal(answer+"\n", s.out.String())
		s.Regexp(`^time=\S+ level=WARN msg="list is cut off" shown=1 total=2 hint="use --all for the whole list"\n$`,
			s.log.String())
	})

	s.Run("a list that was not printed has no warning", func() {
		respond(cut)
		streams := s.streams("")
		streams.Out = brokenWriter{}

		s.Require().EqualError(s.runIO(s.T().Context(), streams, list()), "write output: broken")
		s.Empty(s.log.String())
	})

	all, limit, number, both := list(), list(), list(), list()
	all.All = true
	limit.Query = map[string][]string{"limit": {"1"}}
	number.Query = map[string][]string{"page": {"1"}}
	both.Query = map[string][]string{"limit": {"1"}, "page": {"1"}}
	for name, tc := range map[string]*struct {
		inv    cli.Invocation
		stdin  string
		extent port.ListExtent
	}{
		"a complete list":              {inv: list(), extent: complete},
		"--all":                        {inv: all, extent: cut},
		"a complete list with --limit": {inv: limit, extent: complete},
		"--page":                       {inv: number, extent: cut},
		"--limit with --page":          {inv: both, extent: cut},
		"--batch":                      {inv: batch("list"), stdin: "{}\n", extent: cut},
		"an operation without a list":  {inv: store(), stdin: "{}", extent: cut},
	} {
		s.Run(name+" has no warning", func() {
			respond(tc.extent)

			s.Require().NoError(s.run(tc.stdin, tc.inv))
			s.NotEmpty(s.out.String())
			s.Empty(s.log.String())
		})
	}
}

// TestSingleBrokenJSON covers answers of a successful request that are not exactly one JSON value. Nothing of them may
// get out, neither on standard output nor in the error, so most of them hold a marker and the whole text is compared.
func (s *FireflySuite) TestSingleBrokenJSON() {
	const (
		marker = "s3cret"
		want   = "response body is not valid JSON, not shown"
	)

	for name, body := range map[string]string{
		"cut off":                         `{"data":"` + marker,
		"two values":                      `{"a":"` + marker + `"} {"b":1}`,
		"a web page":                      "<html>" + marker + "</html>",
		"only white space":                " \r\n\t\n",
		"a byte order mark":               "\ufeff" + `{"a":"` + marker + `"}`,
		"a raw control character":         "{\"a\":\"" + marker + "\x01\"}",
		"nested deeper than 10000 levels": strings.Repeat("[", 10001) + strings.Repeat("]", 10001),
	} {
		s.Run(name, func() {
			s.api.respond = func(int, string) (port.FireflyResult, error) {
				return s.api.result(port.ResultJSON, strings.NewReader(body)), nil
			}

			err := s.run("", list())

			s.Require().EqualError(err, want)
			s.Require().NotErrorIs(err, apperror.ErrUsage)
			s.Require().NotErrorIs(err, apperror.ErrConfig)
			s.Empty(s.out.String())
			s.Equal(1, s.api.closed)
		})
	}

	s.Run("the run stops after the results before it", func() {
		s.files = map[string]string{"a": "1", "b": "2", "c": "3"}
		s.api.respond = func(n int, _ string) (port.FireflyResult, error) {
			body := `{"n":1}`
			if n == 2 {
				body = `{"n":`
			}

			return s.api.result(port.ResultJSON, strings.NewReader(body)), nil
		}

		err := s.run("", store("a", "b", "c"))

		s.Require().EqualError(err, want+" (the request was applied)")
		s.Equal("{\"n\":1}\n", s.out.String())
		s.Equal([]string{"validate 1", "validate 2", "validate 3", "call 1", "call 2"}, s.api.calls)
		s.Equal(2, s.api.closed)
	})

	s.Run("a failed close does not hide it", func() {
		s.api.respond = func(int, string) (port.FireflyResult, error) {
			return port.FireflyResult{
				Kind: port.ResultJSON, Body: closer{strings.NewReader(`{"a":`), func() error { return errBroken }},
			}, nil
		}

		s.Require().EqualError(s.run("", list()), want)
		s.Empty(s.out.String())
	})
}

// TestSingleUnchanged covers answers that look unusual but are printed as they are.
func (s *FireflySuite) TestSingleUnchanged() {
	for name, tc := range map[string]struct {
		kind       port.ResultKind
		body, want string
	}{
		"null":                             {port.ResultJSON, "null", "null\n"},
		"a scalar":                         {port.ResultJSON, "-1.50", "-1.50\n"},
		"white space around the value":     {port.ResultJSON, "\r\n { \"a\" : 1 }\t", "\r\n { \"a\" : 1 }\t\n"},
		"a newline at the end":             {port.ResultJSON, "{}\n", "{}\n"},
		"a string that is not valid UTF-8": {port.ResultJSON, "{\"a\":\"\xff\xc3\"}", "{\"a\":\"\xff\xc3\"}\n"},
		"bytes that look like broken JSON": {port.ResultBinary, `{"a":`, `{"a":`},
	} {
		s.Run(name, func() {
			s.api.respond = func(int, string) (port.FireflyResult, error) {
				return s.api.result(tc.kind, strings.NewReader(tc.body)), nil
			}

			s.Require().NoError(s.run("", list()))
			s.Equal(tc.want, s.out.String())
			s.Equal(1, s.api.closed)
		})
	}
}

func (s *FireflySuite) TestErrors() {
	for name, in := range map[string]struct {
		err    error
		stderr string
		line   string
	}{
		"unauthorized": {
			&port.ResponseError{Kind: port.ErrUnauthorized, Message: "Un[token]uth.", Unauthenticated: true},
			"firefly api: unauthorized: Un[token]uth.; check the access token",
			`"result":"failed","kind":"unauthorized","error":"Un[token]uth."`,
		},
		"unauthorized for a lack of rights": {
			&port.ResponseError{Kind: port.ErrUnauthorized, Message: "This action is unauthorized."},
			"firefly api: unauthorized: This action is unauthorized.",
			`"result":"failed","kind":"unauthorized","error":"This action is unauthorized."`,
		},
		"unauthorized without a message": {
			&port.ResponseError{Kind: port.ErrUnauthorized},
			"firefly api: unauthorized", `"result":"failed","kind":"unauthorized","error":"unauthorized"`,
		},
		"forbidden": {
			&port.ResponseError{Kind: port.ErrForbidden, Message: "no"},
			"firefly api: forbidden: no", `"result":"failed","kind":"forbidden","error":"no"`,
		},
		"not found": {
			&port.ResponseError{Kind: port.ErrNotFound, Message: "Resource not found."},
			"firefly api: not found: Resource not found.",
			`"result":"failed","kind":"not-found","error":"Resource not found."`,
		},
		"rejected with fields": {
			&port.ResponseError{
				Kind: port.ErrRejected, Message: "invalid",
				Fields: map[string][]string{"name": {"taken", "a <b>"}, "iban": {"wrong"}},
			},
			"firefly api: rejected: invalid\n  iban: wrong\n  name: taken\n  name: a <b>",
			`"result":"failed","kind":"rejected","error":"invalid","fields":{"iban":["wrong"],"name":["taken","a <b>"]}`,
		},
		"rejected without a message": {
			&port.ResponseError{Kind: port.ErrRejected},
			"firefly api: rejected", `"result":"failed","kind":"rejected","error":"rejected"`,
		},
		"redirected": {
			&port.ResponseError{Kind: port.ErrRedirected},
			"firefly api: redirected; check FIREFLY_URL (for example http against https)",
			`"result":"failed","kind":"redirected","error":"redirected"`,
		},
		"server error": {
			&port.ResponseError{Kind: port.ErrServer},
			"firefly api: server error", `"result":"failed","kind":"server","error":"server error"`,
		},
		"unexpected": {
			&port.ResponseError{Kind: port.ErrUnexpected, Message: "slow down"},
			"firefly api: unexpected response: slow down",
			`"result":"failed","kind":"unexpected","error":"slow down"`,
		},
		"unexpected format": {
			&port.ResponseError{Kind: port.ErrUnexpected, UnexpectedFormat: true},
			"firefly api: unexpected response: the server answered in a format this command does not return " +
				"(for example a web page); check FIREFLY_URL",
			`"result":"failed","kind":"unexpected","error":"the server answered in a format this command does not ` +
				`return (for example a web page); check FIREFLY_URL"`,
		},
		"transport": {
			&port.TransportError{Cause: errBroken},
			"transport: broken", `"result":"unknown","kind":"transport","error":"broken"`,
		},
		"any other": {errBroken, "broken", `"result":"failed","kind":"unexpected","error":"broken"`},
		"transport of a lookup": {
			fmt.Errorf("%w: %w", port.ErrNotSent, &port.TransportError{Cause: errBroken}),
			"request not sent, a lookup failed: transport: broken",
			`"result":"failed","kind":"transport","error":"request not sent, a lookup failed: broken"`,
		},
		"unauthorized in a lookup": {
			fmt.Errorf("%w: %w", port.ErrNotSent, &port.ResponseError{Kind: port.ErrUnauthorized, Message: "no"}),
			"firefly api: request not sent, a lookup failed: unauthorized: no",
			`"result":"failed","kind":"unauthorized","error":"request not sent, a lookup failed: no"`,
		},
		"an unusable answer to a lookup": {
			fmt.Errorf("%w: %w", port.ErrNotSent, port.ErrAnswer),
			"request not sent, a lookup failed: unusable answer",
			`"result":"failed","kind":"unexpected","error":"request not sent, a lookup failed: unusable answer"`,
		},
	} {
		s.Run(name, func() {
			s.api.respond = func(int, string) (port.FireflyResult, error) { return port.FireflyResult{}, in.err }

			err := s.run("", list())
			s.Require().ErrorIs(err, in.err)
			s.Require().NotErrorIs(err, apperror.ErrUsage)
			s.Require().NotErrorIs(err, apperror.ErrConfig)
			s.Require().EqualError(err, in.stderr)
			s.Empty(s.out.String())

			s.Require().Error(s.run("{}", batch("list")))
			s.Equal(`{"input":"-","line":1,`+in.line+"}\n", s.out.String())
		})
	}
}

// TestIgnoredID covers the errors that only a request can find. They are about a flag, but are no usage errors.
func (s *FireflySuite) TestIgnoredID() {
	ignored := &port.InvalidRequestError{Param: "accounts[]", Reason: "no account"}
	for _, tc := range []struct {
		err  error
		line string
	}{
		{ignored, `"result":"invalid","kind":"invalid-request"`},
		{errors.Join(port.ErrNotFound, ignored), `"result":"failed","kind":"not-found"`},
	} {
		s.api.respond = func(int, string) (port.FireflyResult, error) { return port.FireflyResult{}, tc.err }

		err := s.run("", list())
		s.Require().EqualError(err, "invalid request: accounts list: --accounts: no account")
		s.Require().NotErrorIs(err, apperror.ErrUsage)

		s.out.Reset()
		s.Require().Error(s.run("{}", batch("list")))
		s.Equal(`{"input":"-","line":1,`+tc.line+`,"error":"query accounts[]: no account"}`+"\n", s.out.String())
	}
}

// TestRefusedAfterLookup covers the refusals that are about the body, and what they advise.
func (s *FireflySuite) TestRefusedAfterLookup() {
	parts := []string{"3", "4"}
	for _, tc := range []struct {
		err  error
		want string
	}{
		{
			&domain.LossError{Loss: port.Loss{Kind: port.LossSplit, IDs: parts}},
			"the update leaves out the split 3, 4, which Firefly III can delete; send every split with its " +
				"transaction_journal_id, or delete one with 'ff3 transaction-journals delete <id>'",
		},
		{
			&domain.LossError{Loss: port.Loss{Kind: port.LossRecurring, IDs: parts}},
			"the update leaves out the recurring transaction 3, 4, which Firefly III can delete; send every " +
				"transaction with its id, or, to delete some, nothing but the id of each of the others",
		},
		{
			&domain.LossError{Loss: port.Loss{Kind: port.LossRole}},
			"the update leaves out the role, which Firefly III can delete; no update can give it back, so send the " +
				"role that the user has",
		},
		{
			&domain.LossError{Loss: port.Loss{Kind: port.LossLocation}},
			"the update leaves out the location, which Firefly III can delete; send latitude, longitude and " +
				"zoom_level, or null in them to delete it",
		},
		{&port.InvalidRequestError{Reason: "transactions[0]: no"}, "transactions[0]: no"},
	} {
		s.reset()
		s.api.respond = func(int, string) (port.FireflyResult, error) { return port.FireflyResult{}, tc.err }

		err := s.run("{}", store())
		s.Require().EqualError(err, "invalid request: accounts store: "+tc.want)
		s.Require().NotErrorIs(err, apperror.ErrUsage)

		s.out.Reset()
		s.Require().Error(s.run(`{"body":{}}`, batch("store")))
		s.Equal(`{"input":"-","line":1,"result":"invalid","kind":"invalid-request","error":"`+tc.want+`"}`+"\n",
			s.out.String())
	}
}

// TestOtherEntry covers an argument that the server takes for another entry.
func (s *FireflySuite) TestOtherEntry() {
	s.api.respond = func(int, string) (port.FireflyResult, error) {
		return port.FireflyResult{}, fmt.Errorf("%w: %w", port.ErrNotFound,
			&port.InvalidRequestError{Arg: "id", Reason: "it is another one"})
	}

	err := s.run("", cli.Invocation{Group: "accounts", Verb: "delete", Args: []string{"7x"}})
	s.Require().EqualError(err, "invalid request: accounts delete: <id>: it is another one")

	s.Require().Error(s.run(`{"path":{"id":"7x"}}`, batch("delete")))
	s.JSONEq(`{"input":"-","line":1,"result":"failed","kind":"not-found","error":"path id: it is another one"}`,
		s.out.String())
}

// TestUnauthenticatedHint covers the hint of a 401 that Firefly III gives to a wrong token and to some unknown ids.
func (s *FireflySuite) TestUnauthenticatedHint() {
	unauthenticated := func(int, string) (port.FireflyResult, error) {
		return port.FireflyResult{}, &port.ResponseError{
			Kind: port.ErrUnauthorized, Message: "Unauthenticated.", Unauthenticated: true,
		}
	}

	s.Run("a command with an argument names it", func() {
		s.api.respond = unauthenticated

		err := s.run("", cli.Invocation{Group: "accounts", Verb: "delete", Args: []string{"7"}})

		s.Require().EqualError(err,
			"firefly api: unauthorized: Unauthenticated.; check the access token, or <id> if the access token is right")
	})

	s.Run("a command without an argument names only the token", func() {
		s.api.respond = unauthenticated

		s.Require().EqualError(s.run("", list()),
			"firefly api: unauthorized: Unauthenticated.; check the access token")
	})

	s.Run("a batch line has no hint", func() {
		s.api.respond = unauthenticated

		s.Require().EqualError(s.run(`{"path":{"id":"7"}}`, batch("delete")), errBatch)
		s.Equal([]string{
			`{"input":"-","line":1,"result":"failed","kind":"unauthorized","error":"Unauthenticated."}`,
		}, s.lines())
	})
}

const (
	errBatch       = "batch failed: at least one line is not ok, see the output"
	errInterrupted = "batch interrupted: the remaining input was not read"
)

func (s *FireflySuite) TestBatch() {
	s.Run("each line is checked and then sent", func() {
		s.files = map[string]string{"a": `{"body":{"a": 1}}` + "\n" + `{"body":{"bad":1}}` + "\n\n" + `{"body":{"c":1}}`}

		err := s.run("", batch("store", "a"))

		s.Require().EqualError(err, errBatch)
		s.Equal([]string{
			`validate {"a": 1}`, `call {"a": 1}`, `validate {"bad":1}`, `validate {"c":1}`, `call {"c":1}`,
		}, s.api.calls)
		s.Equal([]string{
			`{"input":"a","line":1,"result":"ok","kind":"json","body":{"n":1}}`,
			`{"input":"a","line":2,"result":"invalid","kind":"invalid-request","error":"unknown fields: bad"}`,
			`{"input":"a","line":4,"result":"ok","kind":"json","body":{"n":2}}`,
		}, s.lines())
		s.Equal(2, s.api.closed)
	})

	s.Run("a line that the server refuses fails the run and does not stop it", func() {
		s.api.respond = func(n int, _ string) (port.FireflyResult, error) {
			if n == 1 {
				return port.FireflyResult{}, &port.ResponseError{Kind: port.ErrNotFound, Message: "Resource not found."}
			}

			return s.api.result(port.ResultJSON, strings.NewReader(`{"n":2}`)), nil
		}

		err := s.run(`{"body":{"a":1}}`+"\n"+`{"body":{"b":1}}`, batch("store"))

		s.Require().EqualError(err, errBatch)
		s.Equal([]string{`validate {"a":1}`, `call {"a":1}`, `validate {"b":1}`, `call {"b":1}`}, s.api.calls)
		s.Equal([]string{
			`{"input":"-","line":1,"result":"failed","kind":"not-found","error":"Resource not found."}`,
			`{"input":"-","line":2,"result":"ok","kind":"json","body":{"n":2}}`,
		}, s.lines())
	})

	s.Run("an unreadable line is neither checked nor sent", func() {
		stdin := `{"body":{"a":"\ud800"}}` + "\n" + `{"query":{"q":"\ud800"},"body":{}}` + "\n" + `{"body":{"b":1}}`

		s.Require().EqualError(s.run(stdin, batch("store")), errBatch)

		s.Equal([]string{`validate {"b":1}`, `call {"b":1}`}, s.api.calls)
		s.Contains(s.lines()[0], `"result":"invalid","kind":"invalid-request","error":"invalid JSON: unpaired surrogate`)
	})

	s.Run("the values come from the line, with numbers as written", func() {
		s.Require().NoError(s.run(`{"path":{"id":1e3}}`, batch("delete")))
		s.Equal([]string{"1e3"}, s.api.last.Args)

		s.Require().NoError(s.run(`{"query":{"page":1.0,"accounts[]":["a",true,3]}}`, batch("list")))
		s.Equal(map[string][]string{"page": {"1.0"}, "accounts[]": {"a", "true", "3"}}, s.api.last.Query)
	})

	s.Run("no input is a success", func() {
		s.Require().NoError(s.run("", batch("list")))
		s.Empty(s.out.String())
	})
}

func (s *FireflySuite) TestBatchEnvelope() {
	for name, in := range map[string]struct{ line, want string }{
		"no JSON":              {`x`, "invalid JSON: invalid character 'x' looking for beginning of value"},
		"no object":            {`[]`, "expected object, got array"},
		"null":                 {`null`, "expected object, got null"},
		"two values":           {`{} {}`, "more than one JSON value"},
		"garbage after it":     {`{} x`, "more than one JSON value"},
		"no object, garbage":   {`[] x`, "expected object, got array"},
		"cut off":              {`{"path":`, "invalid JSON: unexpected EOF"},
		"unknown keys":         {`{"z":1,"a":1}`, "unknown envelope keys a, z"},
		"duplicate key":        {`{"body":1,"path":{"id":1},"body":2}`, "duplicate envelope key body"},
		"duplicate keys":       {`{"query":{},"path":{},"query":{},"path":{}}`, "duplicate envelope keys path, query"},
		"duplicate path value": {`{"path":{"id":1,"\u0069d":2}}`, "duplicate path parameter id"},
		"duplicate query value": {
			`{"path":{"id":1},"query":{"page":1,"page":[],"a":1}}`, "duplicate query parameter page",
		},
		"path is no object":    {`{"path":[1]}`, "path: expected object, got array"},
		"query is null":        {`{"query":null}`, "query: expected object, got null"},
		"missing path value":   {`{}`, "missing path parameter id"},
		"unknown path value":   {`{"path":{"id":1,"x":1}}`, "unknown path parameter x"},
		"path value is a list": {`{"path":{"id":["1"]}}`, "path id: expected string, number or boolean"},
		"path value is null":   {`{"path":{"id":null}}`, "path id: expected string, number or boolean"},
		"query item is object": {`{"path":{"id":1},"query":{"q":[{}]}}`, "query q: expected string, number or boolean"},
		"path is not UTF-8": {
			"{\"path\":{\"id\":\"\xfc\"}}",
			"invalid JSON: not valid UTF-8; save the input as UTF-8 without a byte order mark",
		},
		"query is not UTF-8": {
			"{\"path\":{\"id\":1},\"query\":{\"q\":\"\xfc\"}}",
			"invalid JSON: not valid UTF-8; save the input as UTF-8 without a byte order mark",
		},
		"path has half a pair":  {`{"path":{"id":"\ud800"}}`, `invalid JSON: unpaired surrogate \\ud800`},
		"query has half a pair": {`{"query":{"q":["\udc00"]}}`, `invalid JSON: unpaired surrogate \\udc00`},
		"value fails a check":   {`{"path":{"id":"x"}}`, "path id: no id"},
	} {
		s.Run(name, func() {
			s.Require().EqualError(s.run(in.line, batch("delete")), errBatch)

			s.Equal(`{"input":"-","line":1,"result":"invalid","kind":"invalid-request","error":"`+in.want+"\"}\n",
				s.out.String())
			s.NotContains(strings.Join(s.api.calls, " "), "call")
		})
	}
}

func (s *FireflySuite) TestBatchLimits() {
	s.Run("a line over 10 MiB is reported and skipped to its end", func() {
		s.Require().EqualError(s.run(strings.Repeat("x", 10*mebibyte+1)+"\n{}\n", batch("list")), errBatch)

		s.Equal([]string{
			`{"input":"-","line":1,"result":"invalid","kind":"invalid-request","error":"line longer than 10 MiB"}`,
			`{"input":"-","line":2,"result":"ok","kind":"json","body":{"n":1}}`,
		}, s.lines())
	})

	s.Run("a line of 10 MiB passes", func() {
		s.Require().NoError(s.run("{}"+strings.Repeat(" ", 10*mebibyte-2)+"\r\n", batch("list")))
	})
}

func (s *FireflySuite) TestBatchResults() {
	for name, in := range map[string]struct {
		kind port.ResultKind
		body io.Reader
		want string
		ok   bool
	}{
		"JSON is compacted": {
			port.ResultJSON, strings.NewReader("{\n  \"a\": \"<b>\"\n}\n"), `"ok","kind":"json","body":{"a":"<b>"}`, true,
		},
		"text":  {port.ResultBinary, strings.NewReader("a=1&b"), `"ok","kind":"binary","body":"a=1&b"`, true},
		"empty": {port.ResultEmpty, strings.NewReader(""), `"ok","kind":"empty","body":null`, true},
		"no JSON after all": {
			port.ResultJSON, strings.NewReader("<html>"),
			`"ok","kind":"json","body":null,"error":"response body is not valid JSON, not shown"`, false,
		},
		"JSON over 64 MiB": {
			port.ResultJSON, io.LimitReader(zeros{}, 64*mebibyte+1),
			`"ok","kind":"json","body":null,"error":"response body larger than 64 MiB, not shown"`, false,
		},
		"text over 10 MiB": {
			port.ResultBinary, io.LimitReader(zeros{}, 10*mebibyte+1),
			`"ok","kind":"binary","body":null,"error":"response body larger than 10 MiB, not shown"`, false,
		},
		"broken off": {
			port.ResultJSON,
			brokenReader{&port.TransportError{Cause: errBroken}},
			`"unknown","kind":"transport","error":"broken"`, false,
		},
	} {
		s.Run(name, func() {
			s.api.respond = func(int, string) (port.FireflyResult, error) { return s.api.result(in.kind, in.body), nil }

			err := s.run("{}", batch("list"))

			s.Equal(`{"input":"-","line":1,"result":`+in.want+"}\n", s.out.String())
			s.Equal(1, s.api.closed)
			if in.ok {
				s.Require().NoError(err)
			} else {
				s.Require().EqualError(err, errBatch)
			}
		})
	}

	s.Run("a failed close does not change the line", func() {
		s.api.respond = func(int, string) (port.FireflyResult, error) {
			return port.FireflyResult{
				Kind: port.ResultJSON, Body: closer{strings.NewReader("1"), func() error { return errBroken }},
			}, nil
		}

		s.Require().NoError(s.run("{}", batch("list")))
	})
}

func (s *FireflySuite) TestBatchStops() {
	s.Run("cancellation reports the line in flight and reads no further", func() {
		ctx, cancel := context.WithCancel(s.T().Context())
		s.api.respond = func(int, string) (port.FireflyResult, error) {
			cancel()

			return port.FireflyResult{}, &port.TransportError{Cause: context.Canceled}
		}

		err := s.runIO(ctx, s.streams("{}\n{}\n{}\n"), batch("list"))

		s.Require().EqualError(err, errInterrupted)
		s.Equal([]string{
			`{"input":"-","line":1,"result":"unknown","kind":"transport","error":"context canceled"}`,
		}, s.lines())
	})

	s.Run("cancellation while the next line is awaited fails the run, although the input then ends", func() {
		ctx, cancel := context.WithCancel(s.T().Context())
		streams := s.streams("")
		streams.In = io.MultiReader(strings.NewReader("{}\n"), endReader(cancel))

		err := s.runIO(ctx, streams, batch("list"))

		s.Require().EqualError(err, errInterrupted)
		s.Require().NotErrorIs(err, apperror.ErrUsage)
		s.Equal([]string{`{"input":"-","line":1,"result":"ok","kind":"json","body":{"n":1}}`}, s.lines())
	})

	s.Run("cancellation before the next line sends it no more", func() {
		ctx, cancel := context.WithCancel(s.T().Context())
		streams := s.streams("")
		streams.In = io.MultiReader(strings.NewReader("{}\n"), endReader(cancel), strings.NewReader("{}\n"))

		s.Require().EqualError(s.runIO(ctx, streams, batch("list")), errInterrupted)
		s.Equal([]string{"validate", "call"}, s.api.calls)
	})

	s.Run("a failed write stops the run", func() {
		streams := s.streams("{}\n{}\n")
		streams.Out = brokenWriter{}

		s.Require().EqualError(s.runIO(s.T().Context(), streams, batch("list")), "write output: broken")
		s.Equal([]string{"validate", "call"}, s.api.calls)
	})

	s.Run("an input that breaks off stops the run", func() {
		streams := s.streams("")
		streams.In = io.MultiReader(strings.NewReader("{}\n"), brokenReader{errBroken})

		s.Require().ErrorIs(s.runIO(s.T().Context(), streams, batch("list")), errBroken)
		s.Contains(s.out.String(), `"line":1,"result":"ok"`)
	})

	s.Run("a missing file stops the run", func() {
		s.Require().ErrorIs(s.run("", batch("list", "missing")), os.ErrNotExist)
	})
}

func TestFirefly(t *testing.T) {
	suite.Run(t, new(FireflySuite))
}
