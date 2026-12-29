//go:build integration

package main_test

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

const mebibyte = 1 << 20

// hangUp closes the connection of a request without an answer.
func hangUp(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	conn, _, err := http.NewResponseController(w).Hijack()
	if err == nil {
		err = conn.Close()
	}
	if err != nil {
		t.Errorf("hang up: %v", err)
	}
}

// batchServer answers a request by the name in its body: "ok", "refused", "lost" (the connection breaks) or "stuck" (no
// answer until the client gives up). It passes on every body it gets, and "given up" after a stuck one.
func (s *ProcessSuite) batchServer() (string, <-chan string) {
	s.T().Helper()
	t, got := s.T(), make(chan string, 10)
	server := s.serve(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read the request: %v", err)
		}
		got <- string(body)
		switch {
		case strings.Contains(string(body), "refused"):
			answer(http.StatusUnprocessableEntity, "application/json", `{"message":"No."}`)(w, r)
		case strings.Contains(string(body), "lost"):
			hangUp(t, w)
		case strings.Contains(string(body), "stuck"):
			<-r.Context().Done()
			got <- "given up"
		default:
			answer(http.StatusOK, "application/json", `{"n": 1}`)(w, r)
		}
	})

	return server.URL, got
}

// TestBatch covers a batch as it runs: the test writes a line only after it has seen the result of the one before.
func (s *ProcessSuite) TestBatch() {
	const (
		interrupted = "error: batch interrupted: the remaining input was not read\n"
		okLine      = `{"input":"-","line":1,"result":"ok","kind":"json","body":{"n":1}}`
	)

	// A repeated POST would book a transaction twice. The broken connection is one that already served a request, which
	// is where an HTTP client is tempted to try again.
	s.Run("each result comes before the next line, and a lost request is neither repeated nor the end", func() {
		url, got := s.batchServer()
		p := s.start(settings(url), "categories", "store", "--batch")

		s.send(p, `{"body":{"name":"ok"}}`)
		s.JSONEq(okLine, s.line(p))
		s.send(p, `{"body":{"name":"lost"}}`)
		s.JSONEq(`{"input":"-","line":2,"result":"unknown","kind":"transport","error":"post /v1/categories: EOF"}`, s.line(p))
		s.send(p, `{"body":{"name":"refused"}}`)
		s.JSONEq(`{"input":"-","line":3,"result":"failed","kind":"rejected","error":"No."}`, s.line(p))
		s.send(p, `{"body":{"name":"ok"}}`)
		s.JSONEq(strings.Replace(okLine, `"line":1`, `"line":4`, 1), s.line(p))
		rest, code := s.finish(p)

		s.Empty(rest)
		s.Equal(1, code)
		s.Equal("error: batch failed: at least one line is not ok, see the output\n", p.stderr.String())
		for _, name := range []string{"ok", "lost", "refused", "ok"} {
			s.JSONEq(`{"name":"`+name+`"}`, <-await(s, got, "a request"))
		}
		s.Empty(got, "a request was repeated")
	})

	s.Run("SIGTERM gives up the request in flight, reports it as unknown and sends no more", func() {
		url, got := s.batchServer()
		p := s.start(settings(url), "categories", "store", "--batch")

		s.send(p, `{"body":{"name":"stuck"}}`+"\n"+`{"body":{"name":"ok"}}`)
		s.Contains(<-await(s, got, "the first request"), "stuck")
		s.Require().NoError(p.Process.Signal(syscall.SIGTERM))
		stdout, code := s.end(p)

		s.JSONEq(`{"input":"-","line":1,"result":"unknown","kind":"transport",`+
			`"error":"post /v1/categories: terminated signal received"}`, stdout)
		s.Equal(interrupted, p.stderr.String())
		s.Equal(1, code)
		s.Equal("given up", <-await(s, got, "the end of the request"))
		s.Empty(got, "the second line was sent")
	})

	// The program notices the signal at the next line. The test cannot see when the signal has arrived, so it goes on
	// writing lines until the program ends. They are invalid, because the signal would also break off a request.
	s.Run("SIGINT while the program waits for input stops it at the next line", func() {
		const line = `{"input":"-","line":%d,"result":"invalid","kind":"invalid-request","error":"unknown query parameter x"}`
		url, _ := s.batchServer()
		p := s.start(settings(url), "about", "get", "--batch")
		s.send(p, `{}`)
		s.JSONEq(okLine, s.line(p))

		s.Require().NoError(p.Process.Signal(os.Interrupt))
		for number := 2; ; number++ {
			s.send(p, `{"query":{"x":"1"}}`)
			result, err := p.stdout.ReadString('\n')
			if errors.Is(err, io.EOF) {
				s.Empty(result)

				break
			}
			s.Require().NoError(err)
			s.JSONEq(fmt.Sprintf(line, number), result)
		}
		_, code := s.end(p)

		s.Equal(1, code)
		s.Equal(interrupted, p.stderr.String())
	})

	// A blocked read cannot be interrupted, so the first signal alone does not end the program. The test needs SIGTERM: a
	// script starts its background jobs with SIGINT ignored, and the program inherits that from the tests.
	s.Run("a further signal ends a program that waits for input", func() {
		url, _ := s.batchServer()
		p := s.start(settings(url), "categories", "store", "--batch")
		s.send(p, `{"body":{"name":"ok"}}`)
		s.JSONEq(okLine, s.line(p))

		ended := make(chan error, 1)
		go func() { ended <- p.Wait() }()

		// The signals go on until there is no process to take them.
		s.Eventually(func() bool { return p.Process.Signal(syscall.SIGTERM) != nil }, patience, 10*time.Millisecond)
		s.Require().EqualError(<-ended, "signal: terminated")
	})

	s.Run("the run stops when no one reads the results, as in a pipe to head", func() {
		url, got := s.batchServer()
		p := s.start(settings(url), "categories", "store", "--batch")
		s.send(p, `{"body":{"name":"ok"}}`)
		s.JSONEq(okLine, s.line(p))
		await(s, got, "the first request")

		s.Require().NoError(p.out.Close())
		s.send(p, `{"body":{"name":"unseen"}}`+"\n"+`{"body":{"name":"unsent"}}`)
		s.Require().Error(p.Wait(), "the program must fail, although its input goes on")

		s.Contains(<-await(s, got, "the second request"), "unseen")
		s.Empty(got, "a line was sent after the output had been closed")
	})
}

