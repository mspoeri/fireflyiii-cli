//go:build integration

package main_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

const (
	token = "s3cret-t0ken"
	// patience ends a test that hangs. No test waits for it when the program works.
	patience = 15 * time.Second
)

// ProcessSuite runs the real program as a process of its own, with real pipes, signals and environment, against local
// servers that the test controls. Unlike the contract tests it can make the server misbehave, and it decides what
// happens first: both sides of a run wait for each other instead of sleeping.
//
// SetupSuite builds the program with the race detector into a temporary directory. A test creates its own servers and
// processes, and its cleanup ends them.
type ProcessSuite struct {
	suite.Suite

	dir string // holds the program
}

func (s *ProcessSuite) SetupSuite() {
	s.dir = s.T().TempDir()
	build := exec.CommandContext(s.T().Context(), "go", "install", "-race", ".")
	build.Env = append(build.Environ(), "GOBIN="+s.dir)
	output, err := build.CombinedOutput()
	s.Require().NoError(err, string(output))
}

// process is a running program.
type process struct {
	*exec.Cmd

	// stdin is the producer of the input; the program sees its end when it is closed.
	stdin io.WriteCloser
	// out is the consumer of the output, which can be closed before the program ends.
	out    io.ReadCloser
	stdout *bufio.Reader
	stderr *bytes.Buffer
}

// start runs the program with the variables in env and nothing else from the environment of the test.
func (s *ProcessSuite) start(env []string, args ...string) *process {
	s.T().Helper()
	ctx, cancel := context.WithTimeout(s.T().Context(), patience)
	p := &process{Cmd: exec.CommandContext(ctx, "./ff3"), stderr: &bytes.Buffer{}}
	p.Dir, p.Args = s.dir, append(p.Args, args...)
	// The race detector would sleep a second at the end of every process.
	p.Env = append([]string{"GORACE=atexit_sleep_ms=0"}, env...)
	p.Stderr = p.stderr
	var err error
	p.stdin, err = p.StdinPipe()
	s.Require().NoError(err)
	p.out, err = p.StdoutPipe()
	s.Require().NoError(err)
	p.stdout = bufio.NewReader(p.out)
	s.Require().NoError(p.Start())
	t := s.T()
	t.Cleanup(func() {
		// A killed program looks like one that a signal has ended, so the end alone proves nothing.
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Errorf("the program hung and was killed: %v", args)
		}
		cancel()
		if p.ProcessState == nil {
			s.Error(p.Wait(), "a program that the test has not awaited is killed")
		}
	})

	return p
}

// send writes one line to the program.
func (s *ProcessSuite) send(p *process, line string) {
	s.T().Helper()
	_, err := io.WriteString(p.stdin, line+"\n")
	s.Require().NoError(err)
}

// line returns the next line of the output, as soon as the program writes it.
func (s *ProcessSuite) line(p *process) string {
	s.T().Helper()
	line, err := p.stdout.ReadString('\n')
	s.Require().NoError(err, "no further line; stderr:\n%s", p.stderr)

	return strings.TrimSuffix(line, "\n")
}

// finish closes the input and returns the rest of the output and the exit code, which is -1 after a signal.
func (s *ProcessSuite) finish(p *process) (string, int) {
	s.T().Helper()
	s.Require().NoError(p.stdin.Close())

	return s.end(p)
}

// end waits for the end of the program without closing its input.
func (s *ProcessSuite) end(p *process) (string, int) {
	s.T().Helper()
	rest, err := io.ReadAll(p.stdout)
	s.Require().NoError(err)
	if err := p.Wait(); err != nil {
		_, ok := errors.AsType[*exec.ExitError](err)
		s.Require().True(ok, "%v", err)
	}

	return string(rest), p.ProcessState.ExitCode()
}

// settings returns the environment for the server at url.
func settings(url string) []string {
	return []string{"FIREFLY_URL=" + url, "FIREFLY_TOKEN=" + token}
}

// serve starts a server that ends with the test. The handler runs beside the test, so it must not use the suite, whose
// T changes with every s.Run: it reports with the T that was current when the server started.
func (s *ProcessSuite) serve(handler http.HandlerFunc) *httptest.Server {
	s.T().Helper()
	server := httptest.NewServer(handler)
	s.T().Cleanup(server.Close)

	return server
}

// refuse starts a server that must get no request.
func (s *ProcessSuite) refuse(reason string) *httptest.Server {
	s.T().Helper()
	t := s.T()

	return s.serve(func(http.ResponseWriter, *http.Request) { t.Error(reason) })
}

// serveRaw starts a server that speaks no HTTP by itself: talk gets every connection and the first bytes sent on it,
// and the connection is closed after it. Like a handler, talk must not use the suite. It returns the address.
func (s *ProcessSuite) serveRaw(talk func(conn net.Conn, first []byte)) string {
	s.T().Helper()
	listener, err := (&net.ListenConfig{}).Listen(s.T().Context(), "tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			first := make([]byte, 4096)
			n, err := conn.Read(first)
			if err == nil {
				talk(conn, first[:n])
			}
			if err := conn.Close(); err != nil {
				return
			}
		}
	}()
	s.T().Cleanup(func() {
		s.Require().NoError(listener.Close())
		<-done
	})

	return listener.Addr().String()
}

// flush sends what the handler has written so far.
func flush(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	if err := http.NewResponseController(w).Flush(); err != nil {
		t.Errorf("flush: %v", err)
	}
}

// await waits for the next value of ch and fails the test if none comes. The value is ready in the channel it returns.
func await[T any](s *ProcessSuite, ch <-chan T, what string) <-chan T {
	s.T().Helper()
	ready := make(chan T, 1)
	select {
	case v := <-ch:
		ready <- v
	case <-time.After(patience):
		s.Require().Fail("waited in vain for " + what)
	}

	return ready
}

func TestProcess(t *testing.T) {
	suite.Run(t, new(ProcessSuite))
}
