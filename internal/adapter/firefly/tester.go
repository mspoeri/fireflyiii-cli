package firefly

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// maxVersion is more than any version of Firefly III has, such as "6.7.23" or "develop/2026-01-31".
const maxVersion = 100

// aboutOperation returns the version. Every token has the right to it.
const aboutOperation = "getAbout"

// Tester sends requests to an address that the user has just typed. It implements [port.ConnectionTester].
type Tester struct {
	logger  *slog.Logger
	timeout time.Duration
	// transport and table are the same for every address.
	transport http.RoundTripper
	table     map[string]func() client.Binding
}

// NewTester returns a Tester whose requests have the limit of [Options.Timeout].
func NewTester(logger *slog.Logger, timeout time.Duration) *Tester {
	return &Tester{logger: logger, timeout: timeout, transport: newTransport(timeout), table: client.Bindings()}
}

// Check is [port.ConnectionTester.Check]. It has the same findings as [API.Check].
func (t *Tester) Check(address, token string) error {
	return t.api(Options{URL: address, Token: token}).Check()
}

// Probe is [port.ConnectionTester.Probe]. Only an answer with the message of Firefly III for a missing login passes. So
// a login page, or a server that answers everybody, never gets a token. A server that imitates the message passes.
func (t *Tester) Probe(ctx context.Context, address string) error {
	api := t.api(Options{URL: address, anonymous: true})
	result, err := api.Call(ctx, port.FireflyRequest{OperationID: aboutOperation})
	if respErr, ok := errors.AsType[*port.ResponseError](err); ok && respErr.Unauthenticated {
		return nil
	}
	if err != nil {
		return err
	}
	api.close(ctx, result.Body)

	return notFirefly()
}

// Version is [port.ConnectionTester.Version].
func (t *Tester) Version(ctx context.Context, address, token string) (string, error) {
	api := t.api(Options{URL: address, Token: token})
	result, err := api.Call(ctx, port.FireflyRequest{OperationID: aboutOperation})
	if err != nil {
		return "", err
	}
	answer, err := readAnswer(result)
	if err != nil {
		return "", fmt.Errorf("read the version: %w", err)
	}
	data, _ := answer.object(keyData)
	version, ok := data.text("version")
	// The version is shown in a terminal, which would obey control characters.
	if !ok || version == "" || len(version) > maxVersion ||
		strings.ContainsFunc(version, func(r rune) bool { return r < ' ' || r > '~' }) {
		return "", notFirefly()
	}

	return version, nil
}

// api returns the API at an address. opts needs no timeout.
func (t *Tester) api(opts Options) *API {
	opts.Timeout = t.timeout

	return newAPI(t.logger, opts, t.transport, t.table)
}

// notFirefly returns the error for an answer without a failure that Firefly III does not give.
func notFirefly() error { return &port.ResponseError{Kind: port.ErrUnexpected, UnexpectedFormat: true} }
