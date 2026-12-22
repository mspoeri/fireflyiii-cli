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

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

type OutcomeSuite struct {
	suite.Suite
}

func text(body string) io.ReadCloser { return io.NopCloser(strings.NewReader(body)) }

// call runs an operation that is answered with status, contentType and body.
func (s *OutcomeSuite) call(status int, contentType string, body io.ReadCloser) (port.FireflyResult, error) {
	s.T().Helper()
	transport := roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {contentType}}, Body: body}, nil
	})
	api := newAPI(slog.New(slog.DiscardHandler), Options{URL: testURL, Token: testToken}, transport, sampleBindings())

	return api.Call(s.T().Context(), port.FireflyRequest{OperationID: "deleteAccount", Args: []string{"1"}})
}

func (s *OutcomeSuite) TestSuccess() {
	for name, in := range map[string]struct {
		status      int
		contentType string
		body        string
		want        port.ResultKind
	}{
		"JSON":                         {http.StatusOK, "application/json; charset=utf-8", `{"a":1}`, port.ResultJSON},
		"JSON with a vendor type":      {http.StatusCreated, "application/vnd.api+json", `{}`, port.ResultJSON},
		"form-encoded text":            {http.StatusOK, "application/x-www-form-urlencoded", "a=1", port.ResultBinary},
		"bytes":                        {http.StatusOK, "application/octet-stream", "\x00\x01", port.ResultBinary},
		"text without a content type":  {http.StatusOK, "", "x", port.ResultBinary},
		"no content":                   {http.StatusNoContent, "", "", port.ResultEmpty},
		"200 without a body":           {http.StatusOK, "text/html", "", port.ResultEmpty},
		"200 with JSON type, no bytes": {http.StatusOK, "application/json", "", port.ResultEmpty},
	} {
		s.Run(name, func() {
			result, err := s.call(in.status, in.contentType, text(in.body))
			s.Require().NoError(err)

			data, err := io.ReadAll(result.Body)
			s.Require().NoError(err)
			s.Require().NoError(result.Body.Close())
			s.Equal(in.want, result.Kind)
			s.Equal(in.body, string(data))
		})
	}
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
