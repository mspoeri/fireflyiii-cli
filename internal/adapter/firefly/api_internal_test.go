//go:build unit

package firefly

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	testToken = "s3cret-t0ken"
	testURL   = "https://firefly.test/base"
)

// roundTrip is a transport made of a function.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// answer returns a response; the content type may be empty.
func answer(status int, contentType, body string) *http.Response {
	header := http.Header{}
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}

	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}
}

type APISuite struct {
	suite.Suite

	logs bytes.Buffer
}

func (s *APISuite) SetupTest() { s.logs.Reset() }

func (s *APISuite) SetupSubTest() { s.logs.Reset() }

// api returns an API with the sample operations and a debug log that calls transport.
func (s *APISuite) api(transport http.RoundTripper) *API {
	s.T().Helper()
	logger := slog.New(slog.NewTextHandler(&s.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	return newAPI(logger, Options{URL: testURL, Token: testToken}, transport, client.Bindings())
}

// noTransport fails the test when a request is sent.
func (s *APISuite) noTransport() http.RoundTripper {
	s.T().Helper()

	return roundTrip(func(*http.Request) (*http.Response, error) {
		s.Fail("a request was sent")

		return answer(http.StatusNoContent, "", ""), nil
	})
}

// sampleValue returns a value for a parameter that needs escaping where the type allows it.
func sampleValue(name string, t reflect.Type, enum []string) string {
	if isQueryIDList(name) {
		return "4, 2"
	}
	switch valueKind(t) {
	case port.ValueInteger:
		return "42"
	case port.ValueNumber:
		return "1.5"
	case port.ValueBoolean:
		return "true"
	default:
		if len(enum) > 0 {
			return enum[len(enum)-1]
		}

		return "2026-01-31"
	}
}

// TestEveryOperation sends one request per operation with a value for every parameter.
func (s *APISuite) TestEveryOperation() {
	table := client.Bindings()
	for _, id := range slices.Sorted(maps.Keys(table)) {
		s.Run(id, func() {
			b := binding(table[id]())
			req, wantPath, wantQuery := s.fullRequest(&b)

			var sent *http.Request
			var sentBody string
			api := s.api(roundTrip(func(r *http.Request) (*http.Response, error) {
				sent = r
				if r.Body != nil {
					data, err := io.ReadAll(r.Body)
					s.Require().NoError(err)
					sentBody = string(data)
				}

				return answer(http.StatusNoContent, "", ""), nil
			}))
			api.table = table

			s.Require().NoError(api.Validate(req))
			body := ""
			if req.Body != nil {
				body = requiredBody(&b)
				req.Body = strings.NewReader(body)
			}
			result, err := api.Call(s.T().Context(), req)

			s.Require().NoError(err)
			s.Equal(port.ResultEmpty, result.Kind)
			s.Require().NotNil(sent)
			s.Equal(b.Meta.Method, sent.Method)
			s.Equal("https", sent.URL.Scheme)
			s.Equal("firefly.test", sent.URL.Host)
			s.Equal("/base/api"+wantPath, sent.URL.EscapedPath())
			s.Equal(wantQuery, sent.URL.Query())
			s.Equal(body, sentBody)
			s.Equal("Bearer "+testToken, sent.Header.Get("Authorization"))
			s.Contains(sent.Header.Get("Accept"), typeJSON)
			s.Empty(sent.Header.Get("X-Trace-Id"))
			if sent.Method == http.MethodPost || sent.Method == http.MethodPut {
				s.Equal(b.meta().contentType(), sent.Header.Get("Content-Type"))
			}
		})
	}
}

// fullRequest returns a request with a value for every parameter of b, and the path and query it must lead to.
func (s *APISuite) fullRequest(b *binding) (port.FireflyRequest, string, url.Values) {
	s.T().Helper()
	req := port.FireflyRequest{OperationID: b.Meta.ID, Query: map[string][]string{}}
	path := b.Meta.Path
	for i, arg := range b.Meta.Args {
		value := "a b/c"
		if isPathID(arg.Name) {
			value = "42"
		}
		if _, ok := b.Path[i].(*client.Date); ok {
			value = "2026-01-31"
		}
		if checked, ok := b.Path[i].(enum); ok && !checked.Valid() {
			value = "asset"
		}
		req.Args = append(req.Args, value)
		path = strings.ReplaceAll(path, "{"+arg.Name+"}", url.PathEscape(value))
	}
	s.NotContains(path, "{")

	query := url.Values{}
	for _, param := range b.Meta.Query {
		elem, list := elemType(b.paramField(param.Name).Type())
		value := sampleValue(param.Name, elem, param.Enum)
		values := []string{value}
		if list {
			values = append(values, value)
		}
		req.Query[param.Name] = values
		if list && !param.Explode {
			values = []string{strings.Join(values, ",")}
		}
		query[param.Name] = values
	}
	if b.meta().bodyKind() != port.BodyNone {
		req.Body = strings.NewReader(requiredBody(b))
	}

	return req, path, query
}

// requiredBody returns the smallest body that the check of b accepts: every required field with null.
func requiredBody(b *binding) string {
	fields := make([]string, 0, len(b.Meta.BodyRequired))
	for _, name := range b.Meta.BodyRequired {
		fields = append(fields, fmt.Sprintf("%q:null", name))
	}

	return "{" + strings.Join(fields, ",") + "}"
}

func (s *APISuite) TestOperations() {
	operations := map[string]port.FireflyOperation{}
	all := s.api(s.noTransport()).Operations()
	for i := range all {
		operations[all[i].ID] = all[i]
	}

	s.Run("describes arguments and parameters", func() {
		s.Equal(port.FireflyOperation{
			ID: "insightExpenseAsset", Resource: "insight",
			Summary: "Insight into expenses, grouped by asset account.",
			Params: []port.FireflyParam{
				{
					Name: "start", Kind: port.ValueString, Required: true, Usage: "A date formatted YYYY-MM-DD.",
					Enum: []string{}, Example: "2026-01-01",
				},
				{
					Name: "end", Kind: port.ValueString, Required: true, Usage: "A date formatted YYYY-MM-DD.",
					Enum: []string{}, Example: "2026-01-31",
				},
				{
					Name: "accounts[]", Kind: port.ValueInteger, List: true, Enum: []string{},
					Usage: "The accounts to be included in the results. If you include ID's of asset accounts or liabilities, " +
						"only withdrawals from those asset accounts / liabilities will be included. Other account ID's will be ignored.",
				},
			},
			Body: port.BodyNone, Results: []port.ResultKind{port.ResultJSON},
		}, operations["insightExpenseAsset"])

		limit := operations["getBudgetLimit"]
		s.Equal("budgets", limit.Resource)
		s.Len(limit.Args, 2)
		s.Equal("limitId", limit.Args[1].Name)
	})

	s.Run("lists the values of an enum, also for a list", func() {
		types := operations["getAccountsAC"].Params[3]

		s.Equal("types", types.Name)
		s.True(types.List)
		s.Subset(types.Enum, []string{"all", "asset", "cash"})
	})

	s.Run("tells what changes something, also with a GET request", func() {
		for id, want := range map[string]bool{
			"updateAccount": true, "uploadAttachment": true, "deleteAccount": true, "getCron": true,
			"listAccount": false, "downloadAttachment": false,
		} {
			s.Equal(want, operations[id].Changes, id)
		}
	})

	s.Run("tells what answers with one page of a list", func() {
		for id, want := range map[string]bool{
			"listAccount": true, "insightExpenseAsset": false, "deleteAccount": false, "getCron": false,
		} {
			s.Equal(want, operations[id].Paged, id)
		}
	})

	s.Run("masks the only argument that is a secret", func() {
		s.Equal("[cron token]", operations["getCron"].Args[0].Mask)
		s.Empty(operations["deleteAccount"].Args[0].Mask)
	})

	s.Run("tells the body and result kinds", func() {
		s.Equal(port.BodyJSON, operations["updateAccount"].Body)
		s.Contains(operations["updateAccount"].BodyFields, port.FireflyField{
			Name: "liability_direction", Kind: port.ValueString, Enum: []string{"credit", "debit"},
		})
		s.Empty(operations["storeCurrencyExchangeRatesByPair"].BodyFields)
		s.Equal(port.BodyBinary, operations["uploadAttachment"].Body)
		s.Equal([]port.ResultKind{port.ResultEmpty}, operations["uploadAttachment"].Results)
		s.Equal([]port.ResultKind{port.ResultBinary}, operations["downloadAttachment"].Results)
	})
}

func (s *APISuite) TestCheck() {
	check := func(address, token string) error {
		return New(slog.New(slog.DiscardHandler), Options{URL: address, Token: token}).Check()
	}

	s.Run("accepts http and https addresses", func() {
		s.Require().NoError(check("http://firefly:8080", testToken))
		s.Require().NoError(check("https://firefly.test/base/", testToken))
	})

	s.Run("names the unusable setting and repeats no value", func() {
		for name, in := range map[string]struct {
			address, token string
			want           error
		}{
			"no token":       {testURL, "", port.ErrTokenEmpty},
			"no url":         {"", testToken, port.ErrURLEmpty},
			"neither":        {"", "", port.ErrTokenEmpty},
			"line break":     {testURL, testToken + "\n", port.ErrTokenInvalid},
			"no scheme":      {"user:pw@firefly.test", testToken, port.ErrURLInvalid},
			"other scheme":   {"ftp://u:pw@firefly.test", testToken, port.ErrURLInvalid},
			"no host":        {"http://", testToken, port.ErrURLInvalid},
			"query":          {"https://u:pw@firefly.test/base?a=b", testToken, port.ErrURLQuery},
			"empty query":    {"https://u:pw@firefly.test/base?", testToken, port.ErrURLQuery},
			"fragment":       {"https://u:pw@firefly.test/base#top", testToken, port.ErrURLQuery},
			"empty fragment": {"https://u:pw@firefly.test/#", testToken, port.ErrURLQuery},
		} {
			err := check(in.address, in.token)

			s.Require().ErrorIs(err, port.ErrNotConfigured, name)
			s.Require().ErrorIs(err, in.want, name)
			s.Require().EqualError(err, "firefly not configured: "+in.want.Error(), name)
		}
	})

	s.Run("refuses a negative timeout and takes zero as no limit", func() {
		opts := Options{URL: testURL, Token: testToken}
		s.Require().NoError(New(slog.New(slog.DiscardHandler), opts).Check())
		opts.Timeout = -time.Second

		err := New(slog.New(slog.DiscardHandler), opts).Check()

		s.Require().ErrorIs(err, port.ErrNotConfigured)
		s.Require().ErrorIs(err, port.ErrTimeoutNegative)
		s.Require().EqualError(err, "firefly not configured: timeout is negative")
	})

	s.Run("Call checks the settings itself", func() {
		_, err := New(slog.New(slog.DiscardHandler), Options{}).Call(s.T().Context(), port.FireflyRequest{})

		s.Require().ErrorIs(err, port.ErrNotConfigured)
	})
}

func (s *APISuite) TestValidate() {
	s.Run("gives the same error as Call, and neither sends anything", func() {
		api := s.api(s.noTransport())
		for name, in := range map[string]struct {
			req  port.FireflyRequest
			want string
		}{
			"path value": {
				port.FireflyRequest{OperationID: "getBudgetLimit", Args: []string{"1", "x"}},
				"invalid request: path limitId: " + reasonNoID,
			},
			"query value": {
				port.FireflyRequest{OperationID: "listAccount", Query: map[string][]string{"page": {"abc"}}},
				`invalid request: query page: invalid value "abc", expected integer`,
			},
			"unexpected body": {
				port.FireflyRequest{OperationID: "listAccount", Body: http.NoBody},
				"invalid request: the operation takes no body",
			},
			"missing body": {
				port.FireflyRequest{OperationID: "storeTransaction"}, "invalid request: not exactly one JSON value",
			},
			"unknown operation": {port.FireflyRequest{OperationID: "nope"}, "unknown operation: nope"},
			"path count": {
				port.FireflyRequest{OperationID: "deleteAccount"}, "wrong number of path values: deleteAccount takes 1, got 0",
			},
		} {
			validated := api.Validate(in.req)
			_, called := api.Call(s.T().Context(), in.req)

			s.Require().EqualError(validated, in.want, name)
			s.Require().EqualError(called, in.want, name)
		}
	})

	s.Run("reports a body that cannot be read", func() {
		err := s.api(s.noTransport()).Validate(port.FireflyRequest{
			OperationID: "storeTransaction", Body: io.MultiReader(strings.NewReader("{"), failingReader{}),
		})

		s.Require().ErrorIs(err, errRead)
	})

	s.Run("does not read an upload", func() {
		s.Require().NoError(s.api(s.noTransport()).Validate(port.FireflyRequest{
			OperationID: "uploadAttachment", Args: []string{"1"}, Body: failingReader{},
		}))
	})
}

// TestMissingFields covers a body without a required field, for the real operations and for one that requires two.
func (s *APISuite) TestMissingFields() {
	table := client.Bindings()
	table["requiresTwo"] = func() client.Binding {
		b := client.Bindings()["updateAccount"]()
		b.Meta.BodyRequired = []string{"name", "active"}

		return b
	}
	for name, in := range map[string]struct {
		id            string
		args          []string
		body, missing string
	}{
		"a user without a role":     {"updateUser", []string{"1"}, `{"blocked":true}`, "role"},
		"a user without blocked":    {"updateUser", []string{"1"}, `{"role":"demo"}`, "blocked"},
		"a preference without data": {"storePreference", nil, `{"name":"a"}`, "data"},
		"two missing fields":        {"requiresTwo", []string{"1"}, `{}`, "name, active"},
	} {
		request := func() port.FireflyRequest {
			return port.FireflyRequest{OperationID: in.id, Args: in.args, Body: strings.NewReader(in.body)}
		}
		want := "invalid request: missing fields: " + in.missing +
			"; without them Firefly III loses the current values"

		s.Run("Validate refuses "+name, func() {
			api := s.api(s.noTransport())
			api.table = table

			err := api.Validate(request())

			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Require().EqualError(err, want)
		})

		s.Run("Call refuses "+name+" and sends nothing", func() {
			api := s.api(s.noTransport())
			api.table = table

			_, err := api.Call(s.T().Context(), request())

			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Require().EqualError(err, want)
		})
	}
}

var errRead = errors.New("broken input")

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errRead }

// closeRecorder is a body that tells whether it was closed.
type closeRecorder struct {
	io.Reader

	closed bool
}

func (c *closeRecorder) Close() error {
	c.closed = true

	return nil
}

func (s *APISuite) TestUpload() {
	s.Run("sends the bytes unchanged and leaves the reader open", func() {
		content := "\x00\xff{not json}\n"
		body := &closeRecorder{Reader: strings.NewReader(content)}
		var sent []byte
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var err error
			sent, err = io.ReadAll(r.Body)
			s.NoError(err)
			w.WriteHeader(http.StatusNoContent)
		}))
		defer server.Close()
		api := s.api(http.DefaultTransport)
		api.opts.URL = server.URL + "/"

		_, err := api.Call(s.T().Context(), port.FireflyRequest{
			OperationID: "uploadAttachment", Args: []string{"1"}, Body: body,
		})

		s.Require().NoError(err)
		s.Equal(content, string(sent))
		s.False(body.closed)
	})
}

