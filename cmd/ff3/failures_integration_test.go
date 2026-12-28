//go:build integration

package main_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// answer returns a handler for a fixed answer.
func answer(status int, contentType, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}
}

// failure is a run that must fail.
type failure struct {
	url string
	// timeout is the setting of the run, the default if empty.
	timeout string
	// want is a pattern for everything on stderr but the log.
	want string
}

// TestFailures covers servers that fail in ways Firefly III itself does not show in the e2e tests. Every one must end
// as exit code 1 with its reason on stderr, nothing on stdout, and the token nowhere, even with the debug log.
func (s *ProcessSuite) TestFailures() {
	// A login page can be on another host, where the token must not get.
	other := s.refuse("the redirect was followed")
	t := s.T() // for the handlers
	hang := make(chan struct{})
	defer close(hang)
	page := "<html>Sign in, " + token + "</html>"

	for name, tc := range map[string]failure{
		"nothing listens": {
			url:  s.closedAddress(),
			want: `transport: get /v1/about: dial tcp 127\.0\.0\.1:\d+: connect: connection refused`,
		},
		"the server hangs up without an answer": {
			url:  "http://" + s.serveRaw(func(net.Conn, []byte) {}),
			want: `transport: get /v1/about: EOF`,
		},
		"the headers do not come": {
			url:     s.serve(func(http.ResponseWriter, *http.Request) { <-hang }).URL,
			timeout: "300ms",
			want:    `transport: get /v1/about: net/http: timeout awaiting response headers`,
		},
		"the TLS handshake does not come": {
			url:     "https://" + s.serveRaw(func(net.Conn, []byte) { <-hang }),
			timeout: "300ms",
			want:    `transport: get /v1/about: net/http: TLS handshake timeout`,
		},
		"the answer stalls": {
			url: s.serve(func(w http.ResponseWriter, r *http.Request) {
				answer(http.StatusOK, "application/json", `{"data":`)(w, r)
				flush(t, w)
				<-hang
			}).URL,
			timeout: "300ms",
			want:    `transport: get /v1/about: no data within the timeout`,
		},
		"the answer breaks off": {
			url: s.serve(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", "100")
				answer(http.StatusOK, "application/json", `{"data":{}}`)(w, r)
			}).URL,
			want: `transport: get /v1/about: read answer: unexpected EOF`,
		},
		"the certificate is unknown": {
			url:  s.serveTLS(func(http.ResponseWriter, *http.Request) { t.Error("a request was sent") }).URL,
			want: `transport: get /v1/about: tls: failed to verify certificate: .*`,
		},
		"https is given for an http server": {
			url:  strings.Replace(other.URL, "http:", "https:", 1),
			want: `transport: get /v1/about: http: server gave HTTP response to HTTPS client`,
		},
		"http is given for an https server": {
			url:  strings.Replace(s.serveTLS(nil).URL, "https:", "http:", 1),
			want: `firefly api: rejected`,
		},
		"a redirect leads to another host": {
			url:  s.serve(http.RedirectHandler(other.URL+"/login?t="+token, http.StatusFound).ServeHTTP).URL,
			want: `firefly api: redirected; check FIREFLY_URL \(for example http against https\)`,
		},
		"a login page answers with 200": {
			url: s.serve(answer(http.StatusOK, "text/html; charset=utf-8", page)).URL,
			want: `firefly api: unexpected response: the server answered in a format this command does not return ` +
				`\(for example a web page\); check FIREFLY_URL`,
		},
		"a login page answers with 401": {
			url:  s.serve(answer(http.StatusUnauthorized, "text/html", page)).URL,
			want: `firefly api: unauthorized`,
		},
		"a proxy limits the rate": {
			url:  s.serve(answer(http.StatusTooManyRequests, "application/json", `{"message":"Too Many Attempts."}`)).URL,
			want: `firefly api: unexpected response: Too Many Attempts\.`,
		},
		"a gateway shows an error page": {
			url:  s.serve(answer(http.StatusBadGateway, "text/html", page)).URL,
			want: `firefly api: server error`,
		},
		"the error answer never ends": {
			url: s.serve(func(w http.ResponseWriter, r *http.Request) {
				answer(http.StatusInternalServerError, "application/json", `{"message":"`)(w, r)
				flush(t, w)
				<-hang
			}).URL,
			timeout: "300ms",
			want:    `firefly api: server error`,
		},
		"a rejection repeats the request": {
			url: s.serve(answer(http.StatusUnprocessableEntity, "application/json",
				`{"message":"Bad \u00733cret-t0ken","errors":{"b":["two","three"],"a":["Bearer `+token+`"]}}`)).URL,
			want: `firefly api: rejected: Bad \[token\]\n  a: Bearer \[token\]\n  b: two\n  b: three`,
		},
		"the JSON is cut off, although the answer is complete": {
			url:  s.serve(answer(http.StatusOK, "application/json", `{"data":"`+token)).URL,
			want: `response body is not valid JSON, not shown \(the request was applied\)`,
		},
	} {
		s.Run(name, func() {
			env := settings(tc.url)
			if tc.timeout != "" {
				env = append(env, "FIREFLY_TIMEOUT="+tc.timeout)
			}
			p := s.start(env, "--log-level", "debug", "about", "get")

			stdout, code := s.finish(p)

			logged, message, found := strings.Cut(p.stderr.String(), "error: ")
			s.Require().True(found, p.stderr)
			s.Regexp(`^(?s:`+tc.want+`)\n$`, message)
			s.Contains(logged, `msg="run operation"`)
			s.NotContains(p.stderr.String(), token)
			s.Empty(stdout)
			s.Equal(1, code)
		})
	}
}

