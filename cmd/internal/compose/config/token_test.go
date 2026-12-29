//go:build unit

package config_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// fakeKeychain gives the same answer for every address, and counts the questions.
type fakeKeychain struct {
	port.Keychain

	token string
	err   error
	asked []string
}

func (k *fakeKeychain) Token(_ context.Context, address string) (string, error) {
	k.asked = append(k.asked, address)

	return k.token, k.err
}

type TokenSuite struct {
	suite.Suite
}

// load resolves the settings of a command line with the token "keychain".
func (s *TokenSuite) load(args ...string) config.CLIConfig {
	s.T().Helper()
	cfg, err := config.LoadCLI(append([]string{"--url", "https://f.test", "--token", "keychain"}, args...),
		config.Sources{LookupEnv: func(string) (string, bool) { return "", false }})
	s.Require().NoError(err)
	s.Empty(cfg.Firefly.Token)
	s.True(cfg.Firefly.TokenInKeychain)

	return cfg
}

func (s *TokenSuite) TestLoadToken() {
	s.Run("a command of Firefly III gets the token", func() {
		cfg, keychain := s.load("about", "get"), &fakeKeychain{token: "t0k3n"}

		s.Require().NoError(config.LoadToken(s.T().Context(), &cfg, keychain))

		s.Equal("t0k3n", cfg.Firefly.Token)
		s.False(cfg.Firefly.TokenInKeychain)
		s.Equal([]string{"https://f.test"}, keychain.asked)
	})

	s.Run("a token in the settings does not open the keychain", func() {
		cfg, keychain := config.CLIConfig{Command: "about", Firefly: config.Firefly{Token: "t"}}, &fakeKeychain{}

		s.Require().NoError(config.LoadToken(s.T().Context(), &cfg, keychain))

		s.Equal("t", cfg.Firefly.Token)
		s.Empty(keychain.asked)
	})
}

func (s *TokenSuite) TestErrors() {
	load := func(err error) error {
		cfg := s.load("about", "get")

		return config.LoadToken(s.T().Context(), &cfg, &fakeKeychain{err: err})
	}

	s.Run("a missing token is a wrong setting", func() {
		for want, given := range map[string]error{
			"url is empty; run 'ff3 init', or set FIREFLY_URL or --url": port.ErrURLEmpty,
			"url is not an http or https URL; set FIREFLY_URL or --url": port.ErrURLInvalid,
			"the keychain has no token for x; run 'ff3 init', or set FIREFLY_TOKEN": fmt.Errorf(
				"%w for x", port.ErrTokenNotStored),
			"cannot use the keychain: broken; set FIREFLY_TOKEN, or put the token into the config file": fmt.Errorf(
				"%w: %w", port.ErrKeychain, errors.New("broken")),
		} {
			err := load(given)

			s.Require().ErrorIs(err, apperror.ErrConfig)
			s.Require().ErrorIs(err, given)
			s.Require().EqualError(err, "invalid configuration: "+want)
		}
	})

	s.Run("an interruption is not", func() {
		s.Require().Equal(port.ErrInterrupted, load(port.ErrInterrupted))
	})
}

func TestToken(t *testing.T) {
	suite.Run(t, new(TokenSuite))
}
