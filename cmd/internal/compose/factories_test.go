//go:build unit

package compose_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/licenses"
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
		s.Require().NoError(compose.FireflyDomain(api, config.Firefly{}).Check())
	})
}

func (s *FactorySuite) TestReadOnly() {
	api := compose.FireflyAdapter(slog.New(slog.DiscardHandler), config.Firefly{})

	s.Require().ErrorIs(compose.FireflyDomain(api, config.Firefly{ReadOnly: true}).Allow("storeAccount"),
		domain.ErrReadOnly)
	s.Require().NoError(compose.FireflyDomain(api, config.Firefly{}).Allow("storeAccount"))
}

func (s *FactorySuite) TestCLICommands() {
	s.Run("version options are mapped", func() {
		var out bytes.Buffer
		cfg := &config.CLIConfig{Version: config.Version{Short: true}}
		commands := compose.CLICommands(cli.IO{Out: &out}, cfg, nil)

		s.Require().NoError(commands[0].Run(s.T().Context(), nil))

		s.NotContains(out.String(), "ff3 ")
	})

	s.Run("the license texts are mapped", func() {
		var out bytes.Buffer
		commands := compose.CLICommands(cli.IO{Out: &out}, &config.CLIConfig{}, nil)

		s.Require().NoError(commands[1].Run(s.T().Context(), nil))

		s.True(strings.HasPrefix(out.String(), licenses.Notice))
		s.Contains(out.String(), licenses.License)
		s.Contains(out.String(), "\nthird_party/go/LICENSE\n")
	})

	s.Run("contains the commands without a domain service and the groups", func() {
		commands := compose.CLICommands(cli.IO{Out: io.Discard}, &config.CLIConfig{}, []cli.Command{{Name: "about"}})
		names := make([]string, 0, len(commands))
		for _, c := range commands {
			names = append(names, c.Name)
		}

		s.Equal([]string{"version", "licenses", "about"}, names)
	})
}

// setupPorts stands for the keychain, the config file and Firefly III. Everything works at once.
type setupPorts struct{ port.ConnectionTester }

func (setupPorts) Token(context.Context, string) (string, error) { return "t", nil }

func (setupPorts) Store(context.Context, string, string) error { return nil }

func (setupPorts) Find() (port.ConfigFileInfo, error) { return port.ConfigFileInfo{Path: "f"}, nil }

func (setupPorts) Save(string, string, func() error) error { return nil }

func (setupPorts) Check(string, string) error { return nil }

func (setupPorts) Probe(context.Context, string) error { return nil }

func (setupPorts) Version(context.Context, string, string) (string, error) { return "1", nil }

func (s *FactorySuite) TestInit() {
	logger := slog.New(slog.DiscardHandler)

	s.Run("the timeout reaches the test of the connection", func() {
		s.Require().ErrorIs(compose.TesterAdapter(logger, config.Firefly{Timeout: -1}).Check("https://f.test", "t"),
			port.ErrTimeoutNegative)
		s.Require().NoError(compose.TesterAdapter(logger, config.Firefly{Timeout: 1}).Check("https://f.test", "t"))
	})

	// Only a user with a current token can type "keep", so the token in the settings or in the keychain must be known.
	for name, settings := range map[string]config.Firefly{
		"the settings reach the command":               {URL: "https://f.test", Token: "t"},
		"a token in the keychain is a current one too": {URL: "https://f.test", TokenInKeychain: true},
	} {
		s.Run(name, func() {
			var out bytes.Buffer
			in := iotest.OneByteReader(strings.NewReader("\n\x1b[200~keep\x1b[201~\r"))
			prompt := cli.NewPrompt(in, &out, func() (func() error, error) {
				return func() error { return nil }, nil
			})
			cfg := &config.CLIConfig{
				Init:    config.Init{Path: "mine", NamedByFlag: true, Overrides: []string{"FIREFLY_URL"}},
				Firefly: settings,
			}
			ports := setupPorts{}

			command := compose.InitCommand(cli.IO{Err: &out}, prompt, true, compose.SetupDomain(ports, ports, ports), cfg)
			s.Require().NoError(command.Run(s.T().Context(), nil))

			s.Contains(out.String(), "keep for the current one")
			s.Contains(out.String(), "ff3 uses FIREFLY_URL from your environment")
			s.Contains(out.String(), "ff3 --config mine about get")
		})
	}
}

func TestFactories(t *testing.T) {
	suite.Run(t, new(FactorySuite))
}