// TestUpload covers what the server gets while the file is still being written.
func (s *ProcessSuite) TestUpload() {
	const part = mebibyte
	type upload struct {
		header http.Header
		size   int64
		sum    [sha256.Size]byte
		err    error
	}
	arriving, arrived := make(chan struct{}, 1), make(chan upload, 1)
	server := s.serve(func(w http.ResponseWriter, r *http.Request) {
		hash := sha256.New()
		first, err := io.CopyN(hash, r.Body, part)
		if err == nil {
			arriving <- struct{}{}
			var rest int64
			rest, err = io.Copy(hash, r.Body)
			first += rest
		}
		arrived <- upload{header: r.Header, size: first, sum: [sha256.Size]byte(hash.Sum(nil)), err: err}
		w.WriteHeader(http.StatusNoContent)
	})
	data := make([]byte, 8*part)
	_, err := rand.Read(data)
	s.Require().NoError(err)

	s.Run("the bytes go out as they come in, however long the file takes", func() {
		const timeout = 500 * time.Millisecond
		p := s.start(append(settings(server.URL), "FIREFLY_TIMEOUT="+timeout.String()), "attachments", "upload", "7")

		// More than the first part, because the program may keep a little in its buffers.
		_, err := p.stdin.Write(data[:2*part])
		s.Require().NoError(err)
		await(s, arriving, "the first part, which must not wait for the rest")
		<-time.After(2 * timeout)
		_, err = p.stdin.Write(data[2*part:])
		s.Require().NoError(err)
		stdout, code := s.finish(p)

		s.Empty(stdout)
		s.Zero(code, p.stderr)
		got := <-await(s, arrived, "the upload")
		s.Require().NoError(got.err)
		s.Equal(int64(len(data)), got.size)
		s.Equal(sha256.Sum256(data), got.sum)
		s.Equal("application/octet-stream", got.header.Get("Content-Type"))
	})

	// The server stores whatever ends properly, so half a file must not end properly.
	s.Run("an upload ended by SIGINT does not look complete to the server", func() {
		p := s.start(settings(server.URL), "attachments", "upload", "7")
		_, err := p.stdin.Write(data[:2*part])
		s.Require().NoError(err)
		await(s, arriving, "the first part")

		s.Require().NoError(p.Process.Signal(os.Interrupt))
		got := <-await(s, arrived, "the end of the upload")
		s.Require().ErrorIs(got.err, io.ErrUnexpectedEOF)
		_, code := s.finish(p)

		s.Equal(1, code)
		s.Equal("error: transport: post /v1/attachments/{id}/upload: interrupt signal received\n", p.stderr.String())
	})
}

