//go:build unit

package keychain_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"github.com/zalando/go-keyring"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/keychain"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const address = "https://firefly.test"

// exitError is the error of a program that has ended with this code.
type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

func (e exitError) ExitCode() int { return int(e) }

// withPassword returns the address of host with a user name and a password.
func withPassword(host string) string {
	return (&url.URL{Scheme: "https", User: url.UserPassword("me", "secret"), Host: host}).String()
}

// reading returns the keychain of a system that needs no session bus.
func reading(get keychain.Get) *keychain.Keychain { return keychain.New(&keychain.Options{Get: get}) }

// storing returns a keychain that cannot be read.
func storing(set keychain.Set) *keychain.Keychain {
	return keychain.New(&keychain.Options{
		Get: func(string, string) (string, error) { return "", errors.New("not expected") }, Set: set,
	})
}

var _ port.Keychain = (*keychain.Keychain)(nil)

type KeychainSuite struct {
	suite.Suite
}

func (s *KeychainSuite) TestToken() {
	var service string
	store := reading(func(name, _ string) (string, error) {
		service = name

		return "t0k3n", nil
	})

	token, err := store.Token(s.T().Context(), address)

	s.Require().NoError(err)
	s.Equal("t0k3n", token)
	s.Equal("ff3", service)
}

// TestAccount covers the name of the entry. Two addresses with the same name share a token.
func (s *KeychainSuite) TestAccount() {
	for given, want := range map[string]string{
		"https://firefly.example.com":          "https://firefly.example.com",
		"https://firefly.example.com/":         "https://firefly.example.com",
		"HTTPS://Firefly.Example.COM//":        "https://firefly.example.com",
		"https://firefly.example.com:443/":     "https://firefly.example.com",
		"https://firefly.example.com:/":        "https://firefly.example.com",
		"https://firefly.example.com:80":       "https://firefly.example.com:80",
		"https://firefly.example.com:8443":     "https://firefly.example.com:8443",
		"http://firefly.example.com":           "http://firefly.example.com",
		"http://firefly.example.com:80":        "http://firefly.example.com",
		"http://firefly.example.com:443":       "http://firefly.example.com:443",
		withPassword("firefly.example"):        "https://firefly.example",
		"https://firefly.example/My%2FMoney/":  "https://firefly.example/My%2FMoney",
		"http://[2001:DB8::1]":                 "http://[2001:db8::1]",
		"http://[2001:db8::1]:80/a":            "http://[2001:db8::1]/a",
		"http://[2001:db8::1]:8080":            "http://[2001:db8::1]:8080",
		"https://firefly.example.com/firefly/": "https://firefly.example.com/firefly",
	} {
		var account string
		store := reading(func(_, name string) (string, error) {
			account = name

			return "t", nil
		})

		_, err := store.Token(s.T().Context(), given)

		s.Require().NoError(err, given)
		s.Equal(want, account, given)
	}
}

func (s *KeychainSuite) TestInvalidAddress() {
	store := reading(func(string, string) (string, error) { return "", errors.New("opened") })

	for given, want := range map[string]error{
		"": port.ErrURLEmpty, "firefly.test": port.ErrURLInvalid, "https://%zz": port.ErrURLInvalid,
		"https://": port.ErrURLInvalid, "ftp://firefly.test": port.ErrURLInvalid,
	} {
		_, err := store.Token(s.T().Context(), given)

		s.Require().Equal(want, err, given)
	}
}

func (s *KeychainSuite) TestErrors() {
	for name, tc := range map[string]struct {
		err  error
		kind error
		want string
	}{
		"no entry": {
			keyring.ErrNotFound, port.ErrTokenNotStored, "the keychain has no token for https://firefly.test",
		},
		"another error": {errors.New("broken"), port.ErrKeychain, "cannot use the keychain: broken"},
		"another exit code": {
			exitError(51), port.ErrKeychain, "cannot use the keychain: exit status 51",
		},
		"locked without a dialog": {
			fmt.Errorf("run: %w", exitError(36)), port.ErrKeychain,
			"cannot use the keychain: it is locked, and the system cannot ask for the password here",
		},
		"cancelled dialog": {
			exitError(128), port.ErrKeychain, "cannot use the keychain: the request of the system was cancelled",
		},
		"ended by the signal of Ctrl-C": {
			exitError(-1), port.ErrInterrupted, "interrupted while waiting for the keychain",
		},
	} {
		s.Run(name, func() {
			store := reading(func(string, string) (string, error) { return "half a token", tc.err })

			token, err := store.Token(s.T().Context(), withPassword("firefly.test"))

			s.Require().ErrorIs(err, tc.kind)
			s.Require().EqualError(err, tc.want)
			s.Empty(token)
		})
	}
}

