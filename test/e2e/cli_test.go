//go:build e2e

package e2e_test

import (
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

type CLISuite struct {
	suite.Suite
}

func (s *CLISuite) SetupSuite() {
	requireImage(s.T(), envCLIImage)
}

// run executes the CLI image once and removes the container afterwards. A non-nil stdin is piped to the command
// (docker run -i); nil leaves standard input empty.
func (s *CLISuite) run(stdin io.Reader, args ...string) dockerResult {
	s.T().Helper()

	runArgs := []string{"run", "--rm", "--label", e2eLabel}
	if stdin != nil {
		runArgs = append(runArgs, "-i")
	}
	runArgs = append(runArgs, image(s.T(), envCLIImage))
	res, err := dockerStdin(s.T().Context(), stdin, append(runArgs, args...)...)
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
}

func (s *CLISuite) TestLines() {
	counts := map[string]struct{ stdin, want string }{
		"counts newline-terminated lines":      {"a\nb\nc\n", "3\n"},
		"counts a last line without a newline": {"a\nb", "2\n"},
		"counts zero lines of empty input":     {"", "0\n"},
	}
	for name, tc := range counts {
		s.Run(name, func() {
			res := s.run(strings.NewReader(tc.stdin), "lines")

			s.Equal(0, res.exitCode, res.stderr)
			s.Equal(tc.want, res.stdout)
		})
	}

	s.Run("a missing file is a runtime error with exit code 1 and no output", func() {
		res := s.run(nil, "lines", "/nope")

		s.Equal(1, res.exitCode)
		s.Contains(res.stderr, "/nope")
		s.Empty(res.stdout)
	})

	s.Run("debug logs go to stderr only", func() {
		res := s.run(strings.NewReader("x\n"), "--log-level", "debug", "lines")

		s.Equal(0, res.exitCode, res.stderr)
		s.Equal("1\n", res.stdout)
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
