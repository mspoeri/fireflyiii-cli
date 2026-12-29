//go:build unit

package firefly

import (
	"bytes"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const unauthenticatedBody = `{"message":"Unauthenticated.","exception":"AuthenticationException"}`

var _ port.ConnectionTester = (*Tester)(nil)

type TesterSuite struct {
	suite.Suite

	logs bytes.Buffer
}

func (s *TesterSuite) tester() *Tester {
	s.T().Helper()

	return NewTester(slog.New(slog.NewTextHandler(&s.logs, &slog.HandlerOptions{Level: slog.LevelDebug})), 0)
}

// serve starts a server that gives the same answer to everybody. It returns its address and the headers of the last
// request.
func (s *TesterSuite) serve(status int, contentType, body string) (string, *http.Header) {
	s.T().Helper()
	var got http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Equal("/api/v1/about", r.URL.Path)
		got = r.Header
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Location", "/login")
		w.WriteHeader(status)
		_, err := w.Write([]byte(body))
		s.NoError(err)
	}))
	s.T().Cleanup(server.Close)

	return server.URL, &got
}

func (s *TesterSuite) TestProbe() {
	s.Run("the answer of Firefly III to a request without a token passes", func() {
		address, got := s.serve(http.StatusUnauthorized, typeJSON, unauthenticatedBody)

		s.Require().NoError(s.tester().Probe(s.T().Context(), address))

		s.NotContains(*got, "Authorization")
		s.Contains(got.Get("Accept"), typeJSON) // else Firefly III answers with a redirect to its login page
	})

	for name, tc := range map[string]struct {
		status            int
		contentType, body string
		kind              error
	}{
		"success without a token": {http.StatusOK, typeJSON, `{"data":{"version":"6.7.23"}}`, port.ErrUnexpected},
		"a web page":              {http.StatusOK, "text/html", "<html>", port.ErrUnexpected},
		"nothing":                 {http.StatusOK, typeJSON, "", port.ErrUnexpected},
		"another refusal":         {http.StatusUnauthorized, typeJSON, `{"message":"Log in"}`, port.ErrUnauthorized},
		"a login page":            {http.StatusFound, "text/html", "", port.ErrRedirected},
		"a failure":               {http.StatusBadGateway, "text/html", "", port.ErrServer},
	} {
		s.Run(name, func() {
			address, _ := s.serve(tc.status, tc.contentType, tc.body)

			s.Require().ErrorIs(s.tester().Probe(s.T().Context(), address), tc.kind)
		})
	}

	s.Run("the error of a refused connection can be read", func() {
		listener, err := (&net.ListenConfig{}).Listen(s.T().Context(), "tcp", "127.0.0.1:0")
		s.Require().NoError(err)
		address := listener.Addr().String()
		s.Require().NoError(listener.Close())

		err = s.tester().Probe(s.T().Context(), "http://"+address)

		s.Require().ErrorIs(err, port.ErrTransport)
		s.Require().EqualError(err,
			"transport: get /v1/about: dial tcp "+address+": connect: connection refused")
	})
}

func (s *TesterSuite) TestVersion() {
	s.Run("sends the token and returns the version", func() {
		address, got := s.serve(http.StatusOK, typeJSON, `{"data":{"version":"6.7.23"}}`)

		version, err := s.tester().Version(s.T().Context(), address+"/", testToken)

		s.Require().NoError(err)
		s.Equal("6.7.23", version)
		s.Equal("Bearer "+testToken, got.Get("Authorization"))
		s.NotContains(s.logs.String(), testToken)
	})

	for name, body := range map[string]string{
		"no version":              `{"data":{}}`,
		"an empty version":        `{"data":{"version":""}}`,
		"a control character":     `{"data":{"version":"6\u001b[2J"}}`,
		"a text that is too long": `{"data":{"version":"` + string(bytes.Repeat([]byte("6"), 101)) + `"}}`,
	} {
		s.Run(name, func() {
			address, _ := s.serve(http.StatusOK, typeJSON, body)

			_, err := s.tester().Version(s.T().Context(), address, testToken)

			s.Require().ErrorIs(err, port.ErrUnexpected)
		})
	}

	s.Run("no JSON object", func() {
		address, _ := s.serve(http.StatusOK, typeJSON, "[]")

		_, err := s.tester().Version(s.T().Context(), address, testToken)

		s.Require().ErrorIs(err, port.ErrAnswer)
	})

	s.Run("a wrong token", func() {
		address, _ := s.serve(http.StatusUnauthorized, typeJSON, unauthenticatedBody)

		_, err := s.tester().Version(s.T().Context(), address, testToken)

		s.Require().ErrorIs(err, port.ErrUnauthorized)
	})
}

func (s *TesterSuite) TestCheck() {
	s.Require().NoError(s.tester().Check(testURL, testToken))
	s.Require().ErrorIs(s.tester().Check(testURL, ""), port.ErrTokenEmpty)
	s.Require().ErrorIs(s.tester().Check("ftp://x", testToken), port.ErrURLInvalid)
	// Settings that cannot be used are found before a request.
	s.Require().ErrorIs(s.tester().Probe(s.T().Context(), ""), port.ErrURLEmpty)
}

func (s *TesterSuite) TestTimeout() {
	transport, ok := NewTester(slog.New(slog.DiscardHandler), time.Minute).transport.(*http.Transport)

	s.Require().True(ok)
	s.Equal(time.Minute, transport.ResponseHeaderTimeout)
}

func TestTester(t *testing.T) {
	suite.Run(t, new(TesterSuite))
}
