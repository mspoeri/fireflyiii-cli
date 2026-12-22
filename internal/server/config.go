// Package server runs the API and internal HTTP servers.
package server

import (
	"fmt"
	"net"
	"time"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

// Config holds the server settings. Compose maps the effective configuration onto it.
type Config struct {
	APIAddr              string
	InternalAddr         string
	ReadHeaderTimeout    time.Duration
	ReadTimeout          time.Duration
	WriteTimeout         time.Duration
	InternalWriteTimeout time.Duration
	IdleTimeout          time.Duration
	ShutdownDelay        time.Duration
	ShutdownTimeout      time.Duration
}

// Validate reports settings the servers cannot run with.
func (c *Config) Validate() error {
	apiPort, err := listenPort("api-addr", c.APIAddr)
	if err != nil {
		return err
	}
	if _, err := listenPort("internal-addr", c.InternalAddr); err != nil {
		return err
	}
	// Port 0 lets the OS pick a free port, so two such addresses never collide.
	if c.APIAddr == c.InternalAddr && apiPort != "0" {
		return fmt.Errorf("%w: api-addr and internal-addr must differ, both are %q", apperror.ErrInvalidValue, c.APIAddr)
	}
	for _, t := range []struct {
		name string
		d    time.Duration
	}{
		{"read-header-timeout", c.ReadHeaderTimeout},
		{"read-timeout", c.ReadTimeout},
		{"write-timeout", c.WriteTimeout},
		{"internal-write-timeout", c.InternalWriteTimeout},
		{"idle-timeout", c.IdleTimeout},
		{"shutdown-delay", c.ShutdownDelay},
	} {
		if t.d < 0 {
			return fmt.Errorf("%w: %s must not be negative, got %s", apperror.ErrInvalidValue, t.name, t.d)
		}
	}
	if c.ShutdownTimeout <= 0 {
		return fmt.Errorf("%w: shutdown-timeout must be positive, got %s", apperror.ErrInvalidValue, c.ShutdownTimeout)
	}

	return nil
}

func listenPort(name, addr string) (string, error) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("%w: %s %q: %w", apperror.ErrInvalidValue, name, addr, err)
	}

	return port, nil
}
