//go:build unit

package server_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/server"
)

const (
	loopbackAny = "127.0.0.1:0"
)

type ConfigSuite struct {
	suite.Suite
}

func (s *ConfigSuite) TestValidConfig() {
	s.Run("test config is valid", func() {
		cfg := testConfig()

		s.Require().NoError(cfg.Validate())
	})
}

func (s *ConfigSuite) TestValidate() {
	invalid := map[string]func(*server.Config){
		"api addr without port":     func(c *server.Config) { c.APIAddr = "localhost" },
		"internal addr empty":       func(c *server.Config) { c.InternalAddr = "" },
		"same addresses":            func(c *server.Config) { c.InternalAddr = c.APIAddr },
		"negative read header":      func(c *server.Config) { c.ReadHeaderTimeout = -1 },
		"negative read":             func(c *server.Config) { c.ReadTimeout = -1 },
		"negative write":            func(c *server.Config) { c.WriteTimeout = -1 },
		"negative internal write":   func(c *server.Config) { c.InternalWriteTimeout = -1 },
		"negative idle":             func(c *server.Config) { c.IdleTimeout = -1 },
		"negative shutdown delay":   func(c *server.Config) { c.ShutdownDelay = -1 },
		"zero shutdown timeout":     func(c *server.Config) { c.ShutdownTimeout = 0 },
		"negative shutdown timeout": func(c *server.Config) { c.ShutdownTimeout = -time.Second },
	}
	for name, mutate := range invalid {
		s.Run(name, func() {
			cfg := testConfig()
			mutate(&cfg)

			err := cfg.Validate()

			s.Require().ErrorIs(err, apperror.ErrInvalidValue)
			s.Require().ErrorIs(err, apperror.ErrUsage)
		})
	}

	s.Run("identical addresses with port 0 are valid", func() {
		cfg := testConfig()
		cfg.APIAddr, cfg.InternalAddr = loopbackAny, loopbackAny

		s.Require().NoError(cfg.Validate())
	})

	s.Run("zero request timeouts disable them", func() {
		cfg := testConfig()
		cfg.ReadTimeout, cfg.WriteTimeout = 0, 0

		s.Require().NoError(cfg.Validate())
	})
}

type HandlerSuite struct {
	suite.Suite
}

func (s *HandlerSuite) TestProbes() {
	s.Run("liveness is always 200", func() {
		srv, _ := newServer(s.T())

		s.Equal(http.StatusOK, get(srv.APIHandler(), "/healthz/live").Code)
	})

	s.Run("readiness is 503 until the server serves", func() {
		srv, _ := newServer(s.T())

		s.Equal(http.StatusServiceUnavailable, get(srv.APIHandler(), "/healthz/ready").Code)
	})

	s.Run("probes bypass the middleware chain", func() {
		srv, logs := newServer(s.T())

		rec := get(srv.APIHandler(), "/healthz/live")

		s.Empty(rec.Header().Get(server.RequestIDHeader))
		s.Empty(logs.String())
	})

	s.Run("other methods on a probe path fall through to the API", func() {
		srv, _ := newServer(s.T())

		rec := do(srv.APIHandler(), httptest.NewRequest(http.MethodPost, "/healthz/live", http.NoBody))

		s.Equal(http.StatusNotFound, rec.Code)
		s.NotEmpty(rec.Header().Get(server.RequestIDHeader))
	})
}

func (s *HandlerSuite) TestReadiness() {
	s.Run("handler follows Set", func() {
		var r server.Readiness
		s.False(r.Ready())
		s.Equal(http.StatusServiceUnavailable, get(r.Handler(), "/").Code)

		r.Set(true)
		s.True(r.Ready())
		s.Equal(http.StatusOK, get(r.Handler(), "/").Code)

		r.Set(false)
		s.Equal(http.StatusServiceUnavailable, get(r.Handler(), "/").Code)
	})
}

