//go:build e2e

package e2e_test

import (
	"net/http"
	"strings"
)

// testEmailPath is the path below /api of a test notification by email.
const testEmailPath = "/v1/notifications/test/email"

// NotificationsSuite covers the notifications group, an operation the server serves beyond the spec (overlay). A test
// notification changes no state; the harness sends mail to the log, so it runs on the shared instance.
type NotificationsSuite struct {
	groupSuite
}

// requests returns how many test notifications by email f was asked for, read from its access log, because a
// notification leaves no other trace.
func (s *NotificationsSuite) requests(f *firefly) int {
	s.T().Helper()

	logs, err := docker(s.T().Context(), "logs", f.name)
	s.Require().NoError(err)
	s.Require().Zero(logs.exitCode, logs.stderr)

	return strings.Count(logs.stdout+logs.stderr, `"GET /api`+testEmailPath+` `)
}

func (s *NotificationsSuite) TestTest() {
	s.Run("test sends a test notification through the email channel", func() {
		res := s.run(s.env.shared, "notifications", "test", "email")

		// Firefly III 6.7.23 answers 204 without a body, a result of kind empty: nothing on stdout.
		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
	})

	s.Run("test --batch reports an empty result as kind empty with a null body", func() {
		res := s.runWith(s.env.shared, cliInput{stdin: `{"path":{"channel":"email"}}` + "\n"},
			"notifications", "test", "--batch")

		s.Require().Zero(res.exitCode, res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 1, res.stdout)
		s.Equal("ok", lines[0].Result)
		s.Equal("empty", lines[0].Kind)
		s.JSONEq("null", string(lines[0].Body))
	})

	s.Run("test with --read-only or FIREFLY_READ_ONLY is a usage error and sends nothing", func() {
		shared := s.env.shared
		before := s.requests(shared)
		// One request that is sent proves that the log shows it.
		status, _ := s.api(shared, http.MethodGet, testEmailPath, "")
		s.Require().Equal(http.StatusNoContent, status)

		s.requireUsage(s.run(shared, readOnlyFlag, "notifications", "test", "email"),
			readOnlyLine("notifications test"))
		s.requireUsage(s.runWith(shared, cliInput{env: map[string]string{envReadOnly: "true"}},
			"notifications", "test", "email"), readOnlyLine("notifications test"))
		s.Equal(before+1, s.requests(shared), "only the request of the test itself")
	})

	s.Run("test without the channel is a usage error", func() {
		s.requireUsage(s.run(s.env.shared, "notifications", "test"),
			"error: usage error: notifications test: missing argument <channel>, see 'ff3 help notifications test'")
	})
}