func (s *KeychainSuite) TestSessionBus() {
	const dir = "/run/user/1000"
	token := func(runtimeDir, bus string, files ...string) error {
		_, err := keychain.New(&keychain.Options{
			Get:        func(string, string) (string, error) { return "t", nil },
			RuntimeDir: runtimeDir,
			SessionBus: bus,
			StatFile: func(name string) (fs.FileInfo, error) {
				system := fstest.MapFS{}
				for _, file := range files {
					system[strings.TrimPrefix(file, "/")] = &fstest.MapFile{}
				}

				return system.Stat(strings.TrimPrefix(name, "/"))
			},
		}).Token(s.T().Context(), address)

		return err
	}

	s.Run("the keychain is opened", func() {
		s.Require().NoError(token("", ""), "on a system that needs no bus")
		s.Require().NoError(token(dir, "unix:path=/x"), "with the address of the bus")
		s.Require().NoError(token(dir, "", dir+"/bus"), "with the bus of the user")
		s.Require().NoError(token(dir, "", dir+"/dbus-session"), "with a file that has the address")
		s.Require().NoError(token(dir, "autolaunch:", dir+"/bus"), "with a bus that runs, though a new one is asked for")
	})

	s.Run("the keychain is not opened without a bus", func() {
		for _, bus := range []string{"", "autolaunch:"} {
			err := token(dir, bus, "/run/user/1/bus")

			s.Require().ErrorIs(err, port.ErrKeychain)
			s.Require().EqualError(err, "cannot use the keychain: there is no D-Bus session")
		}
	})
}

func (s *KeychainSuite) TestInterrupted() {
	s.Run("before the keychain is opened", func() {
		ctx, cancel := context.WithCancel(s.T().Context())
		cancel()
		opened := false
		store := reading(func(string, string) (string, error) {
			opened = true

			return "t", nil
		})

		_, err := store.Token(ctx, address)

		s.Require().ErrorIs(err, port.ErrInterrupted)
		s.False(opened)
	})

	s.Run("together with the keychain", func() {
		ctx, cancel := context.WithCancel(s.T().Context())
		store := reading(func(string, string) (string, error) {
			cancel()

			return "", errors.New("broken")
		})

		_, err := store.Token(ctx, address)

		s.Require().ErrorIs(err, port.ErrInterrupted)
	})
}

// waiting calls check in a bubble of synctest with a keychain that does not answer before the end of the bubble.
func waiting(t *testing.T, check func(t *testing.T, store *keychain.Keychain)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		end := make(chan struct{})
		defer close(end)
		check(t, keychain.New(&keychain.Options{
			Get: func(string, string) (string, error) {
				<-end

				return "late", nil
			},
			Set: func(string, string, string) error {
				<-end

				return nil
			},
		}))
	})
}

func (s *KeychainSuite) TestNoAnswer() {
	waiting(s.T(), func(t *testing.T, store *keychain.Keychain) {
		t.Helper()
		started := time.Now()

		token, err := store.Token(t.Context(), address)

		require.EqualError(t, err, "cannot use the keychain: no answer within a minute")
		require.ErrorIs(t, err, port.ErrKeychain)
		require.Empty(t, token)
		require.Equal(t, time.Minute, time.Since(started))
	})
}

func (s *KeychainSuite) TestInterruptedWait() {
	waiting(s.T(), func(t *testing.T, store *keychain.Keychain) {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)
		started := time.Now()

		_, err := store.Token(ctx, address)

		require.ErrorIs(t, err, port.ErrInterrupted)
		require.Equal(t, time.Second, time.Since(started))
	})
}

