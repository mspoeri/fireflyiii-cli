package domain

import (
	"context"
	"errors"
	"fmt"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// Connection is an address of Firefly III and a token for it.
type Connection struct {
	Address, Token string
}

// SetupOptions are the settings of [Setup].
type SetupOptions struct {
	// StoredToken is the word that the config file has in place of a token that is in the keychain.
	StoredToken string
}

// Setup tests and saves the connection to a Firefly III.
type Setup struct {
	keychain port.Keychain
	file     port.ConfigWriter
	tester   port.ConnectionTester
	opts     SetupOptions
}

// NewSetup returns the service on top of its ports.
func NewSetup(keychain port.Keychain, file port.ConfigWriter, tester port.ConnectionTester, opts SetupOptions) *Setup {
	return &Setup{keychain: keychain, file: file, tester: tester, opts: opts}
}

// File describes the config file, see [port.ConfigWriter.Find].
func (s *Setup) File() (port.ConfigFileInfo, error) { return s.file.Find() }

// Check is [port.ConnectionTester.Check].
func (s *Setup) Check(c Connection) error { return s.tester.Check(c.Address, c.Token) }

// Probe is [port.ConnectionTester.Probe]. [Setup.Connect] does it too, but a user can see its result before they enter
// the token.
func (s *Setup) Probe(ctx context.Context, address string) error { return s.tester.Probe(ctx, address) }

// Connect tests the connection and returns the version of Firefly III. The token goes only to an address that has just
// passed [Setup.Probe].
func (s *Setup) Connect(ctx context.Context, c Connection) (string, error) {
	if err := s.Probe(ctx, c.Address); err != nil {
		return "", err
	}

	return s.tester.Version(ctx, c.Address, c.Token)
}

// CanSaveUntested tells whether a connection may be saved although its test has failed with err: only if the reason can
// go away by itself.
func (*Setup) CanSaveUntested(err error) bool {
	return errors.Is(err, port.ErrTransport) || errors.Is(err, port.ErrServer)
}

// CanSaveInFile tells whether the token may go into the config file after [Setup.SaveInKeychain] has failed with err:
// only if the keychain cannot be used or keeps another token, but not if the user has ended the wait for it.
func (*Setup) CanSaveInFile(err error) bool {
	return !errors.Is(err, port.ErrInterrupted) && (errors.Is(err, port.ErrKeychain) || errors.Is(err, ErrOtherToken))
}

// StoredToken returns the token for address from the keychain.
func (s *Setup) StoredToken(ctx context.Context, address string) (string, error) {
	return s.keychain.Token(ctx, address)
}

// SaveInKeychain saves the token in the keychain, and the address in the config file. replace is asked before another
// token for the same address is replaced; if it returns false, the error is [ErrOtherToken].
//
// The keychain is read and changed only when the file is ready, so that a problem with the file comes before a
// question of the system or of replace, and changes nothing. After that, an error that matches [port.ErrMaybeStored] or
// [port.ErrFileNotReplaced] leaves the token in the keychain, perhaps or for sure. The old file is then still valid.
func (s *Setup) SaveInKeychain(ctx context.Context, c Connection, replace func() (bool, error)) error {
	return s.file.Save(c.Address, s.opts.StoredToken, func() error {
		stored, err := s.keychain.Token(ctx, c.Address)
		switch {
		case errors.Is(err, port.ErrTokenNotStored): // go on
		case err != nil:
			return err
		case stored == c.Token:
			return nil
		default:
			if ok, err := replace(); err != nil {
				return err
			} else if !ok {
				return ErrOtherToken
			}
		}

		return s.keychain.Store(ctx, c.Address, c.Token)
	})
}

// SaveInFile saves the address and the token in the config file. A [port.LeftFileError] comes with [ErrTokenInFile].
func (s *Setup) SaveInFile(ctx context.Context, c Connection) error {
	err := s.file.Save(c.Address, c.Token, func() error {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("save the token: %w", err)
		}

		return nil
	})
	if _, ok := errors.AsType[*port.LeftFileError](err); ok {
		return fmt.Errorf("%w; %w", err, ErrTokenInFile)
	}

	return err
}