// TestBrokenJSON covers what a broken answer to a successful request means for the requests of a run. TestFailures has
// the single request.
func (s *ProcessSuite) TestBrokenJSON() {
	s.Run("no further file is sent, and the error says that the request was applied", func() {
		t, got := s.T(), make(chan string, 2)
		server := s.serve(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read the request: %v", err)
			}
			got <- string(body)
			answer(http.StatusOK, "application/json", `{"data":`)(w, r)
		})
		dir := t.TempDir()
		first, second := filepath.Join(dir, "first.json"), filepath.Join(dir, "second.json")
		s.Require().NoError(os.WriteFile(first, []byte(`{"name":"A"}`), 0o600))
		s.Require().NoError(os.WriteFile(second, []byte(`{"name":"B"}`), 0o600))
		p := s.start(settings(server.URL), "categories", "store", first, second)

		stdout, code := s.finish(p)

		s.Empty(stdout)
		s.Contains(p.stderr.String(), "(the request was applied)")
		s.Equal(1, code)
		s.JSONEq(`{"name":"A"}`, <-await(s, got, "the first request"))
		s.Empty(got, "the second file was sent")
	})

	s.Run("a batch line is ok, with an error instead of the body", func() {
		server := s.serve(answer(http.StatusOK, "application/json", `{"data":"`+token))
		p := s.start(settings(server.URL), "about", "get", "--batch")
		s.send(p, `{}`)

		stdout, code := s.finish(p)

		s.JSONEq(`{"input":"-","line":1,"result":"ok","kind":"json","body":null,`+
			`"error":"response body is not valid JSON, not shown"}`, stdout)
		s.Equal("error: batch failed: at least one line is not ok, see the output\n", p.stderr.String())
		s.Equal(1, code)
	})
}

// TestEmptyAnswers covers successful answers without a body. They are complete, although nothing is no valid JSON.
func (s *ProcessSuite) TestEmptyAnswers() {
	for name, status := range map[string]int{
		"200 with a JSON content type": http.StatusOK,
		"204":                          http.StatusNoContent,
	} {
		s.Run(name, func() {
			p := s.start(settings(s.serve(answer(status, "application/json", "")).URL), "about", "get")

			stdout, code := s.finish(p)

			s.Empty(stdout)
			s.Empty(p.stderr.String())
			s.Zero(code)
		})
	}
}

// cronToken is the secret in the path of the cron operation.
const cronToken = "cr0n-s3cret-0123456789abcdef0123"