func (s *KeychainSuite) TestStore() {
	s.Run("saves the token under the address", func() {
		var got []string
		store := keychain.New(&keychain.Options{
			Get: func(service, account string) (string, error) {
				s.Equal([]string{"ff3", address}, []string{service, account})

				return got[2], nil
			},
			Set: func(service, account, token string) error {
				got = []string{service, account, token}

				return nil
			},
		})

		s.Require().NoError(store.Store(s.T().Context(), withPassword("Firefly.test")+"/", "t0k3n"))

		s.Equal([]string{"ff3", address, "t0k3n"}, got)
	})

	for name, tc := range map[string]struct {
		err    error
		want   string
		unsure bool
	}{
		"refused": {err: keyring.ErrSetDataTooBig, want: "cannot use the keychain: data passed to Set was too big"},
		"cancelled dialog": {
			err: exitError(128), want: "cannot use the keychain: the request of the system was cancelled",
		},
		"ended by the signal of Ctrl-C": {
			err: exitError(-1), unsure: true,
			want: "the keychain may have stored the token: interrupted while waiting for the keychain",
		},
	} {
		s.Run(name, func() {
			err := storing(func(string, string, string) error { return tc.err }).Store(s.T().Context(), address, "t0k3n")

			s.Require().EqualError(err, tc.want)
			s.Equal(tc.unsure, errors.Is(err, port.ErrMaybeStored))
		})
	}

	s.Run("an invalid address", func() {
		err := storing(func(string, string, string) error { return nil }).Store(s.T().Context(), "firefly.test", "t0k3n")

		s.Require().ErrorIs(err, port.ErrURLInvalid)
	})

	s.Run("nothing is stored after an interruption", func() {
		ctx, cancel := context.WithCancel(s.T().Context())
		cancel()

		err := storing(func(string, string, string) error { return nil }).Store(ctx, address, "t0k3n")

		s.Require().ErrorIs(err, port.ErrInterrupted)
		s.Require().NotErrorIs(err, port.ErrMaybeStored)
	})
}

// TestNotKept covers a system that reports success after the user has refused to save.
func (s *KeychainSuite) TestNotKept() {
	const notKept = "the keychain may have stored the token: cannot use the keychain: it did not keep the token"
	for name, tc := range map[string]struct {
		stored string
		err    error
		want   string
	}{
		"no token":    {err: keyring.ErrNotFound, want: notKept},
		"another one": {stored: "old", want: notKept},
		"no answer to the question": {
			err: errors.New("broken"), want: "the keychain may have stored the token: cannot use the keychain: broken",
		},
	} {
		s.Run(name, func() {
			err := keychain.New(&keychain.Options{
				Get: func(string, string) (string, error) { return tc.stored, tc.err },
				Set: func(string, string, string) error { return nil },
			}).Store(s.T().Context(), address, "t0k3n")

			s.Require().EqualError(err, tc.want)
			s.Require().ErrorIs(err, port.ErrMaybeStored)
			s.Require().ErrorIs(err, port.ErrKeychain)
		})
	}
}

func (s *KeychainSuite) TestStoreNoAnswer() {
	waiting(s.T(), func(t *testing.T, store *keychain.Keychain) {
		t.Helper()
		started := time.Now()

		err := store.Store(t.Context(), address, "t0k3n")

		require.ErrorIs(t, err, port.ErrMaybeStored)
		require.ErrorIs(t, err, port.ErrKeychain)
		require.Equal(t, time.Minute, time.Since(started))
	})
}

func (s *KeychainSuite) TestStoreInterrupted() {
	waiting(s.T(), func(t *testing.T, store *keychain.Keychain) {
		t.Helper()
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(time.Second, cancel)

		err := store.Store(ctx, address, "t0k3n")

		require.ErrorIs(t, err, port.ErrMaybeStored)
		require.ErrorIs(t, err, port.ErrInterrupted)
	})
}

func TestKeychain(t *testing.T) {
	suite.Run(t, new(KeychainSuite))
}
