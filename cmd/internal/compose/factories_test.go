//go:build unit

package compose_test

import (
	"bytes"
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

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

func (s *FactorySuite) TestFirefly() {
	s.Run("the settings reach the adapter", func() {
		logger := slog.New(slog.DiscardHandler)

		for _, cfg := range []config.Firefly{{URL: "http://f.test"}, {Token: "t"}} {
			s.Require().ErrorIs(compose.FireflyAdapter(logger, cfg).Check(), port.ErrNotConfigured)
		}
		api := compose.FireflyAdapter(logger, config.Firefly{URL: "http://f.test", Token: "t"})
		s.Require().NoError(compose.FireflyDomain(api).Check())
	})
}

func (s *FactorySuite) TestCLICommands() {
	s.Run("version options are mapped", func() {
		var out bytes.Buffer
		cfg := config.CLIConfig{Version: config.Version{Short: true}}
		commands := compose.CLICommands(cli.IO{Out: &out}, cfg, nil)

		s.Require().NoError(commands[0].Run(s.T().Context(), nil))

		s.NotContains(out.String(), "firefly ")
	})

	s.Run("contains the version command and the groups", func() {
		commands := compose.CLICommands(cli.IO{Out: io.Discard}, config.CLIConfig{}, []cli.Command{{Name: "about"}})
		names := make([]string, 0, len(commands))
		for _, c := range commands {
			names = append(names, c.Name)
		}

		s.Equal([]string{"version", "about"}, names)
	})
}

func TestFactories(t *testing.T) {
	suite.Run(t, new(FactorySuite))
}
