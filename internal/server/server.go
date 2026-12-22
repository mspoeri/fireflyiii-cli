package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// Server runs the API server and the internal server.
type Server struct {
	cfg       Config
	logger    *slog.Logger
	readiness *Readiness
	api       *http.Server
	internal  *http.Server
}

// New validates cfg and builds both servers around the given handlers. Nothing listens until Serve is called.
// Serve marks readiness as ready while serving and as not ready when shutdown begins.
func New(
	cfg Config, logger *slog.Logger, readiness *Readiness, apiHandler, internalHandler http.Handler,
) (*Server, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	errorLog := slog.NewLogLogger(logger.Handler(), slog.LevelError)

	return &Server{
		cfg:       cfg,
		logger:    logger,
		readiness: readiness,
		api: &http.Server{
			Handler:           apiHandler,
			ReadHeaderTimeout: cfg.ReadHeaderTimeout,
			ReadTimeout:       cfg.ReadTimeout,
			WriteTimeout:      cfg.WriteTimeout,
			IdleTimeout:       cfg.IdleTimeout,
			ErrorLog:          errorLog,
		},
		internal: &http.Server{
			Handler:           internalHandler,
			ReadHeaderTimeout: cfg.ReadHeaderTimeout,
			ReadTimeout:       cfg.ReadTimeout,
			WriteTimeout:      cfg.InternalWriteTimeout,
			IdleTimeout:       cfg.IdleTimeout,
			ErrorLog:          errorLog,
		},
	}, nil
}

// Serve serves the API on apiLn and the internal endpoints on internalLn until ctx is canceled or one of the
// listeners fails. It then flips readiness to not ready, shuts both servers down within the shutdown timeout and
// returns the errors that occurred. A listener failure makes Serve return an error; a canceled ctx does not.
func (s *Server) Serve(ctx context.Context, apiLn, internalLn net.Listener) error {
	s.readiness.Set(true)
	s.logger.InfoContext(ctx, "serving", "api", apiLn.Addr().String(), "internal", internalLn.Addr().String())

	results := make(chan error, 2)
	serve := func(name string, srv *http.Server, ln net.Listener) {
		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			results <- nil

			return
		}
		if err != nil {
			err = fmt.Errorf("serve %s: %w", name, err)
		}
		results <- err
	}
	go serve("api", s.api, apiLn)
	go serve("internal", s.internal, internalLn)

	var errs []error
	pending := 2
	select {
	case <-ctx.Done():
		s.logger.InfoContext(ctx, "shutting down")
	case err := <-results:
		pending--
		errs = append(errs, err)
		s.logger.ErrorContext(ctx, "listener failed, shutting down", "error", err)
	}

	s.readiness.Set(false)
	if pending == 2 {
		s.waitShutdownDelay(ctx)
	}
	errs = append(errs, s.shutdown(ctx))
	for ; pending > 0; pending-- {
		errs = append(errs, <-results)
	}

	return errors.Join(errs...)
}

// waitShutdownDelay keeps both servers up for the configured delay so that the failing readiness probe is observed.
// It is skipped when a listener failed, because the process is already broken.
func (s *Server) waitShutdownDelay(ctx context.Context) {
	if s.cfg.ShutdownDelay <= 0 {
		return
	}
	s.logger.InfoContext(ctx, "readiness failing, delaying shutdown", "delay", s.cfg.ShutdownDelay)
	time.Sleep(s.cfg.ShutdownDelay)
}

// shutdown drains the API server first, so metrics and pprof stay available while requests finish.
func (s *Server) shutdown(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.cfg.ShutdownTimeout)
	defer cancel()

	var errs []error
	for _, target := range []struct {
		name string
		srv  *http.Server
	}{{"api", s.api}, {"internal", s.internal}} {
		if err := target.srv.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown %s: %w", target.name, err))
			if err := target.srv.Close(); err != nil {
				errs = append(errs, fmt.Errorf("close %s: %w", target.name, err))
			}
		}
	}

	return errors.Join(errs...)
}
