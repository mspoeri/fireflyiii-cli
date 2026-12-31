// Package firefly calls the API of Firefly III: it implements port.FireflyAPI on top of the generated client in package
// client.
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
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	typeJSON   = "application/json"
	typeBinary = "application/octet-stream"
)

var errIdle = errors.New("no data within the timeout")

// Options are the settings of the API.
type Options struct {
	// URL is the address of Firefly III as in the browser; requests go to <URL>/api/v1/...
	URL string
	// Token is a personal access token. It is sent to URL only and appears in no log line and no error.
	Token string
	// Timeout limits, each on its own, connecting, the TLS handshake, the wait for an answer and every pause while the
	// answer is read. Zero means no limit. Sending a body has no limit.
	Timeout time.Duration
	// anonymous leaves the token out of the requests. Only [Tester.Probe] sets it.
	anonymous bool
}

// API calls Firefly III over HTTP. It implements [port.FireflyAPI].
type API struct {
	logger *slog.Logger
	opts   Options
	http   *http.Client
	table  map[string]func() client.Binding
}

// New returns the API for the given settings. It cannot fail: [API.Check] reports unusable settings, so commands that
// need no Firefly III work without them.
func New(logger *slog.Logger, opts Options) *API {
	return newAPI(logger, opts, newTransport(opts.Timeout), client.Bindings())
}

func newAPI(
	logger *slog.Logger, opts Options, transport http.RoundTripper, table map[string]func() client.Binding,
) *API {
	if !opts.anonymous {
		transport = &authorized{token: opts.Token, send: transport.RoundTrip}
	}

	return &API{
		logger: logger,
		opts:   opts,
		http: &http.Client{
			Transport: transport,
			// A redirect is an answer, not a detour: following it could send the token to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		table: table,
	}
}

// authorized is the transport that adds the access token to every request. That includes a request after a redirect, so
// the client must not follow any: the token would go to another host. See CheckRedirect in newAPI.
type authorized struct {
	token string
	// send is the RoundTrip of the real transport. It is no [http.RoundTripper], because the linter wants an error of an
	// interface to be wrapped. That would add words to the message that the user sees.
	send func(*http.Request) (*http.Response, error)
}

// RoundTrip is [http.RoundTripper.RoundTrip]. It sends a copy, because it must not change req.
func (t *authorized) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+t.token)

	return t.send(req)
}

func newTransport(timeout time.Duration) *http.Transport {
	return &http.Transport{
		DialContext:           (&net.Dialer{Timeout: timeout}).DialContext,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		ForceAttemptHTTP2:     true,
	}
}

// Operations is [port.OperationAPI.Operations].
func (*API) Operations() []port.FireflyOperation { return Operations() }

// Operations returns the operations of the API, sorted by ID. They are the same for every setting, so they are known
// before there is an [API].
func Operations() []port.FireflyOperation {
	table := client.Bindings()
	operations := make([]port.FireflyOperation, 0, len(table))
	for _, id := range slices.Sorted(maps.Keys(table)) {
		b := binding(table[id]())
		operations = append(operations, describe(&b))
	}

	return operations
}

// Check reports missing or unusable settings.
func (a *API) Check() error {
	if err := checkSettings(&a.opts); err != nil {
		return fmt.Errorf("%w: %w", port.ErrNotConfigured, err)
	}

	return nil
}

// checkSettings returns the first finding.
func checkSettings(opts *Options) error {
	switch {
	case opts.Token == "" && !opts.anonymous:
		return port.ErrTokenEmpty
	case opts.URL == "":
		return port.ErrURLEmpty
	case strings.ContainsFunc(opts.Token, func(r rune) bool { return r < ' ' || r > '~' }):
		return port.ErrTokenInvalid
	case opts.Timeout < 0:
		return port.ErrTimeoutNegative
	default:
		return checkURL(opts.URL)
	}
}

// checkURL checks the address of Firefly III. The errors do not repeat it, because it can hold a password.
func checkURL(raw string) error {
	address, err := url.Parse(raw)
	if err != nil || (address.Scheme != "http" && address.Scheme != "https") || address.Host == "" {
		return port.ErrURLInvalid
	}

	// The path of the API is appended to the URL and would become a part of its query or fragment.
	if strings.ContainsAny(raw, "?#") {
		return port.ErrURLQuery
	}

	return nil
}

// Validate checks the request as [API.Call] does, but sends nothing.
func (a *API) Validate(req port.FireflyRequest) error {
	_, _, err := a.prepare(req)

	return err
}

// Call checks the request and sends it. The body of the result keeps the request alive until it is closed.
func (a *API) Call(ctx context.Context, req port.FireflyRequest) (port.FireflyResult, error) {
	return a.send(ctx, req, true)
}

// send does the work of [API.Call]. first is false for the further requests of a list and for a lookup: only the first
// request of a call warns and looks something up, so an empty list can have an answer without that request.
func (a *API) send(ctx context.Context, req port.FireflyRequest, first bool) (port.FireflyResult, error) {
	if err := a.Check(); err != nil {
		return port.FireflyResult{}, err
	}
	b, body, err := a.prepare(req)
	if err != nil {
		return port.FireflyResult{}, err
	}

	empty := false
	if first {
		a.warnSearch(ctx, req.OperationID, req.Query)
		empty, err = a.checkStored(ctx, b.meta(), req)
	}
	switch {
	case err != nil:
		return port.FireflyResult{}, err
	case empty:
		return port.FireflyResult{Kind: port.ResultJSON, Body: io.NopCloser(strings.NewReader(emptyPage))}, nil
	}
	secrets := newRedactor(a.opts.Token, b.meta(), req.Args)
	ctx, cancel := context.WithCancelCause(ctx)
	started := time.Now()
	resp, err := b.Call(ctx, a.client(b.meta()), b.meta().contentType(), body)
	if err != nil {
		cancel(nil)

		return port.FireflyResult{}, b.meta().transportError(secrets.transport(err))
	}
	// The path is logged as in the spec, because its values can be secrets, like the token of the cron operation.
	a.logger.DebugContext(ctx, "firefly api call", slog.String("method", b.Meta.Method),
		slog.String("path", b.Meta.Path), slog.Int("status", resp.StatusCode),
		slog.Duration("duration", time.Since(started)))

	result, err := a.outcome(ctx, b.meta(), resp, &idleBody{
		body: resp.Body, timeout: a.opts.Timeout, cancel: cancel,
		cause:  func() error { return context.Cause(ctx) },
		redact: secrets.transport,
	})
	if respErr, ok := errors.AsType[*port.ResponseError](err); ok {
		secrets.response(respErr)
	}

	return result, err
}

