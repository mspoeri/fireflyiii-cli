//go:build unit

package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/server"
)

type MiddlewareSuite struct {
	suite.Suite
}

func (s *MiddlewareSuite) TestChain() {
	s.Run("first middleware is outermost", func() {
		var order []string
		mw := func(name string) server.Middleware {
			return func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					order = append(order, name+" in")
					next.ServeHTTP(w, r)
					order = append(order, name+" out")
				})
			}
		}
		h := server.Chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			order = append(order, "handler")
		}), mw("a"), mw("b"))

		get(h, "/")

		s.Equal([]string{"a in", "b in", "handler", "b out", "a out"}, order)
	})

	s.Run("no middleware returns the handler", func() {
		h := server.Chain(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTeapot)
		}))

		s.Equal(http.StatusTeapot, get(h, "/").Code)
	})
}

func (s *MiddlewareSuite) TestRequestID() {
	var seen string
	handler := server.RequestID()(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = server.RequestIDFromContext(r.Context())
	}))
	request := func(id string) *httptest.ResponseRecorder {
		seen = ""
		r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
		if id != "" {
			r.Header.Set(server.RequestIDHeader, id)
		}

		return do(handler, r)
	}

	s.Run("generates an id when absent", func() {
		rec := request("")

		s.NotEmpty(seen)
		s.Equal(seen, rec.Header().Get(server.RequestIDHeader))
	})

	s.Run("generates distinct ids", func() {
		request("")
		first := seen
		request("")

		s.NotEqual(first, seen)
	})

	s.Run("propagates a valid incoming id", func() {
		rec := request("abc-123_XYZ")

		s.Equal("abc-123_XYZ", seen)
		s.Equal("abc-123_XYZ", rec.Header().Get(server.RequestIDHeader))
	})

	invalid := map[string]string{
		"too long":           strings.Repeat("a", 129),
		"contains space":     "a b",
		"contains control":   "a\x01b",
		"contains non-ascii": "caf\u00e9",
	}
	for name, id := range invalid {
		s.Run("replaces an id that "+name, func() {
			request(id)

			s.NotEqual(id, seen)
			s.NotEmpty(seen)
		})
	}

	s.Run("context without id", func() {
		s.Empty(server.RequestIDFromContext(httptest.NewRequest(http.MethodGet, "/", http.NoBody).Context()))
	})
}

func (s *MiddlewareSuite) TestRecoverer() {
	setup := func(h http.HandlerFunc) (http.Handler, *syncBuffer) {
		logger, logs := newJSONLogger()

		return server.Chain(h, server.RequestID(), server.Recoverer(logger)), logs
	}

	s.Run("panic becomes a logged 500", func() {
		h, logs := setup(func(http.ResponseWriter, *http.Request) { panic("boom") })

		rec := get(h, "/")

		s.Equal(http.StatusInternalServerError, rec.Code)
		s.Contains(logs.String(), `"panic":"boom"`)
		s.Contains(logs.String(), "stack")
		s.Contains(logs.String(), rec.Header().Get(server.RequestIDHeader))
	})

	s.Run("panic after the header was written keeps the status", func() {
		h, logs := setup(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusAccepted)
			panic("late")
		})

		rec := get(h, "/")

		s.Equal(http.StatusAccepted, rec.Code)
		s.Contains(logs.String(), `"panic":"late"`)
	})

	s.Run("http.ErrAbortHandler is passed on", func() {
		h, logs := setup(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })

		s.PanicsWithValue(http.ErrAbortHandler, func() { get(h, "/") })
		s.Empty(logs.String())
	})

	s.Run("no panic passes through", func() {
		h, logs := setup(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) })

		s.Equal(http.StatusCreated, get(h, "/").Code)
		s.Empty(logs.String())
	})
}

func (s *MiddlewareSuite) TestAccessLog() {
	setup := func(h http.HandlerFunc) (http.Handler, *syncBuffer) {
		logger, logs := newJSONLogger()

		return server.Chain(h, server.RequestID(), server.AccessLog(logger)), logs
	}
	logLine := func(logs *syncBuffer) map[string]any {
		s.T().Helper()
		var line map[string]any
		s.Require().NoError(json.Unmarshal([]byte(logs.String()), &line))

		return line
	}

	s.Run("logs request fields", func() {
		h, logs := setup(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusTeapot)
			_, _ = w.Write([]byte("hello"))
		})
		r := httptest.NewRequest(http.MethodPost, "/things?x=1", http.NoBody)
		r.Header.Set(server.RequestIDHeader, "req-1")

		do(h, r)

		line := logLine(logs)
		s.Equal("request", line["msg"])
		s.Equal("req-1", line["request_id"])
		s.Equal("POST", line["method"])
		s.Equal("/things", line["path"])
		s.InDelta(http.StatusTeapot, line["status"], 0)
		s.InDelta(5, line["bytes"], 0)
		s.Contains(line, "duration")
	})

	s.Run("implicit 200 when the handler writes a body only", func() {
		h, logs := setup(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) })

		get(h, "/")

		s.InDelta(http.StatusOK, logLine(logs)["status"], 0)
	})

	s.Run("200 when the handler writes nothing", func() {
		h, logs := setup(func(http.ResponseWriter, *http.Request) {})

		get(h, "/")

		s.InDelta(http.StatusOK, logLine(logs)["status"], 0)
	})

	s.Run("informational status codes do not count as the status", func() {
		h, logs := setup(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			w.WriteHeader(http.StatusNoContent)
		})

		get(h, "/")

		s.InDelta(http.StatusNoContent, logLine(logs)["status"], 0)
	})

	s.Run("response controller reaches the underlying writer", func() {
		var flushErr error
		h, _ := setup(func(w http.ResponseWriter, _ *http.Request) {
			flushErr = http.NewResponseController(w).Flush()
		})

		get(h, "/")

		s.Require().NoError(flushErr)
	})
}

func TestMiddleware(t *testing.T) {
	suite.Run(t, new(MiddlewareSuite))
}
