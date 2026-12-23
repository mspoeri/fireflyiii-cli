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

	// cronTokenArg is the only path argument of the API that is a secret.
	cronTokenArg = "cliToken"
	cronMask     = "[cron token]"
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

func newTransport(timeout time.Duration) *http.Transport {
	return &http.Transport{
		DialContext:           (&net.Dialer{Timeout: timeout}).DialContext,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		ForceAttemptHTTP2:     true,
	}
}

// Operations returns the available operations, sorted by ID.
func (a *API) Operations() []port.FireflyOperation {
	operations := make([]port.FireflyOperation, 0, len(a.table))
	for _, id := range slices.Sorted(maps.Keys(a.table)) {
		b := binding(a.table[id]())
		operations = append(operations, describe(&b))
	}

	return operations
}

// Check reports missing or unusable settings.
func (a *API) Check() error {
	switch {
	case a.opts.Token == "":
		return fmt.Errorf("%w: token is empty; set FIREFLY_TOKEN or --token", port.ErrNotConfigured)
	case a.opts.URL == "":
		return fmt.Errorf("%w: url is empty; set FIREFLY_URL or --url", port.ErrNotConfigured)
	case strings.ContainsFunc(a.opts.Token, func(r rune) bool { return r < ' ' || r > '~' }):
		return fmt.Errorf("%w: token contains a line break or another invalid character", port.ErrNotConfigured)
	case a.opts.Timeout < 0:
		return fmt.Errorf("%w: timeout is negative; set FIREFLY_TIMEOUT or --timeout (0 for no limit)",
			port.ErrNotConfigured)
	default:
		return checkURL(a.opts.URL)
	}
}

