//go:build integration

package compose_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
)

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.w.Write(p)
}

type IntegrationSuite struct {
	suite.Suite
}

func (s *IntegrationSuite) fetch(url string) (int, string) {
	s.T().Helper()
	req, err := http.NewRequestWithContext(s.T().Context(), http.MethodGet, url, http.NoBody)
	s.Require().NoError(err)
	resp, err := http.DefaultClient.Do(req)
	s.Require().NoError(err)
	defer func() { s.NoError(resp.Body.Close()) }()
	body, err := io.ReadAll(resp.Body)
	s.Require().NoError(err)

	return resp.StatusCode, string(body)
}

func (s *IntegrationSuite) TestRealServer() {
	s.Run("serves probes, metrics and pprof and exits cleanly on shutdown", func() {
		type addrs struct{ api, internal string }
		listening := make(chan addrs, 1)
		ctx, shutdown := context.WithCancel(s.T().Context())
		defer shutdown()

		done := make(chan error, 1)
		go func() {
			done <- compose.RunServer(ctx, compose.ServerProcess{
				Args: []string{
					"--api-addr", "127.0.0.1:0", "--internal-addr", "127.0.0.1:0", "--log-format", "text",
				},
				LookupEnv: func(string) (string, bool) { return "", false },
				ReadFile:  os.ReadFile,
				Stdout:    &lockedWriter{w: io.Discard},
				Stderr:    &lockedWriter{w: io.Discard},
				OnListening: func(api, internal net.Addr) {
					listening <- addrs{api: api.String(), internal: internal.String()}
				},
			})
		}()

		var a addrs
		select {
		case a = <-listening:
		case err := <-done:
			s.Require().NoError(err)
			s.FailNow("Run returned before listening")
		case <-time.After(10 * time.Second):
			s.FailNow("server did not start listening")
		}
		apiURL, internalURL := "http://"+a.api, "http://"+a.internal

		s.Require().Eventually(func() bool {
			status, _ := s.fetch(apiURL + "/healthz/ready")

			return status == http.StatusOK
		}, 5*time.Second, 10*time.Millisecond)

		status, _ := s.fetch(apiURL + "/healthz/live")
		s.Equal(http.StatusOK, status)

		status, _ = s.fetch(apiURL + "/no/such/route")
		s.Equal(http.StatusNotFound, status)

		status, body := s.fetch(internalURL + "/metrics")
		s.Equal(http.StatusOK, status)
		s.Contains(body, "go_goroutines")
		s.Contains(body, `http_requests_total{method="GET",route="unmatched",status="404"} 1`)

		status, body = s.fetch(internalURL + "/debug/pprof/")
		s.Equal(http.StatusOK, status)
		s.Contains(body, "goroutine")

		shutdown()

		select {
		case err := <-done:
			s.Require().NoError(err)
		case <-time.After(10 * time.Second):
			s.FailNow("server did not shut down")
		}

		for _, addr := range []string{a.api, a.internal} {
			var d net.Dialer
			conn, err := d.DialContext(s.T().Context(), "tcp", addr)
			if err == nil {
				s.Require().NoError(conn.Close())
			}
			s.Require().Error(err, "listener %s must be closed after shutdown", addr)
		}
	})
}

func TestIntegration(t *testing.T) {
	suite.Run(t, new(IntegrationSuite))
}
