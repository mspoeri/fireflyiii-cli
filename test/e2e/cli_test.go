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

	runArgs := make([]string, 0, 5+2*len(env)+len(args))
	runArgs = append(runArgs, "run", "--rm", "--label", e2eLabel)
	for k, v := range env {
		runArgs = append(runArgs, "-e", k+"="+v)
	}
	runArgs = append(runArgs, image(s.T(), envCLIImage))
	runArgs = append(runArgs, args...)
	res, err := docker(s.T().Context(), runArgs...)
	s.Require().NoError(err)

	return res
}

func (s *CLISuite) TestCommands() {
	s.Run("version prints the version line and exits 0", func() {
		res := s.run(nil, "version")

		s.Equal(0, res.exitCode, res.stderr)
		s.Regexp(`^firefly \S+ \(commit \S+\)\n$`, res.stdout)
	})

	s.Run("version --short prints the version only", func() {
		res := s.run(nil, "version", "--short")

		s.Equal(0, res.exitCode, res.stderr)
		s.Regexp(`^\S+\n$`, res.stdout)
	})

	s.Run("help exits 0 and lists the commands", func() {
		res := s.run(nil, "help")

		s.Equal(0, res.exitCode, res.stderr)
		s.Contains(res.stdout, "Usage: firefly")
		s.Contains(res.stdout, "version")
	})

	s.Run("an unknown command is a usage error with exit code 2", func() {
		res := s.run(nil, "nope")

		s.Equal(2, res.exitCode)
		s.Contains(res.stderr, "nope")
	})

	s.Run("no command is a usage error with exit code 2", func() {
		res := s.run(nil)

		s.Equal(2, res.exitCode)
	})

	s.Run("debug logs go to stderr only", func() {
		res := s.run(nil, "--log-level", "debug", "version", "--short")

		s.Equal(0, res.exitCode, res.stderr)
		s.Regexp(`^\S+\n$`, res.stdout)
		s.Contains(res.stderr, "run command")
	})

	s.Run("settings come from FIREFLY_ environment variables", func() {
		res := s.run(nil, "version")
		short := s.run(map[string]string{"FIREFLY_VERSION_SHORT": "true"}, "version")

		s.Equal(0, short.exitCode, short.stderr)
		s.Regexp(`^\S+\n$`, short.stdout)
		s.NotEqual(res.stdout, short.stdout)
	})
}

func (s *CLISuite) TestImage() {
	s.Run("the image is configured to run as a non-root user", func() {
		user := mustDocker(s.T(), "image", "inspect", "-f", "{{.Config.User}}", image(s.T(), envCLIImage))

		s.Equal(nonRootUser, user)
	})
}

func TestCLISuite(t *testing.T) {
	suite.Run(t, new(CLISuite))
}
