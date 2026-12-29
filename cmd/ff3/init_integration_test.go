//go:build integration

package main_test

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// The scripts that startTerminal writes.
const (
	runScript  = "run.sh"
	termScript = "in-terminal.sh"
)

// inTerminal is the script that runs in the pseudo-terminal: it shows the process ID of the program, and after its end
// the exit code and the state of the terminal. Ctrl-C reaches the shell too, which must outlive it.
const inTerminal = `trap : INT
sh -c 'echo "pid $$"; exec %s/ff3 init %s'
echo "code $?"
stty -a
`

// terminal is the program in a pseudo-terminal. The tests use it only up to the question for the token: what follows
// would open the real keychain.
type terminal struct {
	*exec.Cmd

	stdin  io.WriteCloser
	stdout *bufio.Reader
	output strings.Builder
}

// startTerminal runs `ff3 init` in a pseudo-terminal, which comes from the program script. macOS and Linux have it, but
// with different arguments. redirect is added to the command, and env to the environment.
func (s *ProcessSuite) startTerminal(redirect string, env ...string) *terminal {
	s.T().Helper()
	dir := s.T().TempDir()
	run := "exec script -q /dev/null sh " + termScript
	if runtime.GOOS != "darwin" {
		run = "exec script --quiet --command 'sh " + termScript + "' /dev/null"
	}
	s.Require().NoError(os.WriteFile(filepath.Join(dir, runScript), []byte(run), 0o600))
	s.Require().NoError(os.WriteFile(filepath.Join(dir, termScript), fmt.Appendf(nil, inTerminal, s.dir, redirect), 0o600))
	ctx, cancel := context.WithTimeout(s.T().Context(), patience)
	s.T().Cleanup(cancel)
	t := &terminal{Cmd: exec.CommandContext(ctx, "sh", runScript)}
	t.Dir = dir
	t.Env = append([]string{"PATH=/usr/bin:/bin", "HOME=" + dir, "GORACE=atexit_sleep_ms=0"}, env...)
	var err error
	t.stdin, err = t.StdinPipe()
	s.Require().NoError(err)
	stdout, err := t.StdoutPipe()
	s.Require().NoError(err)
	t.stdout = bufio.NewReader(stdout)
	s.Require().NoError(t.Start())

	return t
}

// waitFor reads the output up to text and returns what was read.
func (s *ProcessSuite) waitFor(t *terminal, text string) string {
	s.T().Helper()
	var read strings.Builder
	for !strings.HasSuffix(read.String(), text) {
		b, err := t.stdout.ReadByte()
		s.Require().NoError(err, "the terminal ended before %q; output:\n%s", text, t.output.String())
		read.WriteByte(b)
		t.output.WriteByte(b)
	}

	return read.String()
}

func (s *ProcessSuite) typeKeys(t *terminal, keys string) {
	s.T().Helper()
	_, err := io.WriteString(t.stdin, keys)
	s.Require().NoError(err)
}

// startAtToken starts init and answers its questions up to the hidden input. It returns the process ID of the program.
func (s *ProcessSuite) startAtToken() (*terminal, int) {
	s.T().Helper()

	return s.startAt("Token (not shown): ", "")
}

