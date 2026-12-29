//go:build unit

package cli_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

type PromptSuite struct {
	suite.Suite

	out bytes.Buffer
	// calls are the calls of the raw mode, in their order.
	calls []string
}

func (s *PromptSuite) SetupTest() {
	s.out.Reset()
	s.calls = nil
}

func (s *PromptSuite) raw() (func() error, error) {
	s.calls = append(s.calls, "raw")

	return func() error {
		s.calls = append(s.calls, "restore")

		return nil
	}, nil
}

func (s *PromptSuite) prompt(in io.Reader) *cli.Prompt {
	s.T().Helper()

	return cli.NewPrompt(in, &s.out, s.raw)
}

// silent is a terminal at which nobody types until the test ends.
func (s *PromptSuite) silent() io.Reader {
	s.T().Helper()
	r, w := io.Pipe()
	s.T().Cleanup(func() { s.NoError(w.Close()) })

	return r
}

func (s *PromptSuite) TestLine() {
	s.Run("returns one line after the other, also if both were typed ahead", func() {
		prompt := s.prompt(strings.NewReader("  first \r\nsecond\n"))

		first, err := prompt.Line(s.T().Context(), "1? ")
		s.Require().NoError(err)
		second, err := prompt.Line(s.T().Context(), "2? ")
		s.Require().NoError(err)

		s.Equal("first", first)
		s.Equal("second", second)
		s.Equal("1? 2? ", s.out.String())
		s.Empty(s.calls)
	})

	s.Run("the end of the input cancels, also behind a part of a line", func() {
		_, err := s.prompt(iotest.DataErrReader(strings.NewReader("part"))).Line(s.T().Context(), "? ")

		s.Require().ErrorIs(err, cli.ErrCancelled)
	})

	s.Run("another error of the terminal is returned", func() {
		want := errors.New("broken")

		_, err := s.prompt(iotest.ErrReader(want)).Line(s.T().Context(), "? ")

		s.Require().ErrorIs(err, want)
		s.Require().NotErrorIs(err, cli.ErrCancelled)
	})
}

func (s *PromptSuite) TestConfirm() {
	for answer, want := range map[string]bool{
		"y": true, "Y": true, "yes": true, "YES": true, "": false, "n": false, "no": false, "yikes": false,
	} {
		s.Run("answer "+answer, func() {
			s.out.Reset()

			got, err := s.prompt(strings.NewReader(answer+"\n")).Confirm(s.T().Context(), "Sure?")

			s.Require().NoError(err)
			s.Equal(want, got)
			s.Equal("Sure? [y/N] ", s.out.String())
		})
	}

	s.Run("no answer is an error", func() {
		_, err := s.prompt(strings.NewReader("")).Confirm(s.T().Context(), "Sure?")

		s.Require().ErrorIs(err, cli.ErrCancelled)
	})
}