// TestTokensInBrokenAnswer covers a server that is no HTTP server and sends back what it gets, such as an echo service
// on the wrong port. The Go client quotes a part of such an answer in its error.
func (s *ProcessSuite) TestTokensInBrokenAnswer() {
	for name, broken := range map[string]func(request []byte) string{
		"the request, whose path holds the cron token": func(request []byte) string { return string(request) },
		"the access token in a header": func([]byte) string {
			return "HTTP/1.1 200 OK\r\nContent-Length: " + token + "\r\n\r\n"
		},
	} {
		s.Run(name, func() {
			t := s.T()
			env := settings("http://" + s.serveRaw(func(conn net.Conn, first []byte) {
				if _, err := io.WriteString(conn, broken(first)); err != nil {
					t.Errorf("answer: %v", err)
				}
			}))

			single := s.start(env, "cron", "get", cronToken)
			stdout, code := s.finish(single)
			s.Empty(stdout)
			s.Equal(1, code)
			s.Contains(single.stderr.String(), "error: transport: get /v1/cron/{cliToken}: ")
			s.hidesTokens(single.stderr.String())

			batch := s.start(env, "cron", "get", "--batch")
			s.send(batch, `{"path":{"cliToken":"`+cronToken+`"}}`)
			stdout, code = s.finish(batch)
			s.Equal(1, code)
			s.Contains(stdout, `"kind":"transport"`)
			s.hidesTokens(stdout + batch.stderr.String())
		})
	}
}

// hidesTokens checks that an output holds none of the two secrets.
func (s *ProcessSuite) hidesTokens(output string) {
	s.T().Helper()
	s.NotContains(output, token)
	s.NotContains(output, cronToken)
}

// TestTokensInSurplusAnswer covers a server that sends a valid answer and then the request back. The run succeeds, but
// net/http finds data on a connection that it keeps for later, and reports it through the standard logger.
//
// It does so before it closes the connection. Therefore the program is kept from ending until the server sees that:
// a single run by an output that no one reads yet and that no pipe can hold, a batch by its open input.
func (s *ProcessSuite) TestTokensInSurplusAnswer() {
	body := `{"data":"` + strings.Repeat("x", mebibyte) + `"}`
	closed := make(chan struct{}, 1)
	t := s.T()
	env := settings("http://" + s.serveRaw(func(conn net.Conn, first []byte) {
		answer := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s",
			len(body), body)
		if _, err := conn.Write(append([]byte(answer), first...)); err != nil {
			t.Errorf("answer: %v", err)
		}
		// The client may reset the connection instead of ending it, so an error is an end as well.
		if n, err := io.Copy(io.Discard, conn); n > 0 {
			t.Errorf("the client sent %d further bytes: %v", n, err)
		}
		closed <- struct{}{}
	}))
	quiet := func(p *process) {
		s.hidesTokens(p.stderr.String())
		s.Empty(p.stderr.String())
	}

	s.Run("a single run is quiet about it", func() {
		p := s.start(env, "cron", "get", cronToken)

		await(s, closed, "the end of the connection")
		stdout, code := s.finish(p)

		s.Zero(code)
		s.Equal(sha256.Sum256([]byte(body+"\n")), sha256.Sum256([]byte(stdout)), "the output is the answer")
		quiet(p)
	})

	s.Run("a batch is quiet about it", func() {
		p := s.start(env, "cron", "get", "--batch")
		s.send(p, `{"path":{"cliToken":"`+cronToken+`"}}`)

		line := s.line(p)
		await(s, closed, "the end of the connection")
		rest, code := s.finish(p)

		s.Zero(code)
		s.Equal(sha256.Sum256([]byte(`{"input":"-","line":1,"result":"ok","kind":"json","body":`+body+`}`)),
			sha256.Sum256([]byte(line)), "the output is the answer")
		s.Empty(rest)
		quiet(p)
	})
}

