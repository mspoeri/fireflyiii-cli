//go:build unit

package domain_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const setupAddress = "https://firefly.test"

// setupFake is every port of the service. It records the changes in their order.
type setupFake struct {
	port.ConnectionTester

	stored   string // empty for no token
	getErr   error
	storeErr error
	// prepareErr and replaceErr are the errors of the file before and after the last step.
	prepareErr, replaceErr error
	probeErr               error

	got []string
}

func (f *setupFake) Token(context.Context, string) (string, error) {
	switch {
	case f.getErr != nil:
		return "", f.getErr
	case f.stored == "":
		return "", port.ErrTokenNotStored
	default:
		return f.stored, nil
	}
}

func (f *setupFake) Store(_ context.Context, address, token string) error {
	f.got = append(f.got, "store "+address+" "+token)

	return f.storeErr
}

func (f *setupFake) Find() (port.ConfigFileInfo, error) {
	return port.ConfigFileInfo{Path: "file"}, nil
}

func (f *setupFake) Save(address, token string, beforeReplace func() error) error {
	if f.prepareErr != nil {
		return f.prepareErr
	}
	f.got = append(f.got, "prepare")
	if err := beforeReplace(); err != nil {
		return err
	}
	if f.replaceErr != nil {
		return f.replaceErr
	}
	f.got = append(f.got, "write "+address+" "+token)

	return nil
}

func (f *setupFake) Check(address, token string) error {
	return errors.New("check " + address + " " + token)
}

func (f *setupFake) Probe(_ context.Context, address string) error {
	f.got = append(f.got, "probe "+address)

	return f.probeErr
}

func (f *setupFake) Version(_ context.Context, address, token string) (string, error) {
	f.got = append(f.got, "version "+address+" "+token)

	return "6.7.23", nil
}

type SetupSuite struct {
	suite.Suite
}

func (s *SetupSuite) setup(fake *setupFake) *domain.Setup {
	s.T().Helper()

	return domain.NewSetup(fake, fake, fake, domain.SetupOptions{StoredToken: "WORD"})
}

func (s *SetupSuite) TestSaveInKeychain() {
	locked := &port.KeychainError{Cause: errors.New("locked")}
	const stored = "store " + setupAddress + " new"
	const written = "write " + setupAddress + " WORD"

	for name, tc := range map[string]struct {
		fake   *setupFake
		answer bool // to the question whether another token may be replaced
		asked  bool
		want   []string
		// wantErr is nil for success. unsure tells that the token may be stored.
		wantErr error
		unsure  bool
	}{
		"no token yet":                {want: []string{"prepare", stored, written}},
		"the same token is not saved": {fake: &setupFake{stored: "new"}, want: []string{"prepare", written}},
		"another token is replaced": {
			fake: &setupFake{stored: "old"}, answer: true, asked: true, want: []string{"prepare", stored, written},
		},
		"another token is kept": {
			fake: &setupFake{stored: "old"}, asked: true, want: []string{"prepare"}, wantErr: domain.ErrOtherToken,
		},
		"the keychain cannot be read": {
			fake: &setupFake{getErr: locked}, want: []string{"prepare"}, wantErr: port.ErrKeychain,
		},
		"the file cannot be prepared": {
			fake:    &setupFake{prepareErr: port.ErrFileUnusable, getErr: errors.New("the keychain was read")},
			wantErr: port.ErrFileUnusable,
		},
		"the keychain refuses": {
			fake: &setupFake{storeErr: locked}, want: []string{"prepare", stored}, wantErr: port.ErrKeychain,
		},
		"the keychain may have saved": {
			fake: &setupFake{storeErr: port.ErrMaybeStored}, want: []string{"prepare", stored},
			wantErr: port.ErrMaybeStored, unsure: true,
		},
		"the file cannot be replaced": {
			fake: &setupFake{replaceErr: port.ErrFileNotReplaced}, want: []string{"prepare", stored},
			wantErr: port.ErrFileNotReplaced,
		},
	} {
		s.Run(name, func() {
			fake, asked := tc.fake, false
			if fake == nil {
				fake = &setupFake{}
			}

			err := s.setup(fake).SaveInKeychain(s.T().Context(), domain.Connection{Address: setupAddress, Token: "new"},
				func() (bool, error) {
					asked = true

					return tc.answer, nil
				})

			if tc.wantErr == nil {
				s.Require().NoError(err)
			} else {
				s.Require().ErrorIs(err, tc.wantErr)
			}
			s.Equal(tc.unsure, errors.Is(err, port.ErrMaybeStored))
			s.Equal(tc.asked, asked)
			s.Equal(tc.want, fake.got)
		})
	}

	s.Run("an error of the question changes nothing", func() {
		fake, want := &setupFake{stored: "old"}, errors.New("cancelled")

		err := s.setup(fake).SaveInKeychain(s.T().Context(), domain.Connection{Address: setupAddress, Token: "new"},
			func() (bool, error) { return true, want })

		s.Require().ErrorIs(err, want)
		s.Equal([]string{"prepare"}, fake.got)
	})
}