func (s *PromptSuite) TestSecret() {
	long := strings.Repeat("x", 1600) // more than a terminal takes for a line on macOS
	for name, input := range map[string]string{
		"pasted":                        pasteOf(long) + "\r",
		"pasted with line breaks after": pasteOf("\r\n "+long+" \n\r\n") + "\r",
		"pasted in two parts":           pasteOf(long[:9]) + pasteOf(long[9:]) + "\n",
		"edited":                        "ab\x15y\x7f\x08\x01\x1b[A\x1bb" + pasteOf(long) + "\r",
		"several lines first":           pasteOf("abc\rdef\r") + "\r" + pasteOf(long) + "\r",
		"Escape at the end of the text": "\x1b[200~" + long + "\x1b\x1b[201~\r",
		"Enter alone first":             "\r\r" + pasteOf(long) + "\r",
	} {
		s.Run(name, func() {
			s.SetupTest()

			secret, err := s.prompt(strings.NewReader(input)).Secret(s.T().Context(), "Token: ")

			s.Require().NoError(err)
			s.Equal(long, secret)
			s.Contains(s.out.String(), "Token: ")
			s.NotContains(s.out.String(), "x")
			s.Equal([]string{"raw", "restore"}, s.calls)
		})
	}

	for name, input := range map[string]string{
		"Ctrl-C": "abc\x03", "Ctrl-D": "\x04", "Ctrl-C behind Escape": "\x1b\x03", "Ctrl-C at the code": "abc\r\x03",
		"Ctrl-C in a paste without an end": "\x1b[200~abc\r\x03", "Ctrl-C in a key": "\x1b[2\x03",
		"the end within a key": "\x1b[2", "the end within a paste": "\x1b[200~abc\r",
	} {
		s.Run(name+" cancels and restores the terminal", func() {
			s.SetupTest()

			secret, err := s.prompt(strings.NewReader(input)).Secret(s.T().Context(), "Token: ")

			s.Require().ErrorIs(err, cli.ErrCancelled)
			s.Empty(secret)
			s.Equal([]string{"raw", "restore"}, s.calls)
		})
	}

	s.Run("a pasted text of several lines leaves nothing for the next question", func() {
		s.SetupTest()
		prompt := s.prompt(strings.NewReader(pasteOf("abc\ry\r") + "\r" + pasteOf("token") + "\rnext\n"))

		secret, err := prompt.Secret(s.T().Context(), "Token: ")
		s.Require().NoError(err)
		next, err := prompt.Line(s.T().Context(), "? ")
		s.Require().NoError(err)

		s.Equal("token", secret)
		s.Equal("next", next)
		s.Equal("\x1b[?2004hToken: \r\nMore than one line has arrived, so nothing of it is used. Copy it again, without "+
			"line breaks.\r\nToken: \r\n\x1b[?2004l? ", s.out.String())
	})
}

// pasteOf is a pasted text as most terminals mark it.
func pasteOf(text string) string { return "\x1b[200~" + text + "\x1b[201~" }

// TestUnmarkedPaste covers a terminal that does not mark where a pasted text ends. CODE stands for the code that the
// user reads, and every step is typed after the last text that the program shows.
func (s *PromptSuite) TestUnmarkedPaste() {
	const again = "\r\nSomething else has arrived. Type "

	for name, tc := range map[string]struct {
		typed []string
		again bool // the code is asked for twice
		twice bool // the whole question is asked twice
	}{
		"one line":            {typed: []string{"token\r", "CODE\r"}},
		"an empty line first": {typed: []string{"\r", "\n", "token\r", "CODE\r"}},
		"an empty line and two more": {
			typed: []string{"\r", "abc\r", "y\rCODE\r", "token\r", "CODE\r"}, again: true, twice: true,
		},
		"a small letter counts":     {typed: []string{"token\r", "code\r"}},
		"one line with line breaks": {typed: []string{"token\r", "\n\r\nCODE\r"}},
		"two lines": {
			typed: []string{"abc\r", "y\r", "CODE\r", "token\r", "CODE\r"}, again: true, twice: true,
		},
		"two lines without the last break": {typed: []string{"abc\r", "defCODE\r", "token\r", "CODE\r"}, twice: true},
		"many lines at once": {
			typed: []string{"abc\ry\rno\ndef\r", "CODE\r", "token\r", "CODE\r"}, again: true, twice: true,
		},
		"many lines, the code at the third": {
			typed: []string{"abc\r", "y\r", "y\r\rCODE\r", "token\r", "CODE\r"}, again: true, twice: true,
		},
	} {
		s.Run(name, func() {
			s.SetupTest()

			secret, err := s.prompt(&reader{out: &s.out, typed: tc.typed}).Secret(s.T().Context(), "Token: ")

			s.Require().NoError(err)
			s.Equal("token", secret)
			s.Equal(tc.again, strings.Contains(s.out.String(), again))
			s.Equal(tc.twice, strings.Contains(s.out.String(), "More than one line has arrived"))
			for _, typed := range []string{"token", "abc", "def", "y\r"} {
				s.NotContains(s.out.String(), typed)
			}
		})
	}
}

