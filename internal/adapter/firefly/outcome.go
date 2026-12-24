package firefly

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	// maxErrorBody is the part of an error answer that is read for its message.
	maxErrorBody = 1 << 20
	// maxUntypedBody limits an answer without a content type, which is held in memory to find out whether it is JSON. It
	// is not below the limit of the caller for JSON, which reports a longer answer as too large.
	maxUntypedBody = 64 << 20
)

// unauthenticated is the message of Firefly III for a failed authentication. Other messages with the same status are
// about rights.
const unauthenticated = "Unauthenticated."

// outcome maps an answer to a result of the port or to a [*port.ResponseError]. body is the body of resp; it stays
// open behind a result and is closed with an error.
func (a *API) outcome(
	ctx context.Context, meta *operationMeta, resp *http.Response, body io.ReadCloser,
) (port.FireflyResult, error) {
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		defer a.close(ctx, body)
		data, err := io.ReadAll(io.LimitReader(body, maxErrorBody))
		if err != nil {
			// The status alone gives the kind, so a broken body does not hide it.
			a.logger.DebugContext(ctx, "read error answer", slog.Any("error", err))
		}

		return port.FireflyResult{}, responseError(resp.StatusCode, data)
	}

	// An empty answer is told from others by its first byte, because a chunked answer declares no length.
	buffered := bufio.NewReader(body)
	_, err := buffered.Peek(1)
	switch {
	case errors.Is(err, io.EOF):
		a.close(ctx, body)

		return port.FireflyResult{Kind: port.ResultEmpty, Body: http.NoBody}, nil
	case err != nil:
		a.close(ctx, body)

		return port.FireflyResult{}, meta.transportError(err)
	default:
		return a.content(ctx, meta, resp.Header.Get("Content-Type"),
			&resultBody{Closer: body, reader: buffered, meta: meta})
	}
}

// content returns the result for an answer that is not empty. An answer that is neither JSON nor of a type the
// operation declares comes from another server, such as a login page in front of Firefly III, and is an error.
func (a *API) content(
	ctx context.Context, meta *operationMeta, contentType string, body *resultBody,
) (port.FireflyResult, error) {
	switch {
	case isJSON(contentType):
		return port.FireflyResult{Kind: port.ResultJSON, Body: body}, nil
	case meta.declares(contentType):
		return port.FireflyResult{Kind: port.ResultBinary, Body: body}, nil
	case contentType == "":
		data, err := io.ReadAll(io.LimitReader(body.reader, maxUntypedBody+1))
		if err != nil {
			a.close(ctx, body)

			return port.FireflyResult{}, meta.transportError(err)
		}
		if len(data) > maxUntypedBody || json.Valid(data) {
			body.reader = bufio.NewReader(io.MultiReader(bytes.NewReader(data), body.reader))

			return port.FireflyResult{Kind: port.ResultJSON, Body: body}, nil
		}
	default: // refused below
	}
	a.close(ctx, body)
	// Not the content type itself: it is text of the server, which can hold a token, here even in lower case.
	a.logger.DebugContext(ctx, "unexpected format of the answer",
		slog.Bool("html", mediaType(contentType) == "text/html"))

	return port.FireflyResult{}, &port.ResponseError{Kind: port.ErrUnexpected, UnexpectedFormat: true}
}

func resultKind(contentType string) port.ResultKind {
	if isJSON(contentType) {
		return port.ResultJSON
	}

	return port.ResultBinary
}

// resultBody reads through the buffer and closes the answer behind it.
type resultBody struct {
	io.Closer

	reader *bufio.Reader
	meta   *operationMeta
}

func (b *resultBody) Read(p []byte) (int, error) {
	n, err := b.reader.Read(p)
	switch {
	case err == nil:
		return n, nil
	case errors.Is(err, io.EOF):
		return n, io.EOF
	default:
		return n, b.meta.transportError(err)
	}
}

// isJSON tells whether a content type is JSON, with or without a vendor prefix such as application/vnd.api+json.
func isJSON(contentType string) bool {
	name := mediaType(contentType)

	return name == typeJSON || strings.HasSuffix(name, "+json")
}

// mediaType returns the content type in lower case and without parameters, or an empty string if it is not valid.
// Invalid parameters are ignored, because they do not change the format.
func mediaType(contentType string) string {
	name, _, err := mime.ParseMediaType(contentType)
	if err != nil && !errors.Is(err, mime.ErrInvalidMediaParameter) {
		return ""
	}

	return name
}

func statusKind(status int) error {
	switch {
	case status >= http.StatusInternalServerError:
		return port.ErrServer
	case status < http.StatusBadRequest:
		return port.ErrRedirected
	}
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return port.ErrRejected
	case http.StatusUnauthorized:
		return port.ErrUnauthorized
	case http.StatusForbidden:
		return port.ErrForbidden
	case http.StatusNotFound:
		return port.ErrNotFound
	default:
		return port.ErrUnexpected
	}
}

// responseError reads the message and, for a rejection, the field messages of an error answer of Laravel. Anything
// else, such as an HTML page, gives neither.
func responseError(status int, data []byte) *port.ResponseError {
	respErr := &port.ResponseError{Kind: statusKind(status)}
	var answer struct {
		Message json.RawMessage `json:"message"`
		Errors  json.RawMessage `json:"errors"`
	}
	if json.Unmarshal(data, &answer) != nil {
		return respErr
	}
	var message string
	if json.Unmarshal(answer.Message, &message) == nil {
		respErr.Message = message
		// Decided here, because the redaction of a very short token can change the message.
		respErr.Unauthenticated = errors.Is(respErr.Kind, port.ErrUnauthorized) && message == unauthenticated
	}
	var fields map[string][]string
	if errors.Is(respErr.Kind, port.ErrRejected) && json.Unmarshal(answer.Errors, &fields) == nil && len(fields) > 0 {
		respErr.Fields = fields
	}

	return respErr
}
