//go:build unit

package logging_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/logging"
)

const levelInfo = "info"

type LoggingSuite struct {
	suite.Suite
}

func (s *LoggingSuite) TestNew() {
	s.Run("json format writes json", func() {
		var buf bytes.Buffer
		logger, err := logging.New(&buf, logging.Options{Level: levelInfo, Format: "json"})
		s.Require().NoError(err)

		logger.Info("hello", "k", "v")

		s.Contains(buf.String(), `"msg":"hello"`)
		s.Contains(buf.String(), `"k":"v"`)
	})

	s.Run("text format writes key value pairs", func() {
		var buf bytes.Buffer
		logger, err := logging.New(&buf, logging.Options{Level: levelInfo, Format: "TEXT"})
		s.Require().NoError(err)

		logger.Info("hello", "k", "v")

		s.Contains(buf.String(), "msg=hello")
		s.Contains(buf.String(), "k=v")
	})

	s.Run("level filters records", func() {
		tests := []struct {
			level   string
			debug   bool
			info    bool
			warn    bool
			errorLv bool
		}{
			{"debug", true, true, true, true},
			{"info", false, true, true, true},
			{"WARN", false, false, true, true},
			{"error", false, false, false, true},
		}
		for _, tt := range tests {
			s.Run(tt.level, func() {
				logger, err := logging.New(io.Discard, logging.Options{Level: tt.level, Format: "json"})
				s.Require().NoError(err)
				ctx := context.Background()

				s.Equal(tt.debug, logger.Enabled(ctx, slog.LevelDebug))
				s.Equal(tt.info, logger.Enabled(ctx, slog.LevelInfo))
				s.Equal(tt.warn, logger.Enabled(ctx, slog.LevelWarn))
				s.Equal(tt.errorLv, logger.Enabled(ctx, slog.LevelError))
			})
		}
	})

	s.Run("invalid level", func() {
		_, err := logging.New(io.Discard, logging.Options{Level: "loud", Format: "json"})

		s.Require().ErrorIs(err, apperror.ErrInvalidValue)
		s.Contains(err.Error(), `"loud"`)
	})

	s.Run("invalid format", func() {
		_, err := logging.New(io.Discard, logging.Options{Level: levelInfo, Format: "xml"})

		s.Require().ErrorIs(err, apperror.ErrInvalidValue)
		s.Contains(err.Error(), `"xml"`)
	})
}

func TestLogging(t *testing.T) {
	suite.Run(t, new(LoggingSuite))
}
