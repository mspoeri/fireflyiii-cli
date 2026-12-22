//go:build unit

package exitcode_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/exitcode"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

type ExitCodeSuite struct {
	suite.Suite
}

func (s *ExitCodeSuite) TestOf() {
	s.Run("nil", func() { s.Equal(0, exitcode.Of(nil)) })
	s.Run("runtime error", func() { s.Equal(1, exitcode.Of(errors.New("boom"))) })
	s.Run("usage error", func() { s.Equal(2, exitcode.Of(apperror.ErrUsage)) })
	s.Run("wrapped child of usage", func() {
		s.Equal(2, exitcode.Of(errors.Join(errors.New("x"), apperror.ErrUnknownKey)))
	})
}

func TestExitCode(t *testing.T) {
	suite.Run(t, new(ExitCodeSuite))
}
