package firefly

import (
	"bufio"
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

// maxErrorBody is the part of an error answer that is read for its message.
const maxErrorBody = 1 << 20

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
		return port.FireflyResult{
			Kind: resultKind(resp.Header.Get("Content-Type")),
			Body: &resultBody{Closer: body, reader: buffered, meta: meta},
		}, nil
	}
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
	mediaType, _, err := mime.ParseMediaType(contentType)

	return err == nil && (mediaType == "application/json" || strings.HasSuffix(mediaType, "+json"))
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
