package compose

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
	"github.com/mspoeri/fireflyiii-cli/internal/logging"
	"github.com/mspoeri/fireflyiii-cli/internal/server"
)

// Logger creates the process logger writing to w.
func Logger(w io.Writer, cfg config.Logging) (*slog.Logger, error) {
	logger, err := logging.New(w, logging.Options{Level: cfg.Level, Format: cfg.Format})
	if err != nil {
		return nil, fmt.Errorf("create logger: %w", err)
	}

	return logger, nil
}

// Metrics creates the Prometheus registry with the Go, process and HTTP collectors.
func Metrics() (*server.Metrics, error) {
	metrics, err := server.NewMetrics()
	if err != nil {
		return nil, fmt.Errorf("create metrics: %w", err)
	}

	return metrics, nil
}

// GreetingRoutes creates the registration of all routes of api/openapi.yaml, with request validation against the
// embedded spec, served by the example greeting handler. A project replaces it with a factory that passes its own
// implementation of the generated interface to handler.NewAPIHTTP.
func GreetingRoutes(logger *slog.Logger) (func(mux *http.ServeMux), error) {
	routes, err := handler.NewGreetingHTTP(logger)
	if err != nil {
		return nil, fmt.Errorf("create greeting routes: %w", err)
	}

	return routes, nil
}

// APIHandler creates the API handler. routes registers the routes of the spec once, see handler.NewAPIHTTP; it is
// nil for a server without API routes.
func APIHandler(
	logger *slog.Logger, metrics *server.Metrics, readiness *server.Readiness, routes func(mux *http.ServeMux),
) http.Handler {
	return server.NewAPIHandler(logger, metrics, readiness, routes)
}

// InternalHandler creates the handler of the internal listener (metrics, pprof).
func InternalHandler(metrics *server.Metrics) http.Handler {
	return server.NewInternalHandler(metrics)
}

// Servers creates the API and internal servers.
func Servers(
	cfg config.Server, logger *slog.Logger, readiness *server.Readiness, api, internal http.Handler,
) (*server.Server, error) {
	srv, err := server.New(server.Config{
		APIAddr:              cfg.APIAddr,
		InternalAddr:         cfg.InternalAddr,
		ReadHeaderTimeout:    cfg.ReadHeaderTimeout,
		ReadTimeout:          cfg.ReadTimeout,
		WriteTimeout:         cfg.WriteTimeout,
		InternalWriteTimeout: cfg.InternalWriteTimeout,
		IdleTimeout:          cfg.IdleTimeout,
		ShutdownDelay:        cfg.ShutdownDelay,
		ShutdownTimeout:      cfg.ShutdownTimeout,
	}, logger, readiness, api, internal)
	if err != nil {
		return nil, fmt.Errorf("create servers: %w", err)
	}

	return srv, nil
}

// CLICommands creates the command set of the CLI from the effective configuration. Add new commands here.
func CLICommands(streams cli.IO, logger *slog.Logger, cfg config.CLIConfig) []cli.Command {
	return []cli.Command{
		cli.NewVersionCommand(streams, cli.VersionOptions{Short: cfg.Version.Short}),
		cli.NewLinesCommand(streams, logger),
	}
}