// TestDownload covers how a download arrives, and that an incomplete one is never a success.
func (s *ProcessSuite) TestDownload() {
	const (
		part   = mebibyte
		failed = "error: transport: get /v1/attachments/{id}/download: read answer: "
	)
	data := make([]byte, 3*part)
	_, err := rand.Read(data)
	s.Require().NoError(err)
	// serve sends the first part and leaves the rest of the answer to the test.
	serve := func(length string, rest func(w http.ResponseWriter, r *http.Request)) *process {
		t := s.T()
		server := s.serve(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/octet-stream")
			if length != "" {
				w.Header().Set("Content-Length", length)
			}
			if _, err := w.Write(data[:part]); err != nil {
				t.Errorf("write the first part: %v", err)
			}
			flush(t, w)
			rest(w, r)
		})

		return s.start(settings(server.URL), "attachments", "download", "7")
	}
	// first reads the first part, which must come out although the rest is still missing.
	first := func(p *process) []byte {
		got := make([]byte, part)
		_, err := io.ReadFull(p.stdout, got)
		s.Require().NoError(err, p.stderr)

		return got
	}

	s.Run("the bytes come out as they come in, and unchanged", func() {
		t, goOn := s.T(), make(chan struct{})
		p := serve("", func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-goOn:
				if _, err := w.Write(data[part:]); err != nil {
					t.Errorf("write the rest: %v", err)
				}
			case <-r.Context().Done(): // the program has ended without the first part
			}
		})

		got := first(p) // the server sends the rest only after this
		close(goOn)
		rest, code := s.finish(p)

		s.Zero(code, p.stderr)
		s.Equal(sha256.Sum256(data), sha256.Sum256(append(got, rest...)))
	})

	for name, length := range map[string]string{"of a known length": "3145728", "of an unknown length": ""} {
		s.Run("a download "+name+" that breaks off is an error", func() {
			t := s.T()
			p := serve(length, func(w http.ResponseWriter, _ *http.Request) { hangUp(t, w) })

			stdout, code := s.finish(p)

			s.Equal(1, code)
			s.Equal(failed+"unexpected EOF\n", p.stderr.String())
			s.Equal(sha256.Sum256(data[:part]), sha256.Sum256([]byte(stdout)), "what has arrived is written")
		})
	}

	s.Run("a download ended by SIGINT is an error", func() {
		p := serve("", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		first(p)

		s.Require().NoError(p.Process.Signal(os.Interrupt))
		_, code := s.finish(p)

		s.Equal(1, code)
		s.Equal(failed+"interrupt signal received\n", p.stderr.String())
	})
}
