//go:build e2e

package e2e_test

// NotificationsSuite covers the notifications group, an operation the server serves beyond the spec (overlay). A test
// notification changes no state; the harness sends mail to the log, so it runs on the shared instance.
type NotificationsSuite struct {
	groupSuite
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

	s.Run("test without the channel is a usage error", func() {
		s.requireUsage(s.run(s.env.shared, "notifications", "test"),
			"error: usage error: notifications test: missing argument <channel>, see 'firefly help notifications test'")
	})
}
