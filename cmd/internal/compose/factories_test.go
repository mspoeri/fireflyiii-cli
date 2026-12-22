//go:build unit

package compose_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/server"
)

// defaultServerConfig returns the effective server configuration without any file, flag or environment input.
func defaultServerConfig(t *testing.T) config.Server {
	t.Helper()
	cfg, err := config.LoadServer(nil, config.Sources{
		LookupEnv: func(string) (string, bool) { return "", false },
		ReadFile:  func(string) ([]byte, error) { return nil, os.ErrNotExist },
	})
	if err != nil {
		t.Fatalf("load default config: %v", err)
	}

	return cfg.Server
}

type FactorySuite struct {
	suite.Suite
}

func (s *FactorySuite) TestLogger() {
	s.Run("creates a logger for valid options", func() {
		var buf bytes.Buffer

		logger, err := compose.Logger(&buf, config.Logging{Level: "info", Format: "json"})

		s.Require().NoError(err)
		logger.Info("hello")
		s.Contains(buf.String(), `"msg":"hello"`)
	})

	s.Run("returns an error for invalid options", func() {
		_, err := compose.Logger(io.Discard, config.Logging{Level: "loud", Format: "json"})

		s.Require().ErrorIs(err, apperror.ErrInvalidValue)
	})
}

func (s *FactorySuite) TestHandlersAndServers() {
	setup := func() (http.Handler, http.Handler, *server.Readiness) {
		s.T().Helper()
		logger, err := compose.Logger(io.Discard, config.Logging{Level: "info", Format: "json"})
		s.Require().NoError(err)
		metrics, err := compose.Metrics()
		s.Require().NoError(err)
		readiness := &server.Readiness{}
		api := compose.APIHandler(logger, metrics, readiness, func(mux *http.ServeMux) {
			mux.HandleFunc("GET /hello", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("hi")) })
		})
		internal := compose.InternalHandler(metrics)
		_, err = compose.Servers(defaultServerConfig(s.T()), logger, readiness, api, internal)
		s.Require().NoError(err)

		return api, internal, readiness
	}
	get := func(h http.Handler, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, http.NoBody))

		return rec
	}

	s.Run("API handler serves registered routes and probes", func() {
		api, _, readiness := setup()

		s.Equal("hi", get(api, "/hello").Body.String())
		s.Equal(http.StatusServiceUnavailable, get(api, "/healthz/ready").Code)
		readiness.Set(true)
		s.Equal(http.StatusOK, get(api, "/healthz/ready").Code)
	})

	s.Run("internal handler serves metrics from the same registry", func() {
		api, internal, _ := setup()
		get(api, "/hello")

		body := get(internal, "/metrics").Body.String()

		s.Contains(body, `http_requests_total{method="GET",route="/hello",status="200"} 1`)
	})

	s.Run("greeting routes are served through the API handler with validation and route labels", func() {
		logger, err := compose.Logger(io.Discard, config.Logging{Level: "info", Format: "json"})
		s.Require().NoError(err)
		metrics, err := compose.Metrics()
		s.Require().NoError(err)
		routes, err := compose.GreetingRoutes(logger)
		s.Require().NoError(err)
		api := compose.APIHandler(logger, metrics, &server.Readiness{}, routes)

		valid := get(api, "/v1/greetings/Ada")
		invalid := get(api, "/v1/greetings/1ada")
		get(api, "/v1/greetings/Bob")
		unmatched := get(api, "/v1/unknown")
		probe := get(api, "/healthz/live")

		s.Equal(http.StatusOK, valid.Code)
		s.JSONEq(`{"message":"Hello, Ada"}`, valid.Body.String())
		s.NotEmpty(valid.Header().Get("X-Request-ID"), "spec routes run through the middleware chain")
		s.Equal(http.StatusBadRequest, invalid.Code)
		s.Contains(invalid.Body.String(), `"code":"invalid_request"`)
		s.Equal(http.StatusNotFound, unmatched.Code)
		s.Equal(http.StatusOK, probe.Code, "probes stay outside the spec")
		body := get(compose.InternalHandler(metrics), "/metrics").Body.String()
		s.Contains(body, `http_requests_total{method="GET",route="/v1/greetings/{name}",status="200"} 2`)
		s.Contains(body, `http_requests_total{method="GET",route="/v1/greetings/{name}",status="400"} 1`)
		s.Contains(body, `http_requests_total{method="GET",route="unmatched",status="404"} 1`)
	})

	s.Run("servers reject an invalid config", func() {
		logger, err := compose.Logger(io.Discard, config.Logging{Level: "info", Format: "json"})
		s.Require().NoError(err)
		cfg := defaultServerConfig(s.T())
		cfg.ShutdownTimeout = 0

		_, err = compose.Servers(cfg, logger, &server.Readiness{}, http.NotFoundHandler(), http.NotFoundHandler())

		s.Require().ErrorIs(err, apperror.ErrInvalidValue)
	})

	s.Run("every server setting is mapped onto the server", func() {
		logger, err := compose.Logger(io.Discard, config.Logging{Level: "info", Format: "json"})
		s.Require().NoError(err)
		// An invalid value is rejected by the server only if the factory passed the field on.
		invalid := map[string]func(*config.Server){
			"api-addr":               func(c *config.Server) { c.APIAddr = "nope" },
			"internal-addr":          func(c *config.Server) { c.InternalAddr = "nope" },
			"read-header-timeout":    func(c *config.Server) { c.ReadHeaderTimeout = -1 },
			"read-timeout":           func(c *config.Server) { c.ReadTimeout = -1 },
			"write-timeout":          func(c *config.Server) { c.WriteTimeout = -1 },
			"internal-write-timeout": func(c *config.Server) { c.InternalWriteTimeout = -1 },
			"idle-timeout":           func(c *config.Server) { c.IdleTimeout = -1 },
			"shutdown-delay":         func(c *config.Server) { c.ShutdownDelay = -1 },
			"shutdown-timeout":       func(c *config.Server) { c.ShutdownTimeout = 0 },
		}
		for name, mutate := range invalid {
			cfg := defaultServerConfig(s.T())
			mutate(&cfg)

			_, err := compose.Servers(cfg, logger, &server.Readiness{}, http.NotFoundHandler(), http.NotFoundHandler())

			s.Require().ErrorIs(err, apperror.ErrInvalidValue, name)
		}
	})

	s.Run("each call creates independent metrics", func() {
		first, err := compose.Metrics()
		s.Require().NoError(err)
		second, err := compose.Metrics()
		s.Require().NoError(err)

		s.NotSame(first, second)
	})
}

func (s *FactorySuite) TestCLICommands() {
	s.Run("version options are mapped", func() {
		var out bytes.Buffer
		cfg := config.CLIConfig{Version: config.Version{Short: true}}
		commands := compose.CLICommands(cli.IO{Out: &out}, slog.New(slog.DiscardHandler), cfg)

		s.Require().NoError(commands[0].Run(s.T().Context(), nil))

		s.NotContains(out.String(), "firefly ")
	})

	s.Run("contains the version and lines commands", func() {
		commands := compose.CLICommands(cli.IO{Out: io.Discard}, slog.New(slog.DiscardHandler), config.CLIConfig{})
		names := make([]string, 0, len(commands))
		for _, c := range commands {
			names = append(names, c.Name)
		}

		s.Equal([]string{"version", "lines"}, names)
	})
}

func TestFactories(t *testing.T) {
	suite.Run(t, new(FactorySuite))
}
