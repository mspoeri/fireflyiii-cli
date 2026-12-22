//go:build unit

package compose_test

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/exitcode"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
)

const cfgPath = "/a.yaml"

type RunCLISuite struct {
	suite.Suite
}

func (s *RunCLISuite) run(args []string, vars, files map[string]string) (string, error) {
	s.T().Helper()
	stdout, _, err := s.runIO(args, vars, files, "", false)

	return stdout, err
}

// runIO runs the CLI with the given standard input and returns stdout and stderr.
func (s *RunCLISuite) runIO(
	args []string, vars, files map[string]string, stdin string, stdinIsTerminal bool,
) (string, string, error) {
	s.T().Helper()
	var stdout, stderr bytes.Buffer
	err := compose.RunCLI(s.T().Context(), compose.CLIProcess{
		Args:            args,
		Stdin:           strings.NewReader(stdin),
		StdinIsTerminal: stdinIsTerminal,
		OpenFile: func(name string) (io.ReadCloser, error) {
			content, ok := files[name]
			if !ok {
				return nil, os.ErrNotExist
			}

			return io.NopCloser(strings.NewReader(content)), nil
		},
		LookupEnv: func(key string) (string, bool) {
			v, ok := vars[key]

			return v, ok
		},
		ReadFile: func(path string) ([]byte, error) {
			content, ok := files[path]
			if !ok {
				return nil, os.ErrNotExist
			}

			return []byte(content), nil
		},
		Stdout: &stdout,
		Stderr: &stderr,
	})

	return stdout.String(), stderr.String(), err
}

func (s *RunCLISuite) TestRunCLI() {
	s.Run("runs the version command", func() {
		out, err := s.run([]string{"version"}, nil, nil)

		s.Require().NoError(err)
		s.Contains(out, "firefly ")
	})

	s.Run("version settings reach the command from every source", func() {
		for name, in := range map[string]struct {
			args  []string
			vars  map[string]string
			files map[string]string
		}{
			"flag": {args: []string{"version", "--short"}},
			"env":  {args: []string{"version"}, vars: map[string]string{"FIREFLY_VERSION_SHORT": "true"}},
			"file": {
				args:  []string{"--config", cfgPath, "version"},
				files: map[string]string{cfgPath: "version:\n  short: true\n"},
			},
		} {
			out, err := s.run(in.args, in.vars, in.files)

			s.Require().NoError(err, name)
			s.NotContains(out, "firefly ", name)
		}
	})

	s.Run("help lists the composed commands and the global flags", func() {
		out, err := s.run([]string{"help"}, nil, nil)

		s.Require().NoError(err)
		s.Contains(out, "version")
		s.Contains(out, "Global flags:")
		s.Contains(out, "[env FIREFLY_LOG_LEVEL]")
	})

	s.Run("every help flag shows the same help", func() {
		plain, err := s.run([]string{"help"}, nil, nil)
		s.Require().NoError(err)

		for _, args := range [][]string{{"-h"}, {"--help"}, {"help", "-h"}, {"help", "--help"}, {"help", "-help"}} {
			viaFlag, err := s.run(args, nil, nil)
			s.Require().NoError(err, args)

			s.Equal(plain, viaFlag, args)
		}
	})

	s.Run("command -h shows the command help with its environment variable", func() {
		out, err := s.run([]string{"version", "-h"}, nil, nil)

		s.Require().NoError(err)
		s.Contains(out, "--short")
		s.Contains(out, "[env FIREFLY_VERSION_SHORT]")
	})

	s.Run("debug logs go to stderr and keep stdout to the command output", func() {
		stdout, stderr, err := s.runIO([]string{"--log-level", "debug", "version", "--short"}, nil, nil, "", false)

		s.Require().NoError(err)
		s.Regexp(`^\S+\n$`, stdout)
		s.Contains(stderr, "msg=\"run command\" command=version")
	})

	s.Run("the default log level hides debug logs", func() {
		_, stderr, err := s.runIO([]string{"version"}, nil, nil, "", false)

		s.Require().NoError(err)
		s.Empty(stderr)
	})

	s.Run("usage errors map to exit code 2", func() {
		for name, args := range map[string][]string{
			"no command":      nil,
			"unknown command": {"nope"},
			"unknown flag":    {"--nope", "version"},
		} {
			_, err := s.run(args, nil, nil)

			s.Require().ErrorIs(err, apperror.ErrUsage, name)
			s.Equal(2, exitcode.Of(err), name)
		}
	})

	s.Run("invalid log level is a usage error", func() {
		_, err := s.run([]string{"--log-level", "loud", "version"}, nil, nil)

		s.Require().ErrorIs(err, apperror.ErrInvalidValue)
	})
}

// TestOperations covers what every enabled operation of the Firefly III API has in common.
func (s *RunCLISuite) TestOperations() {
	operations := compose.FireflyAdapter(slog.New(slog.DiscardHandler), config.Firefly{}).Operations()
	if len(operations) == 0 {
		s.T().Skip("no operation is enabled in api/firefly-iii/operations.yaml yet")
	}
	specs := handler.FireflySpecs(operations)
	for i := range specs {
		spec := &specs[i]
		s.Run(spec.Group+" "+spec.Verb, func() {
			help, err := s.run([]string{"help", spec.Group, spec.Verb}, nil, nil)
			s.Require().NoError(err)
			s.Contains(help, "Usage: firefly [global flags] "+spec.Group+" "+spec.Verb+" [flags]")
			s.Contains(help, "\n\n"+spec.Summary+"\n")

			viaFlag, err := s.run([]string{spec.Group, spec.Verb, "-h"}, nil, nil)
			s.Require().NoError(err)
			s.Equal(help, viaFlag)

			group, err := s.run([]string{"help", spec.Group}, nil, nil)
			s.Require().NoError(err)
			s.Contains(group, "\n  "+spec.Verb+" ")

			_, err = s.run([]string{spec.Group, spec.Verb, "--no-such-flag"}, nil, nil)
			s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
		})
	}
}

func TestRun(t *testing.T) {
	suite.Run(t, new(RunCLISuite))
}
