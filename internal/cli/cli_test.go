//go:build unit

package cli_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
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
func fakeUsage(w io.Writer, command, verb string) {
	fmt.Fprintf(w, "\n[usage of %q]\n", strings.TrimSpace(command+" "+verb))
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

	s.Run("the value of a flag in place of a command is not shown", func() {
		err := newFixture().dispatcher.Run(s.T().Context(), cmdHelp, []string{"--token=a"})

		s.Require().EqualError(err, `usage error: unknown command "--token=", see 'ff3 help'`)
		s.Require().EqualError(cli.UnknownVerbError("accounts", "--token=a"),
			`usage error: unknown command "accounts --token=", see 'ff3 help accounts'`)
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
		s.Equal("ff3 "+version.String()+"\n", run(cli.VersionOptions{}))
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
		s.Contains(out, "Usage: ff3 [global flags] <command>")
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

	s.Run("a command without verbs takes no second argument", func() {
		err := newFixture(versionCmd).dispatcher.Run(s.T().Context(), cmdHelp, []string{cmdVersion, "extra"})

		s.Require().ErrorIs(err, apperror.ErrUsage)
	})
}

func (s *CLISuite) TestGroupHelp() {
	group := cli.Command{Name: "accounts", Summary: "all about accounts", Verbs: []string{"get", "list"}}
	help := func(args ...string) (string, error) {
		s.T().Helper()
		f := newFixture(group)
		err := f.dispatcher.Run(s.T().Context(), cmdHelp, args)

		return f.stdout.String(), err
	}

	s.Run("the overview aligns the summaries", func() {
		out, err := help()

		s.Require().NoError(err)
		s.Contains(out, "\n  accounts all about accounts\n  help     Show help")
	})

	s.Run("a group shows its usage", func() {
		out, err := help("accounts")

		s.Require().NoError(err)
		s.Equal("Usage: ff3 [global flags] accounts <verb> [flags] [args]\n\nall about accounts\n"+
			"\n[usage of \"accounts\"]\n\nRun 'ff3 help accounts <verb>' for the flags of a verb.\n", out)
	})

	s.Run("a verb shows the text of the usage function only", func() {
		out, err := help("accounts", "get")

		s.Require().NoError(err)
		s.Equal("\n[usage of \"accounts get\"]\n", out)
	})

	s.Run("an unknown verb is a usage error", func() {
		_, err := help("accounts", "frob")

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Require().EqualError(err, `usage error: unknown command "accounts frob", see 'ff3 help accounts'`)
	})

	s.Run("a third argument is a usage error", func() {
		_, err := help("accounts", "get", "extra")

		s.Require().ErrorIs(err, apperror.ErrUsage)
	})
}

func (s *CLISuite) TestOperationSpec() {
	for name, in := range map[string]struct {
		body    cli.BodyKind
		results []cli.ResultKind
		want    bool
	}{
		"JSON in and out":   {cli.BodyJSON, []cli.ResultKind{cli.ResultJSON}, true},
		"nothing":           {cli.BodyNone, []cli.ResultKind{cli.ResultEmpty}, true},
		"upload":            {cli.BodyBinary, []cli.ResultKind{cli.ResultEmpty}, false},
		"download":          {cli.BodyNone, []cli.ResultKind{cli.ResultBinary}, false},
		"JSON or form text": {cli.BodyNone, []cli.ResultKind{cli.ResultBinary, cli.ResultJSON}, true},
	} {
		s.Run("batch mode: "+name, func() {
			s.Equal(in.want, (&cli.OperationSpec{Body: in.body, Results: in.results}).Batch())
		})
	}
}

func (s *CLISuite) TestTool() {
	s.False((&cli.OperationSpec{Tool: true, Results: []cli.ResultKind{cli.ResultJSON}}).Batch(), "no batch mode")
}

func (s *CLISuite) TestShownArg() {
	for arg, want := range map[string]string{
		"--token=a": "--token=", "-token=a": "-token=", "--=x": "--=", "--a=b=c": "--a=",
		"--token a": "--token", "--token\ta=b": "--token", "--token\na": "--token", "--token\u00a0a": "--token",
		"--token= a": "--token=", " \n--token a": "--token", " a": " a", "a --b": "a --b", "- a": "-",
		"--x": "--x", "-5": "-5", "-": "-", "--": "--", "a=b": "a=b", "": "",
	} {
		s.Equal(want, cli.ShownArg(arg), arg)
	}
}

func TestCLI(t *testing.T) {
	suite.Run(t, new(CLISuite))
}
