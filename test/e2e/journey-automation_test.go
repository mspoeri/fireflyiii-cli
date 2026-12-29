//go:build e2e

package e2e_test

// AutomationSuite covers what Firefly III does on its own once ff3 has started it: rules and webhooks.
type AutomationSuite struct {
	groupSuite
}

// TestRule uses a fresh instance, because firing a rule changes journals (docs/development.md, "Writing end-to-end
// tests").
func (s *AutomationSuite) TestRule() {
	fresh := s.env.fresh(s.T())

	s.Run("fire applies the own rule to the transaction of the account in the range only and prints nothing", func() {
		match := s.storeRuleMatch(fresh, "2026-07-14")
		out := s.storeRuleMatch(fresh, "2026-07-14")

		res := s.run(fresh, "rules", "fire", "--start", "2026-07-01", "--end", "2026-07-31", "--accounts",
			match.account, match.rule)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Equal(match.notes, s.splitNotes(fresh, match.transaction), "the rule must set the notes")
		s.Nil(s.splitNotes(fresh, match.elsewhere), "a transaction of another account must not change")

		res = s.run(fresh, "rules", "fire", "--start", "2026-08-01", "--end", "2026-08-31", "--accounts", out.account,
			out.rule)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Nil(s.splitNotes(fresh, out.transaction), "a transaction outside the range must not change")
	})
}

func (s *AutomationSuite) TestWebhook() {
	shared := s.env.shared

	s.Run("trigger-transaction of the own webhook for an own transaction exits 0 and prints nothing", func() {
		id, _ := s.storeWebhook(shared)
		transaction := s.storeOwnTransaction(shared)

		res := s.run(shared, "webhooks", "trigger-transaction", id, transaction)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Len(s.messageIDs(shared, id), 1, "the trigger must create one message")
	})
}
