//go:build unit

package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

// ParseEnvSuite covers the errors of parseEnv.
type ParseEnvSuite struct {
	suite.Suite
}

func (s *ParseEnvSuite) TestParseEnv() {
	s.Run("duration", func() {
		var d time.Duration

		s.Require().NoError(parseEnv("90s", &d))
		s.Equal(90*time.Second, d)
	})

	s.Run("invalid duration names the value", func() {
		var d time.Duration

		err := parseEnv("soon", &d)

		s.Require().Error(err)
		s.Contains(err.Error(), `"soon"`)
	})

	s.Run("invalid bool says what is expected", func() {
		var b bool

		s.Require().EqualError(parseEnv("yes", &b), `parse "yes": expected true or false`)
	})

	s.Run("unsupported type", func() {
		var n int

		s.Require().ErrorIs(parseEnv("1", &n), errUnsupportedType)
	})
}

func TestParseEnv(t *testing.T) {
	suite.Run(t, new(ParseEnvSuite))
}