// TestToken checks that the token leaves the process in the Authorization header only.
func (s *APISuite) TestToken() {
	request := port.FireflyRequest{OperationID: "getCron", Args: []string{"cron-s3cret"}}
	secrets := []string{testToken, "cron-s3cret", "pw", "Bearer"}
	hidden := func(err error) {
		s.T().Helper()
		s.Require().Error(err)
		for _, secret := range secrets {
			s.NotContains(err.Error(), secret)
			s.NotContains(s.logs.String(), secret)
		}
	}
	withPassword := func(api *API) *API {
		api.opts.URL = "https://user:pw@firefly.test"

		return api
	}

	s.Run("not in a transport error", func() {
		_, err := withPassword(s.api(roundTrip(func(*http.Request) (*http.Response, error) {
			return nil, errRead
		}))).Call(s.T().Context(), request)

		s.Require().ErrorIs(err, port.ErrTransport)
		s.Require().EqualError(err, "transport: get /v1/cron/{cliToken}: broken input")
		hidden(err)
	})

	s.Run("not in the message and the fields of an answer that echoes the request", func() {
		// JSON may escape any character, and an echoed URL holds the escaped form of the argument.
		body := `{"message":"cron-s3cret/x, cron-s3cret\/x, cron-s3cret%2Fx, \u0073` + testToken[1:] + `",` +
			`"errors":{"cron-s3cret/x":["` + testToken + `","cron-s3cret/x"]}}`
		_, err := withPassword(s.api(roundTrip(func(*http.Request) (*http.Response, error) {
			return answer(http.StatusUnprocessableEntity, typeJSON, body), nil
		}))).Call(s.T().Context(), port.FireflyRequest{OperationID: "getCron", Args: []string{"cron-s3cret/x"}})

		s.Require().EqualError(err, "rejected: [cron token], [cron token], [cron token], [token]")
		respErr, ok := errors.AsType[*port.ResponseError](err)
		s.Require().True(ok)
		s.Equal(map[string][]string{"[cron token]": {"[token]", "[cron token]"}}, respErr.Fields)
		hidden(err)
	})

	s.Run("a very short token is replaced too and does not hide a failed authentication", func() {
		for name, in := range map[string]struct{ token, cron, want string }{
			"access token": {"e", "7", "Unauth[token]nticat[token]d."},
			"cron token":   {testToken, "t", "Unau[cron token]hen[cron token]ica[cron token]ed."},
		} {
			api := s.api(roundTrip(func(*http.Request) (*http.Response, error) {
				return answer(http.StatusUnauthorized, typeJSON, `{"message":"Unauthenticated."}`), nil
			}))
			api.opts.Token = in.token
			_, err := api.Call(s.T().Context(), port.FireflyRequest{OperationID: "getCron", Args: []string{in.cron}})

			s.Require().EqualError(err, "unauthorized: "+in.want, name)
			respErr, ok := errors.AsType[*port.ResponseError](err)
			s.Require().True(ok, name)
			s.True(respErr.Unauthenticated, name)
		}
	})

	s.Run("a secret that starts with another one is replaced as a whole", func() {
		api := s.api(roundTrip(func(*http.Request) (*http.Response, error) {
			return answer(http.StatusNotFound, typeJSON, `{"message":"no abc7, a"}`), nil
		}))
		api.opts.Token = "a"
		_, err := api.Call(s.T().Context(), port.FireflyRequest{OperationID: "getCron", Args: []string{"abc7"}})

		s.Require().EqualError(err, "not found: no [cron token], [token]")
	})

	s.Run("the value of another argument stays", func() {
		_, err := s.api(roundTrip(func(*http.Request) (*http.Response, error) {
			return answer(http.StatusNotFound, typeJSON, `{"message":"no account 42"}`), nil
		})).Call(s.T().Context(), port.FireflyRequest{OperationID: "deleteAccount", Args: []string{"42"}})

		s.Require().EqualError(err, "not found: no account 42")
	})

	s.Run("not in the log of an answer, which names the operation only", func() {
		_, err := withPassword(s.api(roundTrip(func(*http.Request) (*http.Response, error) {
			return answer(http.StatusUnauthorized, typeJSON, `{"message":"Token `+testToken+` is wrong"}`), nil
		}))).Call(s.T().Context(), request)

		s.Require().EqualError(err, "unauthorized: Token [token] is wrong")
		s.Contains(s.logs.String(), "method=GET path=/v1/cron/{cliToken} status=401")
		hidden(err)
	})

	s.Run("not sent to the target of a redirect", func() {
		calls := 0
		_, err := withPassword(s.api(roundTrip(func(*http.Request) (*http.Response, error) {
			calls++
			resp := answer(http.StatusFound, "text/html", "moved")
			resp.Header.Set("Location", "https://elsewhere.test/?token="+testToken)

			return resp, nil
		}))).Call(s.T().Context(), request)

		s.Require().ErrorIs(err, port.ErrRedirected)
		s.Require().EqualError(err, "redirected")
		s.Equal(1, calls)
		s.NotContains(s.logs.String(), "elsewhere")
		hidden(err)
	})
}

