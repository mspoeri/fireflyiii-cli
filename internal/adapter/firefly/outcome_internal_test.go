//go:build unit

package firefly

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

type OutcomeSuite struct {
	suite.Suite
}

func text(body string) io.ReadCloser { return io.NopCloser(strings.NewReader(body)) }

// The sample operations that declare no answer, a JSON answer, a binary answer, and JSON or form-encoded text.
const (
	declaresNothing = "deleteAccount"
	declaresJSON    = "getCron"
	declaresBytes   = "downloadAttachment"
	declaresForm    = "getConfiguration"

	typeForm = "application/x-www-form-urlencoded"
)

// call runs an operation that declares no answer and is answered with status, contentType and body.
func (s *OutcomeSuite) call(status int, contentType string, body io.ReadCloser) (port.FireflyResult, error) {
	s.T().Helper()

	return s.callOperation(declaresNothing, status, contentType, body)
}

func (s *OutcomeSuite) callOperation(
	id string, status int, contentType string, body io.ReadCloser,
) (port.FireflyResult, error) {
	s.T().Helper()
	transport := roundTrip(func(*http.Request) (*http.Response, error) {
		header := http.Header{}
		if contentType != "" {
			header.Set("Content-Type", contentType)
		}

		return &http.Response{StatusCode: status, Header: header, Body: body}, nil
	})
	table := client.Bindings()
	table[declaresForm] = func() client.Binding {
		b := client.Bindings()[declaresJSON]()
		b.Meta.Responses = []string{typeJSON, typeForm}

		return b
	}
	api := newAPI(slog.New(slog.DiscardHandler), Options{URL: testURL, Token: testToken}, transport, table)

	return api.Call(s.T().Context(), port.FireflyRequest{OperationID: id, Args: []string{"1"}})
}

func (s *OutcomeSuite) TestSuccess() {
	for name, in := range map[string]struct {
		operation   string
		contentType string
		body        string
		want        port.ResultKind
	}{
		"JSON":                        {declaresJSON, "application/json; charset=utf-8", `{"a":1}`, port.ResultJSON},
		"JSON with a vendor type":     {declaresJSON, "application/vnd.api+json", `{}`, port.ResultJSON},
		"JSON without a content type": {declaresJSON, "", " {\"a\":1}\n", port.ResultJSON},
		"JSON that is not declared":   {declaresNothing, "application/json", `{}`, port.ResultJSON},
		"JSON instead of bytes":       {declaresBytes, "application/json", `{}`, port.ResultJSON},
		"form-encoded text":           {declaresForm, typeForm, "a=1", port.ResultBinary},
		"bytes":                       {declaresBytes, "application/octet-stream", "\x00\x01", port.ResultBinary},
		"bytes in another spelling":   {declaresBytes, "Application/Octet-Stream; x=1", "\x00", port.ResultBinary},
		"bytes, broken parameter":     {declaresBytes, "application/octet-stream; =", "\x00", port.ResultBinary},
		"JSON for bytes, no type":     {declaresBytes, "", "{}", port.ResultJSON},
		"nothing":                     {declaresNothing, "", "", port.ResultEmpty},
		"nothing, typed as a page":    {declaresJSON, "text/html", "", port.ResultEmpty},
		"nothing, typed as JSON":      {declaresJSON, "application/json", "", port.ResultEmpty},
	} {
		s.Run(name, func() {
			result, err := s.callOperation(in.operation, http.StatusOK, in.contentType, text(in.body))
			s.Require().NoError(err)

			data, err := io.ReadAll(result.Body)
			s.Require().NoError(err)
			s.Require().NoError(result.Body.Close())
			s.Equal(in.want, result.Kind)
			s.Equal(in.body, string(data))
		})
	}
}

func (s *OutcomeSuite) TestUnexpectedFormat() {
	for name, in := range map[string]struct {
		operation   string
		contentType string
		body        string
	}{
		"a page instead of JSON":         {declaresJSON, "text/html; charset=UTF-8", "<html>"},
		"a page instead of nothing":      {declaresNothing, "text/html", "<html>"},
		"a page without a content type":  {declaresJSON, "", "<html>"},
		"JSON with something after it":   {declaresJSON, "", "{} x"},
		"JSON text with another type":    {declaresJSON, "text/html", "{}"},
		"JSON text with a broken type":   {declaresJSON, "json/", "{}"},
		"a page instead of a download":   {declaresBytes, "text/html", "<html>"},
		"a download without a type":      {declaresBytes, "", "\x00"},
		"a page instead of form text":    {declaresForm, "text/html", "<html>"},
		"form-encoded text for JSON":     {declaresJSON, typeForm, "a=1"},
		"space only, no content type":    {declaresNothing, "", "\n"},
		"bytes for an undeclared answer": {declaresNothing, typeBinary, "\x00"},
	} {
		s.Run(name, func() {
			body := &closeRecorder{Reader: strings.NewReader(in.body)}

			result, err := s.callOperation(in.operation, http.StatusOK, in.contentType, body)

			s.Require().ErrorIs(err, port.ErrUnexpected)
			respErr, ok := errors.AsType[*port.ResponseError](err)
			s.Require().True(ok)
			s.Equal(&port.ResponseError{Kind: port.ErrUnexpected, UnexpectedFormat: true}, respErr)
			s.Empty(result)
			s.True(body.closed)
		})
	}

	s.Run("an answer without a content type that breaks off is a transport error", func() {
		body := &closeRecorder{Reader: io.MultiReader(strings.NewReader("{"), failingReader{})}

		_, err := s.callOperation(declaresJSON, http.StatusOK, "", body)

		s.Require().ErrorIs(err, port.ErrTransport)
		s.Require().ErrorIs(err, errRead)
		s.True(body.closed)
	})
}

