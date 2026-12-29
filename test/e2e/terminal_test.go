//go:build e2e

package e2e_test

import (
	"context"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// terminal is a docker command that runs in a pseudo-terminal. A test answers its questions like a user: it waits for
// a question and then types.
type terminal struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
	// chunks delivers the output in pieces and is closed at its end.
	chunks <-chan string
	// output is everything received so far. The first seen bytes of it were already waited for.
	output string
	seen   int
}

// startTerminal starts docker with args in a pseudo-terminal, and stops it after dockerTimeout or when t ends. The
// caller removes the container. The terminal comes from the program script, which macOS and Linux have, but with
// different arguments: on Linux it takes the command as one line for the shell.
func startTerminal(t *testing.T, args ...string) *terminal {
	t.Helper()

	command := append([]string{"docker"}, args...)
	scriptArgs := append([]string{"-q", "/dev/null"}, command...)
	if runtime.GOOS != "darwin" {
		quoted := make([]string, 0, len(command))
		for _, arg := range command {
			quoted = append(quoted, "'"+strings.ReplaceAll(arg, "'", `'\''`)+"'")
		}
		scriptArgs = []string{"--quiet", "--return", "--command", strings.Join(quoted, " "), "/dev/null"}
	}

	ctx, cancel := context.WithTimeout(t.Context(), dockerTimeout)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "script", scriptArgs...)
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	cmd.Stderr = cmd.Stdout
	require.NoError(t, cmd.Start())

	chunks := make(chan string)
	go func() {
		defer close(chunks)
		buf := make([]byte, 4096)
		for {
			n, err := stdout.Read(buf)
			select {
			case chunks <- string(buf[:n]):
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	return &terminal{cmd: cmd, stdin: stdin, chunks: chunks}
}

// waitFor waits until text appears in the output after everything that was waited for before.
func (term *terminal) waitFor(t *testing.T, text string) {
	t.Helper()

	for {
		if i := strings.Index(term.output[term.seen:], text); i >= 0 {
			term.seen += i + len(text)

			return
		}
		chunk, ok := <-term.chunks
		require.True(t, ok, "the command ended or reached the time limit before it wrote %q; output:\n%s", text, term.output)
		term.output += chunk
	}
}

// answer waits for question, types reply and presses Enter.
func (term *terminal) answer(t *testing.T, question, reply string) {
	t.Helper()

	term.waitFor(t, question)
	_, err := io.WriteString(term.stdin, reply+"\r")
	require.NoError(t, err)
}

// paste waits for question, pastes text and presses Enter. The marks around the text are those of a terminal whose
// program has asked for them.
func (term *terminal) paste(t *testing.T, question, text string) {
	t.Helper()

	term.answer(t, question, "\x1b[200~"+text+"\x1b[201~")
}

// requireSuccess waits for the end of the command, requires exit code 0 and returns the whole output.
func (term *terminal) requireSuccess(t *testing.T) string {
	t.Helper()

	for chunk := range term.chunks {
		term.output += chunk
	}
	// Wait closes the standard input. Before the end of the command, script would pass that on as Ctrl-D.
	require.NoError(t, term.cmd.Wait(), "output:\n%s", term.output)

	return term.output
}