// startAt is startAtToken for a user with a current token, or none, whose question for the token is question.
func (s *ProcessSuite) startAt(question, token string) (*terminal, int) {
	s.T().Helper()
	server := s.serve(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"message":"Unauthenticated."}`)
	})
	t := s.startTerminal("", "FIREFLY_URL="+server.URL, "FIREFLY_TOKEN="+token)
	s.waitFor(t, "pid ")
	pid, err := strconv.Atoi(strings.TrimSpace(s.waitFor(t, "\n")))
	s.Require().NoError(err)
	s.waitFor(t, "as in the browser ["+server.URL+"]: ")
	s.typeKeys(t, "\r")
	s.waitFor(t, question)

	return t, pid
}

// requireRestored requires the exit code, and that the terminal shows and edits what is typed.
func (s *ProcessSuite) requireRestored(t *terminal, code int) {
	s.T().Helper()
	s.waitFor(t, "code "+strconv.Itoa(code))
	rest, err := io.ReadAll(t.stdout)
	s.Require().NoError(err)
	s.Require().NoError(t.Wait())
	for _, mode := range []string{"echo", "icanon", "isig"} {
		s.Regexp(`(^|\s)`+mode+`(\s|;)`, string(rest))
	}
}

// TestInitInterrupted covers the only state that outlives the program: the terminal that does not show the input.
func (s *ProcessSuite) TestInitInterrupted() {
	const message = "error: init was cancelled; nothing was changed\r\n"

	s.Run("Ctrl-C during the hidden input", func() {
		t, _ := s.startAtToken()
		s.typeKeys(t, "hidden\x03")

		s.waitFor(t, message)
		s.requireRestored(t, 1)
		s.NotContains(t.output.String(), "hidden\r")
		s.NotContains(t.output.String(), "\nhidden")
	})

	s.Run("Ctrl-C in a pasted text whose end is lost", func() {
		t, _ := s.startAtToken()
		s.typeKeys(t, "\x1b[200~hidden\r\x03")

		s.waitFor(t, message)
		s.requireRestored(t, 1)
	})

	s.Run("SIGTERM during the hidden input", func() {
		t, pid := s.startAtToken()
		s.Require().NoError(syscall.Kill(pid, syscall.SIGTERM))

		s.waitFor(t, message)
		s.requireRestored(t, 1)
	})

	s.Run("Ctrl-C at a question", func() {
		t := s.startTerminal("")
		s.waitFor(t, "as in the browser: ")
		s.typeKeys(t, "\x03")

		s.waitFor(t, message)
		s.requireRestored(t, 1)
	})
}

// TestInitPastedLines covers a token with line breaks in a real terminal: what follows the first line must not be
// shown, also if it arrives late, and must not answer a question. The program ends before it can open the keychain.
func (s *ProcessSuite) TestInitPastedLines() {
	const lines, chunk = 24, 97
	text := strings.Repeat(strings.Repeat("Zq", 30)+"\r", lines) + "y\r" + "Zq"
	const refused = "More than one line has arrived, so nothing of it is used. Copy it again, without line breaks."

	paste := func(t *terminal, text string) {
		for text != "" {
			n := min(chunk, len(text))
			s.typeKeys(t, text[:n])
			text = text[n:]
		}
	}
	readCode := func(t *terminal) string {
		s.waitFor(t, "cannot see whether more follows. Type ")

		return strings.TrimSpace(s.waitFor(t, " "))
	}
	end := func(t *terminal) {
		s.waitFor(t, refused)
		s.waitFor(t, "Token (not shown")
		s.typeKeys(t, "\x03")
		s.requireRestored(t, 1)
		s.NotContains(t.output.String(), "Zq")
		s.Equal(1, strings.Count(t.output.String(), "as in the browser"))
	}

	s.Run("the terminal marks the text", func() {
		t, _ := s.startAtToken()
		s.Contains(t.output.String(), "\x1b[?2004h")
		paste(t, "\x1b[200~"+text+"\x1b[201~\r")

		end(t)
		s.Contains(t.output.String(), "\x1b[?2004l")
	})

	s.Run("the terminal does not mark the text", func() {
		t, _ := s.startAtToken()
		first, rest, _ := strings.Cut(text, "\r")
		s.typeKeys(t, first+"\r")
		// The rest arrives only after the program has read the first line.
		paste(t, rest+readCode(t)+"\r")

		end(t)
	})

	// With a current token, neither an empty line nor the word for that token ends the question.
	const question = "Token (not shown; keep for the current one): "
	s.Run("the text begins with an empty line, and there is a current token", func() {
		t, _ := s.startAt(question, "of-env")
		s.typeKeys(t, "\r")
		s.waitFor(t, question)
		first, rest, _ := strings.Cut(text, "\r")
		s.typeKeys(t, first+"\r")
		paste(t, rest+readCode(t)+"\r")

		end(t)
	})

	s.Run("the text begins with the word for the current token", func() {
		t, _ := s.startAt(question, "of-env")
		s.typeKeys(t, "keep\r")
		paste(t, text+readCode(t)+"\r")

		end(t)
	})
}

// TestInitWithoutTerminal covers that init does not wait for answers that nobody can give.
func (s *ProcessSuite) TestInitWithoutTerminal() {
	const want = "error: usage error: init: needs a terminal for its questions; set FIREFLY_URL and FIREFLY_TOKEN, or " +
		"write the config file yourself\n"

	s.Run("no terminal at all", func() {
		p := s.start([]string{"HOME=" + s.T().TempDir()}, "init")
		out, code := s.end(p)

		s.Equal(2, code)
		s.Empty(out)
		s.Equal(want, p.stderr.String())
	})

	s.Run("the questions would go into a file", func() {
		file := filepath.Join(s.T().TempDir(), "stderr")
		t := s.startTerminal("2>" + file)

		s.requireRestored(t, 2)
		data, err := os.ReadFile(filepath.Clean(file))
		s.Require().NoError(err)
		s.True(bytes.Equal([]byte(want), data), string(data))
	})
}
