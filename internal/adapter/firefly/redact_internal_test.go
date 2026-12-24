//go:build unit

package firefly

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	cronToken = "cr0n-s3cret-0123456789abcdef0123"
	// oddCron has characters that a path or a quoted text writes in another way.
	oddCron = `c"r\o/nü'(*)$&+=:@,;~!%41x`
)

// callRaw sends the cron operation to a server that answers with raw, and reads the answer to its end. raw gets the
// request as it was sent.
func (s *APISuite) callRaw(token, cron string, raw func(request string) string) error {
	s.T().Helper()
	listener, err := (&net.ListenConfig{}).Listen(s.T().Context(), "tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, connErr := listener.Accept()
		if !s.NoError(connErr) {
			return
		}
		request := make([]byte, 4096)
		n, connErr := conn.Read(request)
		s.NoError(connErr)
		_, connErr = io.WriteString(conn, raw(string(request[:n])))
		s.NoError(connErr)
		s.NoError(conn.Close())
	}()
	defer func() {
		s.NoError(listener.Close())
		<-done
	}()

	api := s.api(newTransport(0))
	api.opts.URL, api.opts.Token = "http://"+listener.Addr().String(), token
	result, err := api.Call(s.T().Context(), port.FireflyRequest{OperationID: "getCron", Args: []string{cron}})
	if err != nil {
		return err
	}
	defer func() { s.NoError(result.Body.Close()) }()
	if _, err := io.Copy(io.Discard, result.Body); err != nil {
		return fmt.Errorf("read: %w", err)
	}

	return nil
}

// TestBrokenAnswers covers the places where net/http quotes an answer that it cannot read.
func (s *APISuite) TestBrokenAnswers() {
	const (
		ok      = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n"
		chunked = ok + "Transfer-Encoding: chunked\r\n\r\n2\r\n{}\r\n0\r\n"
	)
	for name, in := range map[string]struct {
		answer func(secret string) string
		want   string // MASK stands for the mask of the secret
	}{
		"the first line": {
			func(secret string) string { return secret + "\r\n\r\n" },
			`malformed HTTP response "MASK"`,
		},
		"a header line": {
			func(secret string) string { return "HTTP/1.1 200 OK\r\n " + secret + "\r\n\r\n" },
			`malformed MIME header initial line: " MASK"`,
		},
		"the length": {
			func(secret string) string { return ok + "Content-Length: " + secret + "\r\n\r\n" },
			`bad Content-Length "MASK"`,
		},
		"the encoding": {
			func(secret string) string { return ok + "Transfer-Encoding: " + secret + "\r\n\r\n" },
			`unsupported transfer encoding: "MASK"`,
		},
		"the target of a redirect, quoted twice": {
			func(secret string) string { return "HTTP/1.1 302 Found\r\nLocation: /%zz" + secret + "\r\n\r\n" },
			`failed to parse Location header "/%zzMASK": parse "/%zzMASK": invalid URL escape "%zz"`,
		},
		"a trailer, after the call has returned": {
			func(secret string) string { return chunked + " " + secret + "\r\n\r\n" },
			`read answer: malformed MIME header initial line: " MASK"`,
		},
	} {
		for mask, tokens := range map[string][]string{
			tokenMask: {testToken, `s"3\cret`},
			cronMask:  {cronToken, oddCron},
		} {
			for _, secret := range tokens {
				s.Run(name+" with "+mask+" "+secret, func() {
					token, cron := secret, cronToken
					if mask == cronMask {
						token, cron = testToken, secret
					}

					err := s.callRaw(token, cron, func(string) string { return in.answer(secret) })

					s.Require().ErrorIs(err, port.ErrTransport)
					s.Require().ErrorContains(err, "transport: get /v1/cron/{cliToken}: ")
					s.True(strings.HasSuffix(err.Error(), strings.ReplaceAll(in.want, "MASK", mask)), err.Error())
				})
			}
		}
	}

	s.Run("the request itself", func() {
		for _, cron := range []string{cronToken, oddCron} {
			err := s.callRaw(testToken, cron, func(request string) string { return request })

			s.Require().EqualError(err, "transport: get /v1/cron/{cliToken}: net/http: HTTP/1.x transport connection "+
				`broken: malformed HTTP status code "/api/v1/cron/[cron token]"`)
		}
	})

	s.Run("the log of an error answer", func() {
		err := s.callRaw(testToken, cronToken, func(string) string {
			return "HTTP/1.1 500 Error\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n " + cronToken + " " + testToken + "\r\n\r\n"
		})

		s.Require().EqualError(err, "server error")
		s.Contains(s.logs.String(), "read error answer")
		s.Contains(s.logs.String(), "[cron token] [token]")
		s.NotContains(s.logs.String(), cronToken)
		s.NotContains(s.logs.String(), testToken)
	})
}

// brokenClose is an answer whose end fails.
type brokenClose struct {
	io.Reader

	err error
}

func (b brokenClose) Close() error { return b.err }

func (s *APISuite) TestRedactedClose() {
	cause := fmt.Errorf("%w: %q", errRead, testToken+cronToken)
	result, err := s.api(roundTrip(func(*http.Request) (*http.Response, error) {
		resp := answer(http.StatusOK, typeJSON, "")
		resp.Body = brokenClose{strings.NewReader("{}"), cause}

		return resp, nil
	})).Call(s.T().Context(), port.FireflyRequest{OperationID: "getCron", Args: []string{cronToken}})
	s.Require().NoError(err)

	err = result.Body.Close()

	s.Require().ErrorIs(err, errRead)
	s.Require().EqualError(err, `close answer: broken input: "[token][cron token]"`)
}

// TestRedactedCause checks that a caller finds the same causes behind a redacted error.
func (s *APISuite) TestRedactedCause() {
	call := func(cause error) error {
		_, err := s.api(roundTrip(func(*http.Request) (*http.Response, error) {
			return nil, cause
		})).Call(s.T().Context(), port.FireflyRequest{OperationID: "getCron", Args: []string{cronToken}})

		return err
	}

	for _, cause := range []error{context.Canceled, context.DeadlineExceeded, io.ErrUnexpectedEOF} {
		err := call(fmt.Errorf("%s: %w", strconv.Quote(cronToken), cause))

		s.Require().ErrorIs(err, port.ErrTransport)
		s.Require().ErrorIs(err, cause)
		s.Require().EqualError(err, `transport: get /v1/cron/{cliToken}: "[cron token]": `+cause.Error())
	}

	s.Run("a timeout", func() {
		err := call(&net.OpError{Op: "read", Net: testToken, Err: os.ErrDeadlineExceeded})

		s.Require().EqualError(err, "transport: get /v1/cron/{cliToken}: read [token]: i/o timeout")
		netErr, ok := errors.AsType[net.Error](err)
		s.Require().True(ok)
		s.True(netErr.Timeout())
	})

	s.Run("an error without a secret stays the same", func() {
		meta := operationMeta{}

		s.Same(io.ErrUnexpectedEOF, newRedactor(testToken, &meta, nil).transport(io.ErrUnexpectedEOF))
	})
}
