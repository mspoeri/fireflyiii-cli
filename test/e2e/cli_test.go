//go:build e2e

package e2e_test

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type CLISuite struct {
	suite.Suite
}

func (s *CLISuite) SetupSuite() {
	requireImage(s.T(), envCLIImage)
}

// run executes the CLI image once with standard input empty and the environment variables env set in the container,
// and removes the container afterwards.
func (s *CLISuite) run(env map[string]string, args ...string) dockerResult {
	s.T().Helper()

	return runContainer(s.T(), setting(s.T(), envCLIImage), containerOptions{env: env}, args...)
}

func (s *CLISuite) TestCommands() {
	s.Run("version prints the version line and exits 0", func() {
		res := s.run(nil, "version")

		s.Equal(0, res.exitCode, res.stderr)
		s.Regexp(`^ff3 \S+ \(commit \S+\)\n$`, res.stdout)
	})
}

func (s *CLISuite) TestImage() {
	s.Run("the image is configured to run as a non-root user", func() {
		user := mustDocker(s.T(), "image", "inspect", "-f", "{{.Config.User}}", setting(s.T(), envCLIImage))

		s.Equal(nonRootUser, user)
	})
}

func TestCLISuite(t *testing.T) {
	suite.Run(t, new(CLISuite))
}
