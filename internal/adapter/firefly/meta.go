package firefly

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// The operations that act although they are GET requests: one runs the jobs of Firefly III, the other sends a message.
const (
	cronOperation             = "getCron"
	testNotificationOperation = "testNotification"
)

// opListTransaction is the ID of the operation that needs a type, see [operationMeta.queryDefault].
const opListTransaction = "listTransaction"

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

// changes tells whether the operation changes something in Firefly III or makes it act.
func (m *operationMeta) changes() bool {
	return m.Method != http.MethodGet || m.ID == cronOperation || m.ID == testNotificationOperation
}

// paged tells whether the operation answers with one page of a list. Some operations have the parameters of a page but
// answer with one entry.
func (m *operationMeta) paged() bool {
	return m.List && slices.ContainsFunc(m.Query, func(q client.QueryMeta) bool { return q.Name == "page" })
}

// queryDefault returns the value that is sent for a query parameter that the request leaves out, or an empty string if
// nothing is sent. Without a type, Firefly III 6.7.25 answers the list of transactions with an empty list (issue
// 13595). The fix that is not released yet returns every type, also opening balances. The type default is withdrawals,
// deposits and transfers, which 6.7.23 returned without a type.
func (m *operationMeta) queryDefault(param string) string {
	if m.ID == opListTransaction && param == "type" {
		return "default"
	}

	return ""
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

// transportError names the operation in an error that [redactor.transport] has redacted.
func (m *operationMeta) transportError(err error) error {
	return &port.TransportError{Cause: fmt.Errorf("%s %s: %w", strings.ToLower(m.Method), m.Path, err)}
}

// oneLine puts a description of the spec on one line.
func oneLine(text string) string {
	return strings.ReplaceAll(strings.TrimSpace(text), "\n", " ")
}