func (s *HandlerSuite) TestAPI() {
	s.Run("registered routes run through the chain", func() {
		srv, logs := newServer(s.T(), func(mux *http.ServeMux) {
			mux.HandleFunc("GET /hello", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("hi")) })
		})

		rec := get(srv.APIHandler(), "/hello")

		s.Equal("hi", rec.Body.String())
		s.NotEmpty(rec.Header().Get(server.RequestIDHeader))
		s.Contains(logs.String(), `"route":"GET /hello"`)
	})

	s.Run("unknown paths are 404 through the chain", func() {
		srv, _ := newServer(s.T())

		rec := get(srv.APIHandler(), "/nope")

		s.Equal(http.StatusNotFound, rec.Code)
		s.NotEmpty(rec.Header().Get(server.RequestIDHeader))
	})

	s.Run("metrics and pprof are not on the API", func() {
		srv, _ := newServer(s.T())

		s.Equal(http.StatusNotFound, get(srv.APIHandler(), "/metrics").Code)
		s.Equal(http.StatusNotFound, get(srv.APIHandler(), "/debug/pprof/").Code)
	})
}

func (s *HandlerSuite) TestInternal() {
	s.Run("metrics include API request series", func() {
		srv, _ := newServer(s.T())
		get(srv.APIHandler(), "/nope")

		rec := get(srv.InternalHandler(), "/metrics")

		s.Equal(http.StatusOK, rec.Code)
		s.Contains(rec.Body.String(), "go_goroutines")
		s.Contains(rec.Body.String(), `http_requests_total{method="GET",route="unmatched",status="404"} 1`)
	})

	s.Run("pprof endpoints", func() {
		srv, _ := newServer(s.T())

		for _, path := range []string{
			"/debug/pprof/", "/debug/pprof/cmdline", "/debug/pprof/symbol", "/debug/pprof/goroutine?debug=1",
		} {
			s.Equal(http.StatusOK, get(srv.InternalHandler(), path).Code, path)
		}
	})

	s.Run("metrics accept GET only", func() {
		srv, _ := newServer(s.T())

		rec := do(srv.InternalHandler(), httptest.NewRequest(http.MethodPost, "/metrics", http.NoBody))

		s.Equal(http.StatusMethodNotAllowed, rec.Code)
	})

	s.Run("probes are not on the internal server", func() {
		srv, _ := newServer(s.T())

		s.Equal(http.StatusNotFound, get(srv.InternalHandler(), "/healthz/live").Code)
	})
}

func (s *HandlerSuite) TestNew() {
	s.Run("rejects an invalid config", func() {
		logger, _ := newJSONLogger()
		cfg := testConfig()
		cfg.ShutdownTimeout = 0

		_, err := buildServer(cfg, logger)

		s.Require().ErrorIs(err, apperror.ErrInvalidValue)
	})
}

type ServeSuite struct {
	suite.Suite
}

func listenLoopback(t *testing.T) net.Listener {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", loopbackAny)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() {
		if err := ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Errorf("close listener: %v", err)
		}
	})

	return ln
}

// start serves srv on loopback listeners. cancel triggers the shutdown; done receives the result of Serve.
func (s *ServeSuite) start(srv *testServer) (net.Listener, context.CancelFunc, chan error) {
	s.T().Helper()
	ctx, cancel := context.WithCancel(s.T().Context())
	api, internal := listenLoopback(s.T()), listenLoopback(s.T())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, api, internal) }()

	return api, cancel, done
}

// httpGet is safe to call from goroutines other than the test's.
func (s *ServeSuite) httpGet(url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(s.T().Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get %s: %w", url, err)
	}

	return resp, nil
}