// prepare binds and checks the request. It returns the typed values and the body to send, which is nil without one.
func (a *API) prepare(req port.FireflyRequest) (binding, io.Reader, error) {
	create, ok := a.table[req.OperationID]
	if !ok {
		return binding{}, nil, fmt.Errorf("%w: %s", port.ErrUnknownOperation, req.OperationID)
	}
	b := binding(create())
	if err := b.bindPath(req.Args); err != nil {
		return binding{}, nil, err
	}
	if err := b.bindQuery(req.Query); err != nil {
		return binding{}, nil, err
	}
	switch b.meta().bodyKind() {
	case port.BodyJSON:
		if err := b.checkJSON(req.JSON); err != nil {
			return binding{}, nil, err
		}

		// The original bytes: encoding the typed value again would drop an explicit null.
		return b, bytes.NewReader(req.JSON), nil
	case port.BodyBinary:
		// Only the reading side is passed on: net/http would close a file that belongs to the caller.
		return b, struct{ io.Reader }{req.Upload}, nil
	default:
		if req.JSON != nil || req.Upload != nil {
			return binding{}, nil, &port.InvalidRequestError{Reason: "the operation takes no body"}
		}

		return b, nil, nil
	}
}

// client returns the generated client. Its server URL ends in a slash, as [client.NewClient] would make it.
func (a *API) client(meta *operationMeta) *client.Client {
	return &client.Client{
		Server:         strings.TrimRight(a.opts.URL, "/") + "/api/",
		Client:         a.http,
		RequestEditors: []client.RequestEditorFn{headers(meta)},
	}
}

// headers sets the headers that depend on the operation. Firefly III answers a POST without a Content-Type with 415,
// even if the operation has no body.
func headers(meta *operationMeta) client.RequestEditorFn {
	return func(_ context.Context, req *http.Request) error {
		req.Header.Set("Accept", meta.accept())
		if req.Method == http.MethodPost || req.Method == http.MethodPut {
			req.Header.Set("Content-Type", meta.contentType())
		}

		return nil
	}
}

func (a *API) close(ctx context.Context, body io.Closer) {
	if err := body.Close(); err != nil {
		a.logger.DebugContext(ctx, "close answer", slog.Any("error", err))
	}
}

// idleBody reads the body of an answer. A pause longer than the timeout cancels the request, and closing the body
// ends it. Its errors are redacted here, because they reach the log as well as the caller.
type idleBody struct {
	body    io.ReadCloser
	timeout time.Duration
	cancel  context.CancelCauseFunc
	cause   func() error
	redact  func(error) error
}

func (b *idleBody) Read(p []byte) (int, error) {
	if b.timeout > 0 {
		timer := time.AfterFunc(b.timeout, func() { b.cancel(errIdle) })
		defer timer.Stop()
	}
	n, err := b.body.Read(p)
	switch {
	case err == nil:
		return n, nil
	case errors.Is(err, io.EOF):
		return n, io.EOF
	}
	if errors.Is(b.cause(), errIdle) {
		return n, errIdle
	}

	return n, fmt.Errorf("read answer: %w", b.redact(err))
}

func (b *idleBody) Close() error {
	defer b.cancel(nil)
	if err := b.body.Close(); err != nil {
		return fmt.Errorf("close answer: %w", b.redact(err))
	}

	return nil
}

// describe returns the port's view of an operation.
func describe(b *binding) port.FireflyOperation {
	operation := port.FireflyOperation{
		ID:       b.Meta.ID,
		Resource: strings.Split(b.Meta.Path, "/")[2], // "/v1/<resource>/..."
		Summary:  oneLine(b.Meta.Summary),
		Changes:  b.meta().changes(),
		Paged:    b.meta().paged(),
		Body:     b.meta().bodyKind(),
		Results:  b.meta().resultKinds(),
	}
	for i, arg := range b.Meta.Args {
		operation.Args = append(operation.Args, port.FireflyArg{
			Name: arg.Name, Usage: oneLine(arg.Usage), Mask: argMask(arg.Name),
			Example: argExample(arg, valueKind(reflect.TypeOf(b.Path[i]).Elem()), operation.Changes),
		})
	}
	for _, param := range b.Meta.Query {
		elem, list := elemType(b.paramField(param.Name).Type())
		operation.Params = append(operation.Params, port.FireflyParam{
			Name: param.Name, Kind: valueKind(elem), List: list, Required: param.Required,
			Usage: b.meta().paramUsage(param), Enum: param.Enum,
			Example: paramExample(param, valueKind(elem), operation.Changes),
		})
	}
	keepExampleParams(operation.Params)
	if b.Body != nil {
		operation.BodyFields, operation.BodyRequired = bodyFields(b), b.Meta.BodyRequired
		operation.BodyExample = bodyExample(&b.Meta)
	}

	return operation
}
