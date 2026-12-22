//go:build unit

package cli_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/version"
)

const (
	cmdEcho    = "echo"
	cmdVersion = "version"
	cmdHelp    = "help"
)

type CLISuite struct {
	suite.Suite
}

// fakeUsage stands in for the flag documentation that compose provides.
func fakeUsage(w io.Writer, command string) {
	fmt.Fprintf(w, "\n[usage of %q]\n", command)
}

type fixture struct {
	dispatcher *cli.Dispatcher
	stdout     *bytes.Buffer
}

func newFixture(commands ...cli.Command) fixture {
	stdout := &bytes.Buffer{}

	return fixture{dispatcher: cli.New(stdout, fakeUsage, commands...), stdout: stdout}
}

func (s *CLISuite) TestRun() {
	s.Run("runs the named command with its arguments", func() {
		var got []string
		f := newFixture(cli.Command{Name: cmdEcho, Summary: "echo", Run: func(_ context.Context, args []string) error {
			got = args

			return nil
		}})

		err := f.dispatcher.Run(s.T().Context(), cmdEcho, []string{"a", "b"})

		s.Require().NoError(err)
		s.Equal([]string{"a", "b"}, got)
	})

	s.Run("passes the context to the command", func() {
		type key struct{}
		var got any
		f := newFixture(cli.Command{Name: cmdEcho, Summary: "echo", Run: func(ctx context.Context, _ []string) error {
			got = ctx.Value(key{})

			return nil
		}})

		err := f.dispatcher.Run(context.WithValue(s.T().Context(), key{}, "value"), cmdEcho, nil)

		s.Require().NoError(err)
		s.Equal("value", got)
	})

	s.Run("command error is a runtime error with exit code 1", func() {
		f := newFixture(cli.Command{Name: "fail", Summary: "fails", Run: func(context.Context, []string) error {
			return errors.New("boom")
		}})

		err := f.dispatcher.Run(s.T().Context(), "fail", nil)

		s.Require().EqualError(err, "boom")
		s.Require().NotErrorIs(err, apperror.ErrUsage)
	})

	s.Run("no command is a usage error", func() {
		err := newFixture().dispatcher.Run(s.T().Context(), "", nil)

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Require().ErrorIs(err, apperror.ErrUsage)
	})

	s.Run("unknown command is a usage error", func() {
		err := newFixture().dispatcher.Run(s.T().Context(), "nope", nil)

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Contains(err.Error(), `"nope"`)
	})
}

func (s *CLISuite) TestVersion() {
	run := func(opts cli.VersionOptions) string {
		s.T().Helper()
		stdout := &bytes.Buffer{}
		f := cli.New(stdout, fakeUsage, cli.NewVersionCommand(cli.IO{Out: stdout}, opts))
		s.Require().NoError(f.Run(s.T().Context(), cmdVersion, nil))

		return stdout.String()
	}

	s.Run("prints program and build", func() {
		s.Equal("firefly "+version.String()+"\n", run(cli.VersionOptions{}))
	})

	s.Run("short prints the version only", func() {
		s.Equal(version.Version+"\n", run(cli.VersionOptions{Short: true}))
	})
}

func (s *CLISuite) TestHelp() {
	versionCmd := cli.NewVersionCommand(cli.IO{Out: io.Discard}, cli.VersionOptions{})

	s.Run("lists commands and the global flags", func() {
		f := newFixture(versionCmd)

		s.Require().NoError(f.dispatcher.Run(s.T().Context(), cmdHelp, nil))

		out := f.stdout.String()
		s.Contains(out, "Usage: firefly [global flags] <command>")
		s.Contains(out, cmdVersion)
		s.Contains(out, cmdHelp)
		s.Contains(out, `[usage of ""]`)
	})

	s.Run("shows summary and flags of one command", func() {
		f := newFixture(versionCmd)

		s.Require().NoError(f.dispatcher.Run(s.T().Context(), cmdHelp, []string{cmdVersion}))

		out := f.stdout.String()
		s.Contains(out, "Print the version of this build")
		s.Contains(out, `[usage of "version"]`)
	})

	s.Run("unknown command is a usage error", func() {
		err := newFixture(versionCmd).dispatcher.Run(s.T().Context(), cmdHelp, []string{"nope"})

		s.Require().ErrorIs(err, apperror.ErrUsage)
	})

	s.Run("takes at most one argument", func() {
		err := newFixture(versionCmd).dispatcher.Run(s.T().Context(), cmdHelp, []string{cmdVersion, "extra"})

		s.Require().ErrorIs(err, apperror.ErrUsage)
	})
}

func TestCLI(t *testing.T) {
	suite.Run(t, new(CLISuite))
}
