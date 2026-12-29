//go:build unit

package port_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

type KeychainErrorsSuite struct {
	suite.Suite
}

func (s *KeychainErrorsSuite) TestKeychainError() {
	cause := errors.New("locked")
	err := &port.KeychainError{Cause: cause}

	s.Require().EqualError(err, "cannot use the keychain: locked")
	s.Require().ErrorIs(err, port.ErrKeychain)
	s.Require().ErrorIs(err, cause)
}

func TestKeychainErrors(t *testing.T) {
	suite.Run(t, new(KeychainErrorsSuite))
}