// TestInputFiles covers files that the program opens itself. The first one is fine, but nothing may be sent for it when
// a later one is not.
func (s *ProcessSuite) TestInputFiles() {
	server := s.refuse("a request was sent")
	file := func(name, content string) string {
		path := filepath.Join(s.T().TempDir(), name)
		s.Require().NoError(os.WriteFile(path, []byte(content), 0o600))

		return path
	}
	good, bad, missing := file("good.json", `{"name":"A"}`), file("bad.json", `{"title":"B"}`), file("gone.json", "")
	s.Require().NoError(os.Remove(missing))

	for name, tc := range map[string]struct {
		file, want string
		code       int
	}{
		"a flag behind -- is shown without its value": {
			"--token=SECRET", "error: open input: open --token=: ", 1,
		},
		"an invalid one is a usage error": {bad, "error: usage error: " + bad + ": invalid request: unknown fields: ", 2},
		"a missing one is a failure":      {missing, "error: open input: open " + missing + ": ", 1},
	} {
		s.Run(name, func() {
			p := s.start(settings(server.URL), "categories", "store", "--", good, tc.file)

			stdout, code := s.finish(p)

			s.Empty(stdout)
			s.NotContains(p.stderr.String(), "SECRET")
			s.Contains(p.stderr.String(), tc.want)
			s.Equal(tc.code, code)
		})
	}
}

// batchFiles writes one batch line per file, for the accounts 1, 2 and so on, and returns the names.
func (s *ProcessSuite) batchFiles(count int) []string {
	s.T().Helper()
	dir := s.T().TempDir()
	names := make([]string, count)
	for i := range names {
		names[i] = filepath.Join(dir, strconv.Itoa(i+1))
		s.Require().NoError(os.WriteFile(names[i], fmt.Appendf(nil, `{"path":{"id":"%d"}}`, i+1), 0o600))
	}

	return names
}

// TestBatchFiles covers a second file that cannot be read. A batch sends the lines of a file as it reads them, so the
// names must be checked before.
func (s *ProcessSuite) TestBatchFiles() {
	server := s.refuse("a request was sent")
	files := s.batchFiles(2)
	good, locked, missing := files[0], files[1], files[1]+".gone"
	s.Require().NoError(os.Chmod(locked, 0))

	for name, tc := range map[string]struct {
		file, want string
		code       int
	}{
		"a missing one":              {missing, "error: open input: open " + missing + ": ", 1},
		"a directory":                {filepath.Dir(good), "error: read " + filepath.Dir(good) + ": is a directory", 1},
		"an empty name":              {"", "error: usage error: a file name is empty", 2},
		"one without the permission": {locked, "error: open input: open " + locked + ": permission denied", 1},
	} {
		s.Run(name, func() {
			if tc.file == locked && os.Getuid() == 0 {
				s.T().Skip("root can read every file")
			}
			p := s.start(settings(server.URL), "accounts", "delete", "--batch", good, tc.file)

			stdout, code := s.finish(p)

			s.Empty(stdout)
			s.Contains(p.stderr.String(), tc.want)
			s.Equal(tc.code, code)
		})
	}
}

// TestPipes has two named pipes that one writer fills one after the other: it opens the second one only when the first
// one is read. The time limit of start ends a program that waits for the second one too early.
func (s *ProcessSuite) TestPipes() {
	server := s.serve(answer(http.StatusNoContent, "", ""))
	dir := s.T().TempDir()
	first, second := filepath.Join(dir, "1"), filepath.Join(dir, "2")
	s.Require().NoError(syscall.Mkfifo(first, 0o600))
	s.Require().NoError(syscall.Mkfifo(second, 0o600))
	ctx, cancel := context.WithTimeout(s.T().Context(), patience)
	defer cancel()
	writer := exec.CommandContext(ctx, "/bin/sh")
	writer.Args = append(writer.Args, "-c",
		`echo '{"path":{"id":"1"}}' > "$1"; echo '{"path":{"id":"2"}}' > "$2"`, "sh", first, second)
	s.Require().NoError(writer.Start())

	p := s.start(settings(server.URL), "accounts", "delete", "--batch", first, second)
	stdout, code := s.finish(p)

	s.Zero(code, p.stderr)
	lines := strings.Split(stdout, "\n")
	s.Require().Len(lines, 3)
	s.Contains(lines[0], first)
	s.Contains(lines[1], second)
	s.Require().NoError(writer.Wait())
}

