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

		// Firefly III 6.7.25 answers 204 without a body, a result of kind empty: nothing on stdout.
		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
	})
}
