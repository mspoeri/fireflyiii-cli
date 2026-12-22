// Package logging builds the process logger from plain options.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

// Options selects the level and output format of the logger.
type Options struct {
	Level  string // debug, info, warn or error
	Format string // json or text
}

// New returns a logger writing to w.
func New(w io.Writer, o Options) (*slog.Logger, error) {
	level, err := parseLevel(o.Level)
	if err != nil {
		return nil, err
	}
	handlerOpts := &slog.HandlerOptions{Level: level}

	switch strings.ToLower(o.Format) {
	case "json":
		return slog.New(slog.NewJSONHandler(w, handlerOpts)), nil
	case "text":
		return slog.New(slog.NewTextHandler(w, handlerOpts)), nil
	default:
		return nil, fmt.Errorf("%w: log format %q, want json or text", apperror.ErrInvalidValue, o.Format)
	}
}

func parseLevel(s string) (slog.Level, error) {
	levels := map[string]slog.Level{
		"debug": slog.LevelDebug,
		"info":  slog.LevelInfo,
		"warn":  slog.LevelWarn,
		"error": slog.LevelError,
	}
	level, ok := levels[strings.ToLower(s)]
	if !ok {
		return 0, fmt.Errorf("%w: log level %q, want debug, info, warn or error", apperror.ErrInvalidValue, s)
	}

	return level, nil
}
