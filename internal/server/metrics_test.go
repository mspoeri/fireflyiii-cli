//go:build unit

package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/server"
)

type MetricsSuite struct {
	suite.Suite
}

// setup builds the full API handler with a few routes and returns it with an accessor for the scraped samples of a
// metric.
func (s *MetricsSuite) setup() (http.Handler, func(name string) []sample) {
	s.T().Helper()
	metrics, err := server.NewMetrics()
	s.Require().NoError(err)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{id}", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("item")) })
	mux.HandleFunc("POST /teapot", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("boom") })

	logger, _ := newJSONLogger()
	h := server.Chain(mux,
		server.RequestID(),
		server.AccessLog(logger),
		metrics.Middleware(),
		server.Recoverer(logger),
	)

	return h, func(name string) []sample { return scrapeSamples(s.T(), metrics, name) }
}

func (s *MetricsSuite) TestRouteLabel() {
	s.Run("uses the pattern, not the raw path", func() {
		h, samples := s.setup()

		get(h, "/items/1")
		get(h, "/items/2")
		get(h, "/items/3")

		got := samples("http_requests_total")
		s.Require().Len(got, 1)
		s.Equal(map[string]string{"method": "GET", "status": "200", "route": "/items/{id}"}, got[0].labels)
		s.InDelta(3, got[0].value, 0)
	})

	s.Run("unmatched paths share one label even behind RequestID", func() {
		h, samples := s.setup()

		get(h, "/nope/1")
		get(h, "/nope/2")

		got := samples("http_requests_total")
		s.Require().Len(got, 1)
		s.Equal(map[string]string{"method": "GET", "status": "404", "route": "unmatched"}, got[0].labels)
		s.InDelta(2, got[0].value, 0)
	})

	s.Run("method mismatch is unmatched with status 405", func() {
		h, samples := s.setup()

		do(h, httptest.NewRequest(http.MethodDelete, "/items/1", http.NoBody))

		got := samples("http_requests_total")
		s.Require().Len(got, 1)
		s.Equal("405", got[0].labels["status"])
		s.Equal("unmatched", got[0].labels["route"])
	})
}

func (s *MetricsSuite) TestLabels() {
	s.Run("status comes from the handler", func() {
		h, samples := s.setup()

		do(h, httptest.NewRequest(http.MethodPost, "/teapot", http.NoBody))

		got := samples("http_requests_total")
		s.Require().Len(got, 1)
		s.Equal(map[string]string{"method": "POST", "status": "418", "route": "/teapot"}, got[0].labels)
	})

	s.Run("recovered panic is counted as 500", func() {
		h, samples := s.setup()

		get(h, "/boom")

		got := samples("http_requests_total")
		s.Require().Len(got, 1)
		s.Equal("500", got[0].labels["status"])
		s.Equal("/boom", got[0].labels["route"])
	})

	s.Run("unknown methods collapse to other", func() {
		h, samples := s.setup()

		do(h, httptest.NewRequest("BREW", "/items/1", http.NoBody))
		do(h, httptest.NewRequest("PURGE", "/items/1", http.NoBody))

		got := samples("http_requests_total")
		s.Require().Len(got, 1)
		s.Equal("other", got[0].labels["method"])
	})

	s.Run("duration histogram observes every request", func() {
		h, samples := s.setup()

		get(h, "/items/1")
		get(h, "/items/2")

		got := samples("http_request_duration_seconds")
		s.Require().Len(got, 1)
		s.Equal("/items/{id}", got[0].labels["route"])
		s.InDelta(2, got[0].value, 0)
	})
}

func (s *MetricsSuite) TestRegistry() {
	s.Run("serves go and process collectors on a private registry", func() {
		metrics, err := server.NewMetrics()
		s.Require().NoError(err)

		rec := get(metrics.Handler(), "/metrics")

		s.Equal(http.StatusOK, rec.Code)
		s.Contains(rec.Body.String(), "go_goroutines")
		s.Contains(rec.Body.String(), "go_gc_duration_seconds")
	})

	s.Run("creating metrics twice does not collide", func() {
		_, err := server.NewMetrics()
		s.Require().NoError(err)
		_, err = server.NewMetrics()

		s.Require().NoError(err)
	})
}

func TestMetrics(t *testing.T) {
	suite.Run(t, new(MetricsSuite))
}
