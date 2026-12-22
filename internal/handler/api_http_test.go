//go:build unit

package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/handler"
	"github.com/mspoeri/fireflyiii-cli/internal/handler/api"
)

// mux registers the routes of a handler factory on a fresh mux.
func mux(t *testing.T, register func(*http.ServeMux), err error) *http.ServeMux {
	t.Helper()
	if err != nil {
		t.Fatalf("create routes: %v", err)
	}
	m := http.NewServeMux()
	register(m)

	return m
}

// greetingMux returns a mux with the routes of the example handler and the given logger.
func greetingMux(t *testing.T, logger *slog.Logger) *http.ServeMux {
	t.Helper()
	register, err := handler.NewGreetingHTTP(logger)

	return mux(t, register, err)
}

func silentGreetingMux(t *testing.T) *http.ServeMux {
	t.Helper()

	return greetingMux(t, slog.New(slog.DiscardHandler))
}

func get(t *testing.T, h http.Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, http.NoBody))

	return rec
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) api.Error {
	t.Helper()
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("content type %q, want application/json", got)
	}
	var body api.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", rec.Body.String(), err)
	}

	return body
}

type APIHTTPSuite struct {
	suite.Suite
}

func (s *APIHTTPSuite) TestInvalidRequestsAreRejectedByTheSpec() {
	invalid := map[string]string{
		"starts with a digit": "1ada",
		"contains a dot":      "a.b",
		"contains a space":    "ada%20lovelace",
		"too long":            strings.Repeat("a", 33),
		"markup":              "%3Cscript%3E",
	}
	for name, path := range invalid {
		s.Run(name, func() {
			rec := get(s.T(), silentGreetingMux(s.T()), "/v1/greetings/"+path)

			s.Equal(http.StatusBadRequest, rec.Code)
			body := decodeError(s.T(), rec)
			s.Equal("invalid_request", body.Code)
			s.Equal(`parameter "name" in path is invalid`, body.Message, "short message without schema or input")
		})
	}
}

func (s *APIHTTPSuite) TestValidationErrorIsLoggedInFull() {
	s.Run("the log holds the validator error and the response does not", func() {
		var logs strings.Builder
		logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

		rec := get(s.T(), greetingMux(s.T(), logger), "/v1/greetings/1ada")

		s.Equal(http.StatusBadRequest, rec.Code)
		s.NotContains(rec.Body.String(), "1ada")
		s.NotContains(rec.Body.String(), "regular expression")
		s.Contains(logs.String(), "request validation failed")
		s.Contains(logs.String(), "1ada")
	})
}

func (s *APIHTTPSuite) TestHead() {
	s.Run("HEAD behaves like GET without a body", func() {
		server := httptest.NewServer(silentGreetingMux(s.T()))
		s.T().Cleanup(server.Close)

		req, err := http.NewRequestWithContext(s.T().Context(), http.MethodHead, server.URL+"/v1/greetings/Ada", http.NoBody)
		s.Require().NoError(err)
		resp, err := http.DefaultClient.Do(req)
		s.Require().NoError(err)
		body, readErr := io.ReadAll(resp.Body)
		s.Require().NoError(readErr)
		s.Require().NoError(resp.Body.Close())

		s.Equal(http.StatusOK, resp.StatusCode)
		s.Equal("application/json", resp.Header.Get("Content-Type"))
		s.Empty(body)
	})

	s.Run("HEAD with an invalid name is rejected like GET", func() {
		rec := httptest.NewRecorder()

		silentGreetingMux(s.T()).ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/v1/greetings/1ada", http.NoBody))

		s.Equal(http.StatusBadRequest, rec.Code)
	})
}

func (s *APIHTTPSuite) TestRoutingOutsideTheSpec() {
	s.Run("unknown path", func() {
		s.Equal(http.StatusNotFound, get(s.T(), silentGreetingMux(s.T()), "/v1/other").Code)
	})

	s.Run("method not in the spec", func() {
		rec := httptest.NewRecorder()

		silentGreetingMux(s.T()).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/greetings/Ada", http.NoBody))

		s.Equal(http.StatusMethodNotAllowed, rec.Code)
	})
}

// failingAPI is an implementation of the generated interface whose operation fails.
type failingAPI struct{}

func (failingAPI) GetGreeting(context.Context, api.GetGreetingRequestObject) (api.GetGreetingResponseObject, error) {
	return nil, errors.New("database password is hunter2")
}

func (s *APIHTTPSuite) TestHandlerFailure() {
	s.Run("is a 500 with the error body and without the cause", func() {
		var logs strings.Builder
		register, err := handler.NewAPIHTTP(slog.New(slog.NewTextHandler(&logs, nil)), failingAPI{})

		rec := get(s.T(), mux(s.T(), register, err), "/v1/greetings/Ada")

		s.Equal(http.StatusInternalServerError, rec.Code)
		body := decodeError(s.T(), rec)
		s.Equal("internal_error", body.Code)
		s.Equal("internal server error", body.Message)
		s.NotContains(rec.Body.String(), "hunter2")
		s.Contains(logs.String(), "hunter2", "the cause is logged")
	})
}

// brokenWriter is a response writer whose body cannot be written.
type brokenWriter struct{ http.ResponseWriter }

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("connection closed") }

func (s *APIHTTPSuite) TestWriteFailureIsLogged() {
	s.Run("a failing error response is logged", func() {
		var logs strings.Builder
		m := greetingMux(s.T(), slog.New(slog.NewTextHandler(&logs, nil)))
		rec := httptest.NewRecorder()

		m.ServeHTTP(brokenWriter{rec}, httptest.NewRequest(http.MethodGet, "/v1/greetings/1ada", http.NoBody))

		s.Equal(http.StatusBadRequest, rec.Code)
		s.Contains(logs.String(), "write error response")
		s.Contains(logs.String(), "connection closed")
	})
}

func TestAPIHTTP(t *testing.T) {
	suite.Run(t, new(APIHTTPSuite))
}
