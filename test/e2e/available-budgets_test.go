//go:build e2e

package e2e_test

// AvailableBudgetsSuite covers the available-budgets group. The API cannot create an available budget (section 12 of
// docs/architecture.md): list is covered by a JSON list, possibly empty, and get by an id from the list, otherwise by
// kind not-found. Before listing, the test stores a limit on its own budget through the API in a month of 2032 that no
// other test of the run uses; Firefly III 6.7.23 then keeps an available budget for that month, but the test does not
// rely on it.
type AvailableBudgetsSuite struct {
	groupSuite
}

func (s *AvailableBudgetsSuite) TestList() {
	shared := s.env.shared
	s.storeBudgetLimit(shared, s.storeBudget(shared), "2032-02-01", "2032-02-29", "20")

	// The server creates the available budget of a period with the first limit in it.
	s.Run("list --start --end lists the available budget of the range only", func() {
		in := s.allPages(shared, "available-budgets", "list", "--start", "2032-02-01", "--end", "2032-02-29")
		s.Require().Len(in, 1, "the limit created one available budget")
		s.Equal("available_budgets", s.str(in[0], "type"))
		s.Regexp(`^2032-02-01T`, s.str(in[0], "attributes", "start"))
		s.Regexp(`^2032-02-29T`, s.str(in[0], "attributes", "end"))

		out := s.allPages(shared, "available-budgets", "list", "--start", "2032-05-01", "--end", "2032-05-31")
		s.NotContains(s.ids(out), s.str(in[0], "id"))
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		s.storeBudgetLimit(shared, s.storeBudget(shared), "2032-03-01", "2032-03-31", "1")

		s.requireSecondPage(shared, "available-budgets")
	})

	s.Run("list takes no positional argument", func() {
		s.requireUsage(s.run(shared, "available-budgets", "list", "x"),
			`error: usage error: available-budgets list: unexpected argument "x", `+
				`see 'firefly help available-budgets list'`)
	})
}

func (s *AvailableBudgetsSuite) TestGet() {
	shared := s.env.shared
	s.storeBudgetLimit(shared, s.storeBudget(shared), "2032-03-01", "2032-03-31", "30")

	s.Run("get prints an available budget of the list by id, or not found without one", func() {
		listed := s.allPages(shared, "available-budgets", "list", "--start", "2032-03-01", "--end", "2032-03-31")
		if len(listed) == 0 {
			s.requireNotFound(s.run(shared, "available-budgets", "get", unknownID))

			return
		}
		id := s.str(listed[len(listed)-1], "id")

		got := s.requireJSON(s.run(shared, "available-budgets", "get", id))

		s.Equal("available_budgets", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "available-budgets", "get", unknownID))
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "available-budgets", "get"),
			"error: usage error: available-budgets get: missing argument <id>, see 'firefly help available-budgets get'")
	})
}

func (s *AvailableBudgetsSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help available-budgets lists the verbs of the group", func() {
		res := s.run(shared, "help", "available-budgets")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{"get", "list"} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "available-budgets", "frob"),
			`error: usage error: unknown command "available-budgets frob", see 'firefly help available-budgets'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "available-budgets"),
			"error: usage error: no command given, see 'firefly help available-budgets'")
	})
}
