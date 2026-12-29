//go:build unit

package compose_test

import (
	"context"
	"io"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/suite"
	"github.com/zalando/go-keyring"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/exitcode"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const runtimeDir = "/run/user/1000"

// KeychainSuite runs a command whose token is in a keychain of the test. Which token arrives at a server is covered by
// KeychainWireSuite.
type KeychainSuite struct {
	suite.Suite

	// opened holds the service and the account of every look into the keychain.
	opened []string
	// entries is the keychain: the tokens by account.
	entries map[string]string
}

func (s *KeychainSuite) SetupSubTest() { s.opened, s.entries = nil, nil }

// about runs `ff3 about get` with the token "keychain" from the config file. files are the files of the system.
func (s *KeychainSuite) about(ctx context.Context, dir string, vars map[string]string, files ...string) error {
	s.T().Helper()
	vars["FIREFLY_CONFIG"] = cfgPath
	if vars["FIREFLY_URL"] == "" {
		vars["FIREFLY_URL"] = "https://Firefly.test/"
	}

	return compose.RunCLI(ctx, &compose.CLIProcess{
		Args: []string{"about", "get"},
		LookupEnv: func(key string) (string, bool) {
			v, ok := vars[key]

			return v, ok
		},
		ReadFile: func(string) ([]byte, error) { return []byte("token: keychain\n"), nil },
		StatFile: func(name string) (fs.FileInfo, error) {
			system := fstest.MapFS{}
			for _, file := range files {
				system[strings.TrimPrefix(file, "/")] = &fstest.MapFile{}
			}

			return system.Stat(strings.TrimPrefix(name, "/"))
		},
		GetSecret: func(service, account string) (string, error) {
			s.opened = append(s.opened, service+" "+account)

			if token, ok := s.entries[account]; ok {
				return token, nil
			}

			return "", keyring.ErrNotFound
		},
		RuntimeDir: dir,
		Stdout:     io.Discard,
		Stderr:     io.Discard,
	})
}

// TestSessionBus covers that the keychain gets what it needs to find the bus.
func (s *KeychainSuite) TestSessionBus() {
	s.Run("the keychain is opened with a bus", func() {
		for _, err := range []error{
			s.about(s.T().Context(), runtimeDir, map[string]string{"DBUS_SESSION_BUS_ADDRESS": "unix:path=/x"}),
			s.about(s.T().Context(), runtimeDir, map[string]string{}, runtimeDir+"/bus"),
		} {
			s.Require().EqualError(err, "invalid configuration: the keychain has no token for https://firefly.test; "+
				"run 'ff3 init', or set FIREFLY_TOKEN")
			s.Equal(2, exitcode.Of(err))
		}
		s.Equal([]string{"ff3 https://firefly.test", "ff3 https://firefly.test"}, s.opened)
	})

	s.Run("the keychain is not opened without a bus", func() {
		err := s.about(s.T().Context(), runtimeDir, map[string]string{})

		s.Require().EqualError(err, "invalid configuration: cannot use the keychain: there is no D-Bus session; "+
			"set FIREFLY_TOKEN, or put the token into the config file")
		s.Equal(2, exitcode.Of(err))
		s.Empty(s.opened)
	})
}

func (s *KeychainSuite) TestToken() {
	const closed = "http://127.0.0.1:1" // nothing listens there
	s.Run("the token is checked like any other", func() {
		s.entries = map[string]string{closed: "a\nb"}

		err := s.about(s.T().Context(), "", map[string]string{"FIREFLY_URL": closed})

		s.Require().ErrorIs(err, port.ErrTokenInvalid)
	})

	s.Run("the request is sent", func() {
		s.entries = map[string]string{closed: "t"}

		err := s.about(s.T().Context(), "", map[string]string{"FIREFLY_URL": closed})

		s.Require().ErrorIs(err, port.ErrTransport)
		s.Len(s.opened, 1)
	})
}

func (s *KeychainSuite) TestInterrupted() {
	s.Run("an interruption is no wrong setting", func() {
		ctx, cancel := context.WithCancel(s.T().Context())
		cancel()

		err := s.about(ctx, "", map[string]string{})

		s.Require().EqualError(err, "interrupted while waiting for the keychain")
		s.Equal(1, exitcode.Of(err))
		s.Empty(s.opened)
	})
}

func TestKeychain(t *testing.T) {
	suite.Run(t, new(KeychainSuite))
}
