//go:build unit

package version_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/version"
)

type VersionSuite struct {
	suite.Suite
}

func (s *VersionSuite) TestString() {
	s.Run("contains version and commit", func() {
		s.Equal(version.Version+" (commit "+version.Commit+")", version.String())
	})
}

func TestVersion(t *testing.T) {
	suite.Run(t, new(VersionSuite))
}
