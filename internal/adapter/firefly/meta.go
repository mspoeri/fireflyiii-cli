package firefly

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// operationMeta adds what the adapter derives from the generated description of an operation.
type operationMeta client.OperationMeta

// accept lists the content types of the operation, all JSON types first. application/json is always among them, for the
// error answers: unless JSON comes first, Firefly III answers an error with a redirect to an HTML page.
func (m *operationMeta) accept() string {
	var jsonTypes, others []string
	for _, contentType := range m.Responses {
		if isJSON(contentType) {
			jsonTypes = append(jsonTypes, contentType)
		} else {
			others = append(others, contentType)
		}
	}
	if !slices.Contains(jsonTypes, typeJSON) {
		jsonTypes = append(jsonTypes, typeJSON)
	}

	return strings.Join(slices.Concat(jsonTypes, others), ", ")
}

func (m *operationMeta) contentType() string {
	if m.bodyKind() == port.BodyBinary {
		return typeBinary
	}

	return typeJSON
}

func (m *operationMeta) bodyKind() port.BodyKind {
	switch {
	case m.Body == "":
		return port.BodyNone
	case isJSON(m.Body):
		return port.BodyJSON
	default:
		return port.BodyBinary
	}
}

// resultKinds returns the kinds of the 2xx answers, without duplicates; an operation that declares no content answers
// with nothing.
func (m *operationMeta) resultKinds() []port.ResultKind {
	var kinds []port.ResultKind
	for _, contentType := range m.Responses {
		if kind := resultKind(contentType); !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}
	if len(kinds) == 0 {
		return []port.ResultKind{port.ResultEmpty}
	}

	return kinds
}

// declares tells whether the operation declares answers of the type of contentType.
func (m *operationMeta) declares(contentType string) bool {
	return slices.Contains(m.Responses, mediaType(contentType))
}

// transportError names the operation instead of the URL, which net/http puts into its errors: the URL can hold a
// password or, for the cron operation, a token.
func (m *operationMeta) transportError(err error) error {
	if urlErr, ok := errors.AsType[*url.Error](err); ok {
		err = urlErr.Err
	}

	return &port.TransportError{Cause: fmt.Errorf("%s %s: %w", strings.ToLower(m.Method), m.Path, err)}
}

// oneLine puts a description of the spec on one line.
func oneLine(text string) string {
	return strings.ReplaceAll(strings.TrimSpace(text), "\n", " ")
}