func (s *OutcomeSuite) TestFailure() {
	fields := map[string][]string{"name": {"taken", "too short"}, "iban": {"wrong"}}
	laravel := `{"message":"Given data invalid.","errors":{"name":["taken","too short"],"iban":["wrong"]}}`
	for name, in := range map[string]struct {
		status  int
		body    string
		kind    error
		message string
		fields  map[string][]string
	}{
		"redirect": {http.StatusMovedPermanently, "<html>", port.ErrRedirected, "", nil},
		"rejected with fields": {
			http.StatusUnprocessableEntity, laravel, port.ErrRejected, "Given data invalid.", fields,
		},
		"rejected without fields": {http.StatusUnprocessableEntity, `{"message":"no"}`, port.ErrRejected, "no", nil},
		"rejected with an array":  {http.StatusUnprocessableEntity, `[]`, port.ErrRejected, "", nil},
		"rejected with other errors": {
			http.StatusBadRequest, `{"message":"no","errors":"x"}`, port.ErrRejected, "no", nil,
		},
		"unauthorized": {
			http.StatusUnauthorized, `{"message":"Unauthenticated."}`, port.ErrUnauthorized, "Unauthenticated.", nil,
		},
		"unauthorized for a lack of rights": {
			http.StatusUnauthorized, `{"message":"This action is unauthorized."}`, port.ErrUnauthorized,
			"This action is unauthorized.", nil,
		},
		"forbidden with the text of a failed authentication": {
			http.StatusForbidden, `{"message":"Unauthenticated."}`, port.ErrForbidden, "Unauthenticated.", nil,
		},
		"forbidden": {http.StatusForbidden, `{"message":""}`, port.ErrForbidden, "", nil},
		"not found": {
			http.StatusNotFound, `{"message":"Resource not found."}`, port.ErrNotFound, "Resource not found.", nil,
		},
		"not found, message no string": {http.StatusNotFound, `{"message":{"a":1}}`, port.ErrNotFound, "", nil},
		"server error in HTML":         {http.StatusInternalServerError, "<html>secret</html>", port.ErrServer, "", nil},
		"server error keeps no fields": {http.StatusBadGateway, laravel, port.ErrServer, "Given data invalid.", nil},
		"any other status is unexpected": {
			http.StatusTooManyRequests, `{"message":"slow down"}`, port.ErrUnexpected, "slow down", nil,
		},
	} {
		s.Run(name, func() {
			_, err := s.call(in.status, "", text(in.body))

			s.Require().ErrorIs(err, in.kind)
			respErr, ok := errors.AsType[*port.ResponseError](err)
			s.Require().True(ok)
			s.Equal(in.message, respErr.Message)
			s.Equal(in.fields, respErr.Fields)
			s.Equal(name == "unauthorized", respErr.Unauthenticated)
			s.False(respErr.UnexpectedFormat)
		})
	}
}

// TestLongAnswerWithoutType leaves the report of an answer over the limit to the caller, which has the message for it.
func (s *OutcomeSuite) TestLongAnswerWithoutType() {
	for name, size := range map[string]int{"at the limit": maxUntypedBody, "over the limit": maxUntypedBody + 10} {
		s.Run(name, func() {
			result, err := s.callOperation(declaresJSON, http.StatusOK, "", text("["+strings.Repeat(" ", size-2)+"]"))
			s.Require().NoError(err)

			length, err := io.Copy(io.Discard, result.Body)
			s.Require().NoError(err)
			s.Require().NoError(result.Body.Close())
			s.Equal(port.ResultJSON, result.Kind)
			s.Equal(int64(size), length)
		})
	}
}

// brokenBody fails while it is read and while it is closed.
type brokenBody struct{ io.Reader }

func (brokenBody) Close() error { return errRead }

func (s *OutcomeSuite) TestBrokenAnswers() {
	s.Run("an error answer over the limit keeps its kind", func() {
		_, err := s.call(http.StatusNotFound, "", text(`{"message":"`+strings.Repeat("x", maxErrorBody)+`"}`))

		s.Require().EqualError(err, "not found")
	})

	s.Run("an error answer that breaks off keeps its kind", func() {
		_, err := s.call(http.StatusNotFound, "", brokenBody{failingReader{}})

		s.Require().EqualError(err, "not found")
	})

	s.Run("a result reports a failed close", func() {
		result, err := s.call(http.StatusOK, typeJSON, brokenBody{strings.NewReader("{}")})
		s.Require().NoError(err)

		s.Require().ErrorIs(result.Body.Close(), errRead)
	})
}

func (s *OutcomeSuite) TestAccept() {
	for name, in := range map[string]struct {
		responses []string
		want      string
	}{
		"JSON for the error answers":   {nil, "application/json"},
		"no duplicate":                 {[]string{"application/json"}, "application/json"},
		"vendor type":                  {[]string{"application/vnd.api+json"}, "application/vnd.api+json, application/json"},
		"JSON before bytes":            {[]string{typeBinary}, "application/json, application/octet-stream"},
		"every JSON type before bytes": {[]string{"text/csv", "a/b+json"}, "a/b+json, application/json, text/csv"},
	} {
		s.Run(name, func() {
			s.Equal(in.want, (&operationMeta{Responses: in.responses}).accept())
		})
	}
}

func TestOutcome(t *testing.T) {
	suite.Run(t, new(OutcomeSuite))
}