// checkURL checks the address of Firefly III. The errors do not repeat it, because it can hold a password.
func checkURL(raw string) error {
	address, err := url.Parse(raw)
	if err != nil || (address.Scheme != "http" && address.Scheme != "https") || address.Host == "" {
		return fmt.Errorf("%w: url is not an http or https URL; set FIREFLY_URL or --url", port.ErrNotConfigured)
	}

	// The path of the API is appended to the URL and would become a part of its query or fragment.
	if strings.ContainsAny(raw, "?#") {
		return fmt.Errorf("%w: url contains a query or a fragment; set FIREFLY_URL or --url without it",
			port.ErrNotConfigured)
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
	if err := a.Check(); err != nil {
		return port.FireflyResult{}, err
	}
	b, body, err := a.prepare(req)
	if err != nil {
		return port.FireflyResult{}, err
	}

	ctx, cancel := context.WithCancelCause(ctx)
	started := time.Now()
	resp, err := b.Call(ctx, a.client(b.meta()), b.meta().contentType(), body)
	if err != nil {
		cancel(nil)

		return port.FireflyResult{}, b.meta().transportError(err)
	}
	// The path is logged as in the spec, because its values can be secrets, like the token of the cron operation.
	a.logger.DebugContext(ctx, "firefly api call", slog.String("method", b.Meta.Method),
		slog.String("path", b.Meta.Path), slog.Int("status", resp.StatusCode),
		slog.Duration("duration", time.Since(started)))

	result, err := a.outcome(ctx, b.meta(), resp, &idleBody{
		body: resp.Body, timeout: a.opts.Timeout, cancel: cancel,
		cause: func() error { return context.Cause(ctx) },
	})
	if respErr, ok := errors.AsType[*port.ResponseError](err); ok {
		a.redact(respErr, b.meta(), req.Args)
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
		body, err := readBody(req.Body, reflect.TypeOf(b.Body).Elem())

		return b, body, err
	case port.BodyBinary:
		// Only the reading side is passed on: net/http would close a file that belongs to the caller.
		return b, struct{ io.Reader }{req.Body}, nil
	default:
		if req.Body != nil {
			return binding{}, nil, &port.InvalidRequestError{Reason: "the operation takes no body"}
		}

		return b, nil, nil
	}
}

// readBody reads and checks a JSON body. It returns the original bytes: encoding the typed value again would drop an
// explicit null.
func readBody(r io.Reader, t reflect.Type) (io.Reader, error) {
	if r == nil {
		r = http.NoBody
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}
	if err := checkBody(data, t); err != nil {
		return nil, err
	}

	return bytes.NewReader(data), nil
}

// client returns the generated client. Its server URL ends in a slash, as [client.NewClient] would make it.
func (a *API) client(meta *operationMeta) *client.Client {
	return &client.Client{
		Server:         strings.TrimRight(a.opts.URL, "/") + "/api/",
		Client:         a.http,
		RequestEditors: []client.RequestEditorFn{a.headers(meta)},
	}
}

// headers sets the headers of every request. Firefly III answers a POST without a Content-Type with 415, even if the
// operation has no body.
func (a *API) headers(meta *operationMeta) client.RequestEditorFn {
	return func(_ context.Context, req *http.Request) error {
		req.Header.Set("Authorization", "Bearer "+a.opts.Token)
		req.Header.Set("Accept", meta.accept())
		if req.Method == http.MethodPost || req.Method == http.MethodPut {
			req.Header.Set("Content-Type", meta.contentType())
		}

		return nil
	}
}

// redact removes the access token and the cron token from the texts of an error answer, in case a server or proxy
// echoes the request. It works on the decoded texts, because JSON can write the same token in several ways.
func (a *API) redact(respErr *port.ResponseError, meta *operationMeta, args []string) {
	masks := map[string]string{a.opts.Token: "[token]"}
	for i, arg := range meta.Args {
		if arg.Name == cronTokenArg {
			masks[args[i]], masks[url.PathEscape(args[i])] = cronMask, cronMask
		}
	}
	// The longest first: a secret that starts with another one must not keep its rest.
	secrets := slices.SortedFunc(maps.Keys(masks), func(x, y string) int { return len(y) - len(x) })
	pairs := make([]string, 0, 2*len(secrets))
	for _, secret := range secrets {
		pairs = append(pairs, secret, masks[secret])
	}
	replacer := strings.NewReplacer(pairs...)

	respErr.Message = replacer.Replace(respErr.Message)
	if respErr.Fields == nil {
		return
	}
	fields := make(map[string][]string, len(respErr.Fields))
	for name, messages := range respErr.Fields {
		redacted := make([]string, 0, len(messages))
		for _, message := range messages {
			redacted = append(redacted, replacer.Replace(message))
		}
		fields[replacer.Replace(name)] = redacted
	}
	respErr.Fields = fields
}

func (a *API) close(ctx context.Context, body io.Closer) {
	if err := body.Close(); err != nil {
		a.logger.DebugContext(ctx, "close answer", slog.Any("error", err))
	}
}

// idleBody reads the body of an answer. A pause longer than the timeout cancels the request, and closing the body
// ends it.
type idleBody struct {
	body    io.ReadCloser
	timeout time.Duration
	cancel  context.CancelCauseFunc
	cause   func() error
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

	return n, fmt.Errorf("read answer: %w", err)
}

func (b *idleBody) Close() error {
	defer b.cancel(nil)
	if err := b.body.Close(); err != nil {
		return fmt.Errorf("close answer: %w", err)
	}

	return nil
}

// describe returns the port's view of an operation.
func describe(b *binding) port.FireflyOperation {
	operation := port.FireflyOperation{
		ID:       b.Meta.ID,
		Resource: strings.Split(b.Meta.Path, "/")[2], // "/v1/<resource>/..."
		Summary:  oneLine(b.Meta.Summary),
		Body:     b.meta().bodyKind(),
		Results:  b.meta().resultKinds(),
	}
	for _, arg := range b.Meta.Args {
		operation.Args = append(operation.Args, port.FireflyArg{Name: arg.Name, Usage: oneLine(arg.Usage)})
	}
	for _, param := range b.Meta.Query {
		elem, list := elemType(b.paramField(param.Name).Type())
		operation.Params = append(operation.Params, port.FireflyParam{
			Name: param.Name, Kind: valueKind(elem), List: list, Required: param.Required,
			Usage: oneLine(param.Usage), Enum: param.Enum,
		})
	}
	if b.Body != nil {
		t := reflect.TypeOf(b.Body).Elem()
		operation.BodyFields, operation.BodyShape = bodyFields(t), bodyShape(t)
	}

	return operation
}