// TestManyFiles has more files than the program may hold open.
func (s *ProcessSuite) TestManyFiles() {
	const count = 100
	server := s.serve(answer(http.StatusNoContent, "", ""))
	ctx, cancel := context.WithTimeout(s.T().Context(), patience)
	defer cancel()
	command := exec.CommandContext(ctx, "/bin/sh")
	command.Args = append(command.Args, "-c", `ulimit -n 32; exec ./ff3 accounts delete --batch "$@"`, "sh")
	command.Args = append(command.Args, s.batchFiles(count)...)
	command.Dir, command.Env = s.dir, append(settings(server.URL), "GORACE=atexit_sleep_ms=0")

	stdout, err := command.Output()

	s.Require().NoError(err)
	s.Equal(count, strings.Count(string(stdout), `"result":"ok"`))
}

// closedAddress returns the URL of a server that has ended.
func (s *ProcessSuite) closedAddress() string {
	s.T().Helper()
	server := httptest.NewServer(nil)
	server.Close()

	return server.URL
}

// serveTLS starts a server with a certificate that no one trusts.
func (s *ProcessSuite) serveTLS(handler http.HandlerFunc) *httptest.Server {
	s.T().Helper()
	server := httptest.NewUnstartedServer(handler)
	server.Config.ErrorLog = log.New(io.Discard, "", 0) // it reports every failed handshake
	server.StartTLS()
	s.T().Cleanup(server.Close)

	return server
}

// TestSettings checks in the request that arrives which source of a setting counts.
func (s *ProcessSuite) TestSettings() {
	arrived := make(chan string, 1)
	named := func(name string) string {
		return s.serve(func(w http.ResponseWriter, r *http.Request) {
			arrived <- name + r.URL.EscapedPath() + " " + r.Header.Get("Authorization")
			answer(http.StatusOK, "application/json", "{}")(w, r)
		}).URL
	}
	config := filepath.Join(s.T().TempDir(), "ff3.yaml")
	s.Require().NoError(os.WriteFile(config, []byte("url: "+named("file")+"\ntoken: of-file\n"), 0o600))
	env, flag := named("env"), named("flag")

	for name, tc := range map[string]struct {
		env  []string
		args []string
		want string
	}{
		"the file alone": {
			want: "file/api/v1/about Bearer of-file",
		},
		"the environment over the file, each setting on its own": {
			env:  []string{"FIREFLY_URL=" + env},
			want: "env/api/v1/about Bearer of-file",
		},
		"a flag over both, with the path of the installation kept": {
			env:  []string{"FIREFLY_URL=" + env, "FIREFLY_TOKEN=of-env"},
			args: []string{"--url", flag + "/my%2Fmoney/"},
			want: "flag/my%2Fmoney/api/v1/about Bearer of-env",
		},
	} {
		s.Run(name, func() {
			p := s.start(tc.env, append([]string{"--config", config}, append(tc.args, "about", "get")...)...)

			stdout, code := s.finish(p)

			s.Equal("{}\n", stdout)
			s.Zero(code, p.stderr)
			s.Equal(tc.want, <-await(s, arrived, "the request"))
		})
	}

	// The CLI supports no proxy, on purpose; one from the environment would get the token.
	s.Run("a proxy in the environment is not used", func() {
		proxy := s.refuse("the proxy got a request").URL
		// Go never uses a proxy for a loopback address, but 0.0.0.0 is none, and it reaches this machine too.
		direct := strings.Replace(named("direct"), "127.0.0.1", "0.0.0.0", 1)

		_, code := s.finish(s.start(append(settings(direct), "HTTP_PROXY="+proxy, "http_proxy="+proxy), "about", "get"))

		s.Zero(code)
		s.Equal("direct/api/v1/about Bearer "+token, <-await(s, arrived, "the request"))
	})
}

// TestSlowServer covers a server that needs longer than the timeout in total but never pauses that long.
func (s *ProcessSuite) TestSlowServer() {
	const timeout, pause, parts = time.Second, 250 * time.Millisecond, 6
	t := s.T()
	server := s.serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		tick := time.NewTicker(pause)
		defer tick.Stop()
		for i := range parts {
			fmt.Fprint(w, i+1) // all parts together are one number, which is valid JSON
			flush(t, w)
			select {
			case <-tick.C:
			case <-r.Context().Done():
				return
			}
		}
	})

	p := s.start(append(settings(server.URL), "FIREFLY_TIMEOUT="+timeout.String()), "about", "get")
	stdout, code := s.finish(p)

	s.Equal("123456\n", stdout, p.stderr)
	s.Zero(code)
}
