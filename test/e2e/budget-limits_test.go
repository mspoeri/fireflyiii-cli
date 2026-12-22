//go:build e2e

package e2e_test

// BudgetLimitsSuite covers the budget-limits group. There is no store of its own: the limits come from
// `budgets store-limit` on a budget the test created itself (section 12 of docs/architecture.md), here through the
// API, in months of 2031 that no other test of the run uses. The list is always restricted to the test's own month;
// the overlay adds its paging flags (section 14 of docs/architecture.md).
type BudgetLimitsSuite struct {
	groupSuite
}

func (s *BudgetLimitsSuite) TestList() {
	shared := s.env.shared
	budget := s.storeBudget(shared)
	limit := s.storeBudgetLimit(shared, budget, "2031-04-01", "2031-04-30", "40")

	s.Run("list --start --end contains the own limit of the range", func() {
		list := s.requireJSON(s.run(shared, "budget-limits", "list", "--start", "2031-04-01", "--end", "2031-04-30"))

		var found any
		for _, item := range s.items(list, "data") {
			if s.str(item, "id") == limit {
				found = item
			}
		}
		s.Require().NotNil(found, "limit %s not in %v", limit, list)
		s.Equal("budget_limits", s.str(found, "type"))
		s.Equal(budget, s.str(found, "attributes", "budget_id"))
		s.equalDecimal("40", s.str(found, "attributes", "amount"))
	})

	s.Run("list --start --end does not contain the own limit outside the range", func() {
		list := s.requireJSON(s.run(shared, "budget-limits", "list", "--start", "2031-05-01", "--end", "2031-05-31"))

		s.NotContains(s.ids(s.items(list, "data")), limit)
	})

	// --start and --end are required query parameters in the spec.
	s.Run("list without --start is a usage error", func() {
		s.requireUsage(s.run(shared, "budget-limits", "list", "--end", "2031-04-30"),
			"error: usage error: budget-limits list: missing flag --start, see 'firefly help budget-limits list'")
	})

	s.Run("list takes no positional argument", func() {
		s.requireUsage(s.run(shared, "budget-limits", "list", "x"),
			`error: usage error: budget-limits list: unexpected argument "x", see 'firefly help budget-limits list'`)
	})

	s.Run("list --page --limit pages through the own limits of the range", func() {
		limits := []string{
			s.storeBudgetLimit(shared, s.storeBudget(shared), "2031-06-01", "2031-06-30", "1"),
			s.storeBudgetLimit(shared, s.storeBudget(shared), "2031-06-01", "2031-06-30", "2"),
			s.storeBudgetLimit(shared, s.storeBudget(shared), "2031-06-01", "2031-06-30", "3"),
		}

		s.requirePaged(limits, func(page string) any {
			return s.requireJSON(s.run(shared, "budget-limits", "list", "--start", "2031-06-01", "--end", "2031-06-30",
				"--page", page, "--limit", "1"))
		})
	})

	s.Run("list without --end is a usage error", func() {
		s.requireUsage(s.run(shared, "budget-limits", "list", "--start", "2031-06-01"),
			"error: usage error: budget-limits list: missing flag --end, see 'firefly help budget-limits list'")
	})

	s.Run("list without --start and --end is one usage error that names both in spec order", func() {
		s.requireUsage(s.run(shared, "budget-limits", "list"),
			"error: usage error: budget-limits list: missing flags --start, --end, "+
				"see 'firefly help budget-limits list'")
	})
}

func (s *BudgetLimitsSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help budget-limits lists the verb of the group", func() {
		res := s.run(shared, "help", "budget-limits")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Contains(res.stdout, "list")
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "budget-limits", "frob"),
			`error: usage error: unknown command "budget-limits frob", see 'firefly help budget-limits'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "budget-limits"),
			"error: usage error: no command given, see 'firefly help budget-limits'")
	})
}