func (s *SetupSuite) TestSaveInFile() {
	c := domain.Connection{Address: setupAddress, Token: "new"}

	s.Run("writes the token itself and does not touch the keychain", func() {
		fake := &setupFake{}

		s.Require().NoError(s.setup(fake).SaveInFile(s.T().Context(), c))

		s.Equal([]string{"prepare", "write " + setupAddress + " new"}, fake.got)
	})

	s.Run("an interruption leaves the old file", func() {
		ctx, cancel := context.WithCancel(s.T().Context())
		cancel()
		fake := &setupFake{}

		s.Require().ErrorIs(s.setup(fake).SaveInFile(ctx, c), context.Canceled)

		s.Equal([]string{"prepare"}, fake.got)
	})
}

// TestLeftFile covers that only a file with the token in it is said to have it.
func (s *SetupSuite) TestLeftFile() {
	c := domain.Connection{Address: setupAddress, Token: "new"}
	left := &port.LeftFileError{Path: "file.tmp", Cause: errors.New("denied")}
	fake := &setupFake{replaceErr: errors.Join(port.ErrFileNotReplaced, left)}

	err := s.setup(fake).SaveInKeychain(s.T().Context(), c, nil)
	s.Require().ErrorIs(err, left)
	s.Require().NotErrorIs(err, domain.ErrTokenInFile)

	err = s.setup(fake).SaveInFile(s.T().Context(), c)
	s.Require().ErrorIs(err, left)
	s.Require().ErrorIs(err, port.ErrFileNotReplaced)
	s.Require().ErrorIs(err, domain.ErrTokenInFile)

	fake.replaceErr = port.ErrFileNotReplaced
	s.Require().NotErrorIs(s.setup(fake).SaveInFile(s.T().Context(), c), domain.ErrTokenInFile)
}

func (s *SetupSuite) TestConnect() {
	c := domain.Connection{Address: "a", Token: "t"}

	s.Run("the address is tested before it gets the token", func() {
		fake := &setupFake{}

		version, err := s.setup(fake).Connect(s.T().Context(), c)

		s.Require().NoError(err)
		s.Equal("6.7.23", version)
		s.Equal([]string{"probe a", "version a t"}, fake.got)
	})

	s.Run("another server does not get the token", func() {
		fake := &setupFake{probeErr: port.ErrUnexpected}

		_, err := s.setup(fake).Connect(s.T().Context(), c)

		s.Require().ErrorIs(err, port.ErrUnexpected)
		s.Equal([]string{"probe a"}, fake.got)
	})
}

func (s *SetupSuite) TestCanSaveUntested() {
	setup := s.setup(&setupFake{})
	for _, err := range []error{
		&port.TransportError{Cause: errors.New("refused")}, &port.ResponseError{Kind: port.ErrServer},
	} {
		s.True(setup.CanSaveUntested(err), err)
	}
	for _, kind := range []error{
		port.ErrUnauthorized, port.ErrForbidden, port.ErrNotFound, port.ErrRedirected, port.ErrUnexpected, port.ErrAnswer,
	} {
		s.False(setup.CanSaveUntested(kind), kind)
	}
}

func (s *SetupSuite) TestCanSaveInFile() {
	setup := s.setup(&setupFake{})
	broken := &port.KeychainError{Cause: errors.New("locked")}
	for _, err := range []error{broken, errors.Join(port.ErrMaybeStored, broken), domain.ErrOtherToken} {
		s.True(setup.CanSaveInFile(err), err)
	}
	for _, err := range []error{
		port.ErrInterrupted, errors.Join(port.ErrMaybeStored, port.ErrInterrupted),
		&port.KeychainError{Cause: port.ErrInterrupted}, port.ErrFileUnusable, port.ErrFileNotEditable, port.ErrURLInvalid,
	} {
		s.False(setup.CanSaveInFile(err), err)
	}
}

func (s *SetupSuite) TestPorts() {
	setup := s.setup(&setupFake{stored: "old"})
	c := domain.Connection{Address: "a", Token: "t"}

	file, err := setup.File()
	s.Require().NoError(err)
	s.Equal("file", file.Path)
	token, err := setup.StoredToken(s.T().Context(), "a")
	s.Require().NoError(err)
	s.Equal("old", token)
	s.Require().EqualError(setup.Check(c), "check a t")
	s.Require().NoError(setup.Probe(s.T().Context(), "a"))
}

func TestSetup(t *testing.T) {
	suite.Run(t, new(SetupSuite))
}