// TestBinaryError answers like Firefly III, which redirects an error to an HTML page unless JSON is the first type of
// the Accept header.
func (s *APISuite) TestBinaryError() {
	s.Run("a download gets the error as JSON, not as a redirect", func() {
		_, err := s.api(roundTrip(func(r *http.Request) (*http.Response, error) {
			if !strings.HasPrefix(r.Header.Get("Accept"), typeJSON) {
				return answer(http.StatusFound, "text/html", "moved"), nil
			}

			return answer(http.StatusUnprocessableEntity, typeJSON, `{"message":"bad value"}`), nil
		})).Call(s.T().Context(), port.FireflyRequest{OperationID: "downloadAttachment", Args: []string{"1"}})

		s.Require().ErrorIs(err, port.ErrRejected)
		s.Require().EqualError(err, "rejected: bad value")
	})
}

func (s *APISuite) TestUnexpectedFormatIsLogged() {
	const token = "S3cret-T0ken"
	for contentType, html := range map[string]string{
		"text/html; charset=UTF-8": "html=true\n",
		"x/" + token:               "html=false\n",
		"text/html; x=" + token:    "html=true\n",
	} {
		s.Run(contentType, func() {
			api := s.api(roundTrip(func(*http.Request) (*http.Response, error) {
				return answer(http.StatusOK, contentType, "<html>"+token+"</html>"), nil
			}))
			api.opts.Token = token
			_, err := api.Call(s.T().Context(), port.FireflyRequest{OperationID: "downloadAttachment", Args: []string{"1"}})

			s.Require().EqualError(err, "unexpected response")
			s.Contains(s.logs.String(), "status=200")
			s.Contains(s.logs.String(), html)
			s.NotContains(strings.ToLower(s.logs.String()), strings.ToLower(token))
		})
	}
}

