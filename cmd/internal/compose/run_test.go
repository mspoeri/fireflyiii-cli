//go:build unit

package compose_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/exitcode"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

const (
	flagAPIAddr = "--api-addr"
	cfgPath     = "/a.yaml"
	loopbackAny = "127.0.0.1:0"
)

type RunServerSuite struct {
	suite.Suite
}

func (s *RunServerSuite) process(
	args []string, vars, files map[string]string,
) (compose.ServerProcess, *bytes.Buffer, *bytes.Buffer) {
	s.T().Helper()
	stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}

	return compose.ServerProcess{
		Args: args,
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
		Stdout: stdout,
		Stderr: stderr,
	}, stdout, stderr
}

func listenLoopback(t *testing.T) net.Listener {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", loopbackAny)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() {
		if err := ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			t.Errorf("close listener: %v", err)
		}
	})

	return ln
}

func (s *RunServerSuite) TestInvalidInvocation() {
	tests := map[string]struct {
		args  []string
		vars  map[string]string
		files map[string]string
		want  error
	}{
		"unknown flag":        {args: []string{"--nope"}, want: apperror.ErrInvalidFlag},
		"positional argument": {args: []string{"extra"}, want: apperror.ErrUsage},
		"invalid log level":   {args: []string{"--log-level", "loud"}, want: apperror.ErrInvalidValue},
		"invalid log format":  {vars: map[string]string{"FIREFLY_LOG_FORMAT": "xml"}, want: apperror.ErrInvalidValue},
		"invalid address":     {args: []string{flagAPIAddr, "nope"}, want: apperror.ErrInvalidValue},
		"missing config file": {args: []string{"--config", "/missing.yaml"}, want: apperror.ErrConfigFile},
		"unknown key in file": {
			args: []string{"--config", cfgPath}, files: map[string]string{cfgPath: "x: 1\n"}, want: apperror.ErrUnknownKey,
		},
		"negative timeout in file": {
			args:  []string{"--config", cfgPath},
			files: map[string]string{cfgPath: "read-timeout: -1s\n"},
			want:  apperror.ErrInvalidValue,
		},
	}
	for name, tt := range tests {
		s.Run(name, func() {
			p, _, _ := s.process(tt.args, tt.vars, tt.files)

			err := compose.RunServer(s.T().Context(), p)

			s.Require().ErrorIs(err, tt.want)
			s.Equal(2, exitcode.Of(err))
		})
	}
}

func (s *RunServerSuite) TestHelp() {
	s.Run("prints flags with environment names and returns nil", func() {
		p, stdout, stderr := s.process([]string{"-h"}, nil, nil)

		err := compose.RunServer(s.T().Context(), p)

		s.Require().NoError(err)
		s.Contains(stdout.String(), "--api-addr string")
		s.Contains(stdout.String(), "[env FIREFLY_API_ADDR]")
		s.Contains(stdout.String(), "--log-level")
		s.Empty(stderr.String(), "help goes to stdout")
	})
}

func (s *RunServerSuite) TestListen() {
	s.Run("address in use", func() {
		busy := listenLoopback(s.T())
		p, _, _ := s.process([]string{flagAPIAddr, busy.Addr().String(), "--internal-addr", loopbackAny}, nil, nil)

		err := compose.RunServer(s.T().Context(), p)

		s.Require().Error(err)
		s.Contains(err.Error(), "listen api")
		s.Equal(1, exitcode.Of(err))
	})

	s.Run("internal address in use releases the API listener", func() {
		busy := listenLoopback(s.T())
		apiAddr := make(chan net.Addr, 1)
		p, _, _ := s.process([]string{flagAPIAddr, loopbackAny, "--internal-addr", busy.Addr().String()}, nil, nil)
		p.OnListening = func(api, _ net.Addr) { apiAddr <- api }

		err := compose.RunServer(s.T().Context(), p)

		s.Require().Error(err)
		s.Contains(err.Error(), "listen internal")
		s.Empty(apiAddr, "OnListening must not run when a listener failed")
	})
}

func (s *RunServerSuite) TestRun() {
	s.Run("serves with settings from env and file and stops on cancel", func() {
		files := map[string]string{cfgPath: "api-addr: 127.0.0.1:0\nlog-format: text\n"}
		vars := map[string]string{"FIREFLY_INTERNAL_ADDR": loopbackAny, "FIREFLY_SHUTDOWN_TIMEOUT": "5s"}
		p, _, stderr := s.process([]string{"--config", cfgPath, "--log-level", "debug"}, vars, files)
		ctx, cancel := context.WithCancel(s.T().Context())
		p.OnListening = func(api, internal net.Addr) {
			s.NotEqual(api.String(), internal.String())
			cancel()
		}

		done := make(chan error, 1)
		go func() { done <- compose.RunServer(ctx, p) }()

		select {
		case err := <-done:
			s.Require().NoError(err)
		case <-time.After(10 * time.Second):
			s.Fail("RunServer did not return")
		}
		s.Contains(stderr.String(), "msg=serving", "text format from the file")
	})
}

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

	s.Run("lines reads standard input and files and keeps logs off stdout", func() {
		stdout, stderr, err := s.runIO([]string{"--log-level", "debug", "lines"}, nil, nil, "a\nb\n", false)

		s.Require().NoError(err)
		s.Equal("2\n", stdout)
		s.Contains(stderr, "counted lines")

		stdout, _, err = s.runIO([]string{"lines", "x.txt", "-"}, nil, map[string]string{"x.txt": "1\n"}, "2\n", false)

		s.Require().NoError(err)
		s.Equal("2\n", stdout)
	})

	s.Run("-h as the first argument of a command without settings shows its help", func() {
		viaFlag, _, err := s.runIO([]string{"lines", "-h"}, nil, nil, "", true)
		s.Require().NoError(err)
		viaCommand, _, err := s.runIO([]string{"help", "lines"}, nil, nil, "", true)
		s.Require().NoError(err)

		s.Equal(viaCommand, viaFlag)
		s.Contains(viaFlag, "Count the lines")
	})

	s.Run("lines on a terminal without input is a usage error", func() {
		stdout, _, err := s.runIO([]string{"lines"}, nil, nil, "", true)

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Equal(2, exitcode.Of(err))
		s.Empty(stdout)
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

func TestRun(t *testing.T) {
	suite.Run(t, new(RunServerSuite))
	suite.Run(t, new(RunCLISuite))
}
