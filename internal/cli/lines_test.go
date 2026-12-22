//go:build unit

package cli_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

type LinesSuite struct {
	suite.Suite
}

// run runs the lines command with the given streams and returns its output.
func (s *LinesSuite) run(in cli.IO, args ...string) (string, string, error) {
	s.T().Helper()
	var out, errOut bytes.Buffer
	in.Out, in.Err = &out, &errOut
	logger := slog.New(slog.NewTextHandler(&errOut, &slog.HandlerOptions{Level: slog.LevelDebug}))

	err := cli.NewLinesCommand(in, logger).Run(s.T().Context(), args)

	return out.String(), errOut.String(), err
}

func (s *LinesSuite) TestCounting() {
	tests := map[string]struct {
		stdin string
		want  string
	}{
		"empty input":                 {"", "0\n"},
		"one line with newline":       {"a\n", "1\n"},
		"last line without newline":   {"a\nb", "2\n"},
		"blank lines count":           {"\n\n\n", "3\n"},
		"several lines":               {"a\nb\nc\n", "3\n"},
		"lines longer than any block": {strings.Repeat("x", 100000) + "\n" + "y\n", "2\n"},
	}
	for name, tt := range tests {
		s.Run(name, func() {
			out, _, err := s.run(cli.IO{In: strings.NewReader(tt.stdin)})

			s.Require().NoError(err)
			s.Equal(tt.want, out)
		})
	}
}

func (s *LinesSuite) TestInputs() {
	files := map[string]string{"a.txt": "1\n2\n", "b.txt": "3"}
	in := func(stdin string) cli.IO { return streams(stdin, false, files, nil) }

	s.Run("standard input", func() {
		out, _, err := s.run(in("x\ny\n"))

		s.Require().NoError(err)
		s.Equal("2\n", out)
	})

	s.Run("files are summed", func() {
		out, _, err := s.run(in(""), "a.txt", "b.txt")

		s.Require().NoError(err)
		s.Equal("3\n", out)
	})

	s.Run("a dash adds standard input", func() {
		out, _, err := s.run(in("x\n"), "a.txt", "-")

		s.Require().NoError(err)
		s.Equal("3\n", out)
	})

	s.Run("a missing file fails without output", func() {
		out, _, err := s.run(in(""), "nope.txt")

		s.Require().Error(err)
		s.Require().NotErrorIs(err, apperror.ErrUsage)
		s.Empty(out)
	})

	s.Run("standard input that is a terminal is a usage error without output", func() {
		out, _, err := s.run(streams("x\n", true, files, nil))

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Empty(out)
	})
}

func (s *LinesSuite) TestStdoutAndStderrAreSeparate() {
	s.Run("the result is on stdout and the log lines are on stderr", func() {
		out, errOut, err := s.run(cli.IO{In: strings.NewReader("a\nb\n")})

		s.Require().NoError(err)
		s.Equal("2\n", out, "stdout carries the result only")
		s.Contains(errOut, "counted lines")
		s.Contains(errOut, "lines=2")
	})
}

func TestLines(t *testing.T) {
	suite.Run(t, new(LinesSuite))
}
