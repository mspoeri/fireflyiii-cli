//go:build e2e

package e2e_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

const (
	// shutdownDelay is long enough to observe the failing readiness probe, short enough to keep the test fast.
	shutdownDelay = 10 * time.Second
)

type ServerSuite struct {
	suite.Suite
}

func (s *ServerSuite) SetupSuite() {
	requireImage(s.T(), envServerImage)
}

// ready starts a container and waits until the readiness probe answers 200.
func (s *ServerSuite) ready(env map[string]string) container {
	s.T().Helper()

	c := startServer(s.T(), env)
	waitForStatus(s.T(), c.apiURL+"/healthz/ready", 200, readyTimeout)

	return c
}

func (s *ServerSuite) TestEndpoints() {
	s.Run("probes and internal endpoints answer", func() {
		c := s.ready(nil)

		live := getResponse(s.T(), c.apiURL+"/healthz/live").code
		pprof := getResponse(s.T(), c.internalURL+"/debug/pprof/").code

		s.Equal(200, live)
		s.Equal(200, pprof)
	})

	s.Run("an unknown route is a 404 recorded under the route label unmatched", func() {
		c := s.ready(nil)

		code := getResponse(s.T(), c.apiURL+"/no/such/route").code
		metrics := getResponse(s.T(), c.internalURL+"/metrics").body

		s.Equal(404, code)
		s.Contains(metrics, "# TYPE http_requests_total counter")
		s.Contains(metrics, "# TYPE http_request_duration_seconds histogram")
		s.Contains(metrics, `http_requests_total{method="GET",route="unmatched",status="404"} 1`)
	})

	s.Run("the API port does not serve the internal endpoints", func() {
		c := s.ready(nil)

		metrics := getResponse(s.T(), c.apiURL+"/metrics").code
		pprof := getResponse(s.T(), c.apiURL+"/debug/pprof/").code

		s.Equal(404, metrics)
		s.Equal(404, pprof)
	})
}

func (s *ServerSuite) TestGreetings() {
	s.Run("a valid name returns the greeting and is counted under its route pattern", func() {
		c := s.ready(nil)

		res := getResponse(s.T(), c.apiURL+"/v1/greetings/Ada")
		metrics := getResponse(s.T(), c.internalURL+"/metrics").body

		s.Equal(200, res.code)
		s.Contains(res.contentType, "application/json")
		s.JSONEq(`{"message":"Hello, Ada"}`, res.body)
		s.Contains(metrics, `http_requests_total{method="GET",route="/v1/greetings/{name}",status="200"} 1`)
	})

	s.Run("a name violating the pattern returns the error body with status 400", func() {
		c := s.ready(nil)

		res := getResponse(s.T(), c.apiURL+"/v1/greetings/1bad")

		s.Equal(400, res.code)
		s.Contains(res.contentType, "application/json")
		var body struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		s.Require().NoError(json.Unmarshal([]byte(res.body), &body), res.body)
		s.Equal("invalid_request", body.Code)
		s.NotEmpty(body.Message)
	})

	s.Run("a name longer than 32 characters returns status 400", func() {
		c := s.ready(nil)

		res := getResponse(s.T(), c.apiURL+"/v1/greetings/"+strings.Repeat("a", 33))

		s.Equal(400, res.code)
	})
}

func (s *ServerSuite) TestConfiguration() {
	firstLine := func(c container) string {
		logs := strings.TrimSpace(c.logs(s.T()))
		line, _, _ := strings.Cut(logs, "\n")

		return line
	}

	s.Run("the default log format is JSON", func() {
		line := firstLine(s.ready(nil))

		s.True(json.Valid([]byte(line)), "first log line is not JSON: %q", line)
	})

	s.Run("FIREFLY_LOG_FORMAT=text switches to text logs", func() {
		line := firstLine(s.ready(map[string]string{"FIREFLY_LOG_FORMAT": "text"}))

		s.False(json.Valid([]byte(line)), "first log line is JSON: %q", line)
		s.Contains(line, "msg=")
	})

	s.Run("an invalid value makes the container exit with the usage code and name the setting", func() {
		res, err := docker(s.T().Context(), "run", "--rm", "--label", e2eLabel,
			"-e", "FIREFLY_SHUTDOWN_TIMEOUT=0s", image(s.T(), envServerImage))

		s.Require().NoError(err)
		s.Equal(2, res.exitCode)
		s.Contains(res.stderr, "shutdown-timeout must be positive")
	})
}

func (s *ServerSuite) TestImage() {
	s.Run("the running process is not root", func() {
		c := s.ready(nil)

		uids := strings.Fields(mustDocker(s.T(), "top", c.name, "-o", "pid,uid"))

		// Header, then pid and uid of the single process.
		s.Require().Len(uids, 4)
		s.Equal([]string{"PID", "UID"}, uids[:2])
		s.Equal(nonRootUser, uids[3])
	})
}

func (s *ServerSuite) TestShutdown() {
	s.Run("SIGTERM stops the container with exit code 0", func() {
		c := s.ready(nil)

		mustDocker(s.T(), "kill", "--signal", "SIGTERM", c.name)

		s.Equal("0", c.exitCode(s.T()))
	})

	s.Run("readiness fails during the shutdown delay while liveness keeps answering", func() {
		c := s.ready(map[string]string{"FIREFLY_SHUTDOWN_DELAY": shutdownDelay.String()})

		mustDocker(s.T(), "kill", "--signal", "SIGTERM", c.name)

		waitForStatus(s.T(), c.apiURL+"/healthz/ready", 503, shutdownDelay)
		live := getResponse(s.T(), c.apiURL+"/healthz/live").code
		s.Equal(200, live)
		s.Equal("0", c.exitCode(s.T()))
	})
}

func TestServerSuite(t *testing.T) {
	suite.Run(t, new(ServerSuite))
}
