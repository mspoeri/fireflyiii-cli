//go:build unit

package server_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mspoeri/fireflyiii-cli/internal/server"
)

// syncBuffer is a bytes.Buffer that can be written from server goroutines while the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.buf.String()
}

func newJSONLogger() (*slog.Logger, *syncBuffer) {
	buf := &syncBuffer{}

	return slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})), buf
}

func get(h http.Handler, target string) *httptest.ResponseRecorder {
	return do(h, httptest.NewRequest(http.MethodGet, target, http.NoBody))
}

func do(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)

	return rec
}

type sample struct {
	labels map[string]string
	value  float64 // counter value, or the observation count of a histogram
}

var labelPattern = regexp.MustCompile(`(\w+)="([^"]*)"`)

// scrapeSamples reads the samples of the counter name, or the observation counts of the histogram name, from the
// /metrics output of metrics, as a Prometheus server would.
func scrapeSamples(t *testing.T, metrics *server.Metrics, name string) []sample {
	t.Helper()
	var out []sample
	for line := range strings.Lines(get(metrics.Handler(), "/metrics").Body.String()) {
		series, rest, found := strings.Cut(strings.TrimSpace(line), " ")
		metric, labelText, _ := strings.Cut(series, "{")
		if !found || (metric != name && metric != name+"_count") {
			continue
		}
		value, err := strconv.ParseFloat(rest, 64)
		if err != nil {
			t.Fatalf("parse sample %q: %v", line, err)
		}
		labels := map[string]string{}
		for _, m := range labelPattern.FindAllStringSubmatch(labelText, -1) {
			labels[m[1]] = m[2]
		}
		out = append(out, sample{labels: labels, value: value})
	}

	return out
}

// testConfig returns a valid server configuration.
func testConfig() server.Config {
	return server.Config{
		APIAddr:              ":8080",
		InternalAddr:         ":9090",
		ReadHeaderTimeout:    5 * time.Second,
		ReadTimeout:          15 * time.Second,
		WriteTimeout:         30 * time.Second,
		InternalWriteTimeout: 2 * time.Minute,
		IdleTimeout:          2 * time.Minute,
		ShutdownTimeout:      30 * time.Second,
	}
}

// testServer bundles a Server with the handlers and readiness it was built from.
type testServer struct {
	*server.Server

	api       http.Handler
	internal  http.Handler
	readiness *server.Readiness
}

func (t *testServer) APIHandler() http.Handler      { return t.api }
func (t *testServer) InternalHandler() http.Handler { return t.internal }
func (t *testServer) Ready() bool                   { return t.readiness.Ready() }

func buildServer(cfg server.Config, logger *slog.Logger, routes ...func(*http.ServeMux)) (*testServer, error) {
	metrics, err := server.NewMetrics()
	if err != nil {
		return nil, fmt.Errorf("create metrics: %w", err)
	}
	readiness := &server.Readiness{}
	api := server.NewAPIHandler(logger, metrics, readiness, func(mux *http.ServeMux) {
		for _, register := range routes {
			register(mux)
		}
	})
	internal := server.NewInternalHandler(metrics)
	srv, err := server.New(cfg, logger, readiness, api, internal)
	if err != nil {
		return nil, fmt.Errorf("create server: %w", err)
	}

	return &testServer{Server: srv, api: api, internal: internal, readiness: readiness}, nil
}

func newServer(t *testing.T, routes ...func(*http.ServeMux)) (*testServer, *syncBuffer) {
	t.Helper()
	logger, logs := newJSONLogger()
	srv, err := buildServer(testConfig(), logger, routes...)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}

	return srv, logs
}
