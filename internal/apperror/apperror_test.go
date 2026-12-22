//go:build unit

package apperror_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

type ErrorsSuite struct {
	suite.Suite
}

func (s *ErrorsSuite) TestHierarchy() {
	tests := map[string]struct {
		err     error
		parents []error
	}{
		"invalid flag":  {apperror.ErrInvalidFlag, []error{apperror.ErrUsage}},
		"config":        {apperror.ErrConfig, []error{apperror.ErrUsage}},
		"config file":   {apperror.ErrConfigFile, []error{apperror.ErrConfig, apperror.ErrUsage}},
		"unknown key":   {apperror.ErrUnknownKey, []error{apperror.ErrConfigFile, apperror.ErrConfig, apperror.ErrUsage}},
		"invalid value": {apperror.ErrInvalidValue, []error{apperror.ErrConfig, apperror.ErrUsage}},
	}
	for name, tt := range tests {
		s.Run(name, func() {
			for _, parent := range tt.parents {
				s.Require().ErrorIs(tt.err, parent)
			}
		})
	}

	s.Run("siblings do not match", func() {
		s.Require().NotErrorIs(apperror.ErrInvalidFlag, apperror.ErrConfig)
		s.Require().NotErrorIs(apperror.ErrInvalidValue, apperror.ErrConfigFile)
	})
}

func (s *ErrorsSuite) TestMessagesAreSingleLine() {
	s.Equal("unknown key", apperror.ErrUnknownKey.Error())
	s.Equal("invalid flag", apperror.ErrInvalidFlag.Error())
}

func TestErrors(t *testing.T) {
	suite.Run(t, new(ErrorsSuite))
}