// reader is a user who types the next text when the last one has been read, and who reads the code in out.
type reader struct {
	out   *bytes.Buffer
	typed []string
	now   string
}

func (r *reader) Read(p []byte) (int, error) {
	if r.now == "" {
		if len(r.typed) == 0 {
			return 0, io.EOF
		}
		code := ""
		if i := strings.LastIndex(r.out.String(), "Type "); i >= 0 {
			code = r.out.String()[i+len("Type "):][:4]
		}
		r.now = strings.NewReplacer("CODE", code, "code", strings.ToLower(code)).Replace(r.typed[0])
		r.typed = r.typed[1:]
	}

	n := copy(p, r.now)
	r.now = r.now[n:]

	return n, nil
}

func (s *PromptSuite) TestSecretErrors() {
	broken := errors.New("broken")

	s.Run("a terminal that shows the input is not read", func() {
		prompt := cli.NewPrompt(strings.NewReader("abc\r"), &s.out, func() (func() error, error) { return nil, broken })

		_, err := prompt.Secret(s.T().Context(), "Token: ")

		s.Require().ErrorIs(err, broken)
		s.Empty(s.out.String())
	})

	s.Run("a terminal that stays in raw mode is reported", func() {
		prompt := cli.NewPrompt(strings.NewReader("abc\r"), &s.out, func() (func() error, error) {
			return func() error { return broken }, nil
		})

		secret, err := prompt.Secret(s.T().Context(), "Token: ")

		s.Require().ErrorIs(err, broken)
		s.Empty(secret)
	})

	s.Run("an error of the terminal is returned", func() {
		_, err := s.prompt(iotest.ErrReader(broken)).Secret(s.T().Context(), "Token: ")

		s.Require().ErrorIs(err, broken)
	})
}

func (s *PromptSuite) TestContext() {
	questions := map[string]func(ctx context.Context, p *cli.Prompt) error{
		"line": func(ctx context.Context, p *cli.Prompt) error {
			_, err := p.Line(ctx, "? ")

			return err
		},
		"secret": func(ctx context.Context, p *cli.Prompt) error {
			_, err := p.Secret(ctx, "? ")

			return err
		},
	}
	for name, ask := range questions {
		s.Run(name+" ends with the context", func() {
			s.SetupTest()
			ctx, cancel := context.WithCancel(s.T().Context())
			// The reader ends the context while the question waits for it.
			started := make(chan struct{})
			in := io.MultiReader(readerFunc(func([]byte) (int, error) {
				close(started)

				return 0, io.EOF
			}), s.silent())
			go func() {
				<-started
				cancel()
			}()

			err := ask(ctx, cli.NewPrompt(in, io.Discard, s.raw))

			s.Require().ErrorIs(err, cli.ErrCancelled)
			if name == "secret" {
				s.Equal([]string{"raw", "restore"}, s.calls)
			}
		})

		s.Run(name+" does not read after the end of the context", func() {
			ctx, cancel := context.WithCancel(s.T().Context())
			cancel()
			in := readerFunc(func([]byte) (int, error) {
				s.Fail("read")

				return 0, io.EOF
			})

			s.Require().ErrorIs(ask(ctx, cli.NewPrompt(in, io.Discard, s.raw)), cli.ErrCancelled)
		})
	}
}

func (s *PromptSuite) TestTerminalRawMode() {
	file, err := os.Create(s.T().TempDir() + "/file")
	s.Require().NoError(err)
	defer func() { s.NoError(file.Close()) }()

	_, err = cli.TerminalRawMode(int(file.Fd()))()

	s.Require().ErrorContains(err, "terminal: ")
}

type readerFunc func(p []byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestPrompt(t *testing.T) {
	suite.Run(t, new(PromptSuite))
}