func (s *APISuite) TestStreaming() {
	s.Run("the request stays alive until the body is closed", func() {
		var sent *http.Request
		result, err := s.api(roundTrip(func(r *http.Request) (*http.Response, error) {
			sent = r

			return answer(http.StatusOK, "application/octet-stream", "bytes"), nil
		})).Call(s.T().Context(), port.FireflyRequest{OperationID: "downloadAttachment", Args: []string{"1"}})
		s.Require().NoError(err)

		s.Require().NoError(sent.Context().Err())
		data, err := io.ReadAll(result.Body)
		s.Require().NoError(err)
		s.Equal("bytes", string(data))
		s.Require().NoError(sent.Context().Err())
		s.Require().NoError(result.Body.Close())
		s.Require().ErrorIs(sent.Context().Err(), context.Canceled)
	})

	// stall answers with the first bytes at once and the rest after release.
	stall := func(first string) (*API, func()) {
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", typeBinary)
			_, err := io.WriteString(w, first)
			s.NoError(err)
			s.NoError(http.NewResponseController(w).Flush())
			<-release
		}))
		api := New(slog.New(slog.DiscardHandler), Options{URL: server.URL, Token: testToken, Timeout: 50 * time.Millisecond})
		api.table = client.Bindings()

		return api, func() {
			close(release)
			server.Close()
		}
	}
	download := port.FireflyRequest{OperationID: "downloadAttachment", Args: []string{"1"}}

	s.Run("a stalled answer fails after the timeout", func() {
		api, done := stall("first")
		defer done()
		result, err := api.Call(s.T().Context(), download)
		s.Require().NoError(err)

		data, err := io.ReadAll(result.Body)

		s.Equal("first", string(data))
		s.Require().ErrorIs(err, port.ErrTransport)
		s.Require().EqualError(err, "transport: get /v1/attachments/{id}/download: no data within the timeout")
		s.Require().NoError(result.Body.Close())
	})

	s.Run("an answer that stalls before its first byte fails the call", func() {
		api, done := stall("")
		defer done()

		_, err := api.Call(s.T().Context(), download)

		s.Require().ErrorIs(err, errIdle)
	})

	s.Run("a cancelled context is reported as such", func() {
		api, done := stall("first")
		defer done()
		api.opts.Timeout = 0
		ctx, cancel := context.WithCancel(s.T().Context())
		result, err := api.Call(ctx, download)
		s.Require().NoError(err)
		cancel()

		_, err = io.ReadAll(result.Body)

		s.Require().ErrorIs(err, port.ErrTransport)
		s.Require().ErrorIs(err, context.Canceled)
		s.Require().NoError(result.Body.Close())
	})
}

// TestTimeLimits checks the limits of a connection. Those of an answer are part of TestStreaming.
func (s *APISuite) TestTimeLimits() {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	connect := func(timeout time.Duration) error {
		conn, err := newTransport(timeout).DialContext(s.T().Context(), "tcp", server.Listener.Addr().String())
		if err != nil {
			return fmt.Errorf("connect: %w", err)
		}
		s.Require().NoError(conn.Close())

		return nil
	}

	s.Run("connecting", func() {
		// The limit is over before the connection starts, so the test does not depend on the speed of the network.
		netErr, ok := errors.AsType[net.Error](connect(time.Nanosecond))
		s.Require().True(ok)
		s.True(netErr.Timeout())
		s.Require().NoError(connect(0), "no limit")
	})

	s.Run("the TLS handshake and the wait for an answer", func() {
		transport := newTransport(time.Minute)

		s.Equal(time.Minute, transport.TLSHandshakeTimeout)
		s.Equal(time.Minute, transport.ResponseHeaderTimeout)
	})
}

func TestAPI(t *testing.T) {
	suite.Run(t, new(APISuite))
}