func (s *ServeSuite) TestLifecycle() {
	s.Run("serves until the context is canceled and then returns nil", func() {
		srv, _ := newServer(s.T())
		api, cancel, done := s.start(srv)
		s.Require().Eventually(srv.Ready, 5*time.Second, 5*time.Millisecond)

		resp, err := s.httpGet("http://" + api.Addr().String() + "/healthz/ready")
		s.Require().NoError(err)
		s.Require().NoError(resp.Body.Close())
		s.Equal(http.StatusOK, resp.StatusCode)

		cancel()

		select {
		case err := <-done:
			s.Require().NoError(err)
		case <-time.After(5 * time.Second):
			s.Fail("Serve did not return")
		}
		s.False(srv.Ready())
	})

	s.Run("readiness flips before in-flight requests finish", func() {
		entered, release := make(chan struct{}), make(chan struct{})
		srv, _ := newServer(s.T(), func(mux *http.ServeMux) {
			mux.HandleFunc("GET /slow", func(w http.ResponseWriter, _ *http.Request) {
				close(entered)
				<-release
				_, _ = w.Write([]byte("done"))
			})
		})
		api, cancel, done := s.start(srv)
		s.Require().Eventually(srv.Ready, 5*time.Second, 5*time.Millisecond)
		body := make(chan string, 1)
		go func() {
			resp, err := s.httpGet("http://" + api.Addr().String() + "/slow")
			if err != nil {
				body <- err.Error()

				return
			}
			defer func() { s.NoError(resp.Body.Close()) }()
			b, err := io.ReadAll(resp.Body)
			if err != nil {
				body <- err.Error()

				return
			}
			body <- string(b)
		}()
		<-entered

		cancel()

		s.Require().Eventually(func() bool { return !srv.Ready() }, 5*time.Second, 5*time.Millisecond)
		select {
		case err := <-done:
			s.Failf("Serve returned early", "before the in-flight request finished, with %v", err)
		default:
		}
		close(release)
		s.Equal("done", <-body)
		s.Require().NoError(<-done)
	})

	s.Run("readiness answers 503 over HTTP during the shutdown delay", func() {
		logger, _ := newJSONLogger()
		cfg := testConfig()
		cfg.ShutdownDelay = 2 * time.Second
		srv, err := buildServer(cfg, logger)
		s.Require().NoError(err)
		api, cancel, done := s.start(srv)
		s.Require().Eventually(srv.Ready, 5*time.Second, 5*time.Millisecond)
		status := func() int {
			resp, err := s.httpGet("http://" + api.Addr().String() + "/healthz/ready")
			if err != nil {
				return 0
			}
			if err := resp.Body.Close(); err != nil {
				return 0
			}

			return resp.StatusCode
		}
		s.Equal(http.StatusOK, status())

		cancel()

		s.Require().Eventually(func() bool { return status() == http.StatusServiceUnavailable },
			time.Second, 10*time.Millisecond)
		select {
		case err := <-done:
			s.Failf("Serve returned during the shutdown delay", "error: %v", err)
		default:
		}
		s.Require().NoError(<-done)
	})

	s.Run("a failing listener shuts everything down with an error", func() {
		srv, _ := newServer(s.T())
		api, internal := listenLoopback(s.T()), listenLoopback(s.T())
		s.Require().NoError(internal.Close())

		err := srv.Serve(s.T().Context(), api, internal)

		s.Require().Error(err)
		s.Contains(err.Error(), "serve internal")
		s.False(srv.Ready())
		var d net.Dialer
		conn, dialErr := d.DialContext(s.T().Context(), "tcp", api.Addr().String())
		if dialErr == nil {
			s.Require().NoError(conn.Close())
		}
		s.Require().Error(dialErr, "the API server must be down as well")
	})

	s.Run("a request outliving the shutdown timeout is reported", func() {
		entered, release := make(chan struct{}), make(chan struct{})
		logger, _ := newJSONLogger()
		cfg := testConfig()
		cfg.ShutdownTimeout = 50 * time.Millisecond
		srv, err := buildServer(cfg, logger, func(mux *http.ServeMux) {
			mux.HandleFunc("GET /stuck", func(http.ResponseWriter, *http.Request) {
				close(entered)
				<-release
			})
		})
		s.Require().NoError(err)
		api, cancel, done := s.start(srv)
		s.Require().Eventually(srv.Ready, 5*time.Second, 5*time.Millisecond)
		go func() {
			if resp, err := s.httpGet("http://" + api.Addr().String() + "/stuck"); err == nil {
				s.NoError(resp.Body.Close())
			}
		}()
		<-entered

		cancel()
		serveErr := <-done
		close(release)

		s.Require().ErrorIs(serveErr, context.DeadlineExceeded)
		s.Contains(serveErr.Error(), "shutdown api")
	})
}

func TestServer(t *testing.T) {
	suite.Run(t, new(ConfigSuite))
	suite.Run(t, new(HandlerSuite))
	suite.Run(t, new(ServeSuite))
}
