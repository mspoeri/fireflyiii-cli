//go:build e2e

package e2e_test

import (
	"strings"
)

// DatesSuite covers the dates that ff3 sends: YYYY-MM-DD in flags and arguments, and the other notations that its
// looser rule for bodies lets through. Firefly III must take them. The unit tests cover what ff3 refuses.
type DatesSuite struct {
	groupSuite
}

// TestBatchGoesOn covers the lines around one with a wrong date.
func (s *DatesSuite) TestBatchGoesOn() {
	shared := s.env.shared
	account := s.storeAccount(shared)
	group, _ := s.storeTransaction(shared, withdrawal(account, "e2e date "+randomSuffix(), "2026-08-14", "1"))

	s.Run("transactions list --batch reports the date and sends the other lines", func() {
		good := `{"query":{"start":"2026-08-14","end":"2026-08-14","limit":1000}}` + "\n"
		stdin := good + `{"query":{"start":"2026-08-1x","end":"2026-08-14","limit":1000}}` + "\n" + good

		res := s.runWith(shared, cliInput{stdin: stdin}, "transactions", "list", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		s.Equal("invalid", lines[1].Result)
		s.True(strings.HasPrefix(lines[1].Error, "query start: "), lines[1].Error)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Contains(s.ids(s.items(s.decodeJSON(lines[i].Body), "data")), group)
		}
	})
}

// TestAccepted covers the one form that ff3 takes in flags and arguments, with a leap day.
func (s *DatesSuite) TestAccepted() {
	shared := s.env.shared
	const day = "2028-02-29"
	account := s.storeAccount(shared)
	group, _ := s.storeTransaction(shared, withdrawal(account, "e2e leap day "+randomSuffix(), day, "1"))
	// The rule stays on the shared instance, so it must not match the transactions of other tests.
	rule := s.storeRule(shared, s.storeRuleGroup(shared), randomSuffix(), "e2e notes")

	for _, args := range [][]string{
		{"insight", "expense-total", "--start", day, "--end", day},
		{"autocomplete", "get-accounts", "--date", day},
		{"chart", "get-balance", "--start", day, "--end", "2028-03-01"},
		{"rules", "test", "--start", day, "--end", day, rule},
		{"currencies", "list-account", "--date", day, "EUR"},
	} {
		s.Run(args[0]+" "+args[1]+" takes a leap day", func() {
			s.requireJSON(s.run(shared, args...))
		})
	}

	s.Run("transactions list takes a leap day and filters by it", func() {
		s.Contains(s.ids(s.allPages(shared, "transactions", "list", "--start", day, "--end", day)), group)
		s.NotContains(s.ids(s.allPages(shared, "transactions", "list", "--start", "2028-03-01")), group)
	})

	s.Run("recurrences trigger takes a day", func() {
		id, title := s.storeRecurrence(shared)

		created := s.items(s.requireJSON(s.run(shared, "recurrences", "trigger", "--date", "2030-03-01", id)), "data")

		s.Require().Len(created, 1)
		s.Equal(title+" transaction", s.str(s.items(created[0], "attributes", "transactions")[0], "description"))
	})
}

// TestBody covers dates in bodies, which keep their looser rule: the dates that `get` prints, many with a time, must do
// for `update`, and a transaction has a time.
func (s *DatesSuite) TestBody() {
	shared := s.env.shared
	account := s.storeAccount(shared)
	budget := s.storeBudget(shared)
	recurrence, _ := s.storeRecurrence(shared)
	bill, _ := s.storeBill(shared, "bills", "2026-01-31")
	tag := s.str(s.apiStore(shared, "/v1/tags", `{"tag":"e2e tag `+randomSuffix()+`","date":"2026-01-31"}`), "id")

	s.Run("transactions store takes a time with an offset, and Firefly III books it in its own time zone", func() {
		for date, want := range map[string]string{
			"2026-01-31T23:30:00-05:00": "2026-02-01T04:30:00+00:00",
			"2026-01-31T10:00:00+01:00": "2026-01-31T09:00:00+00:00",
		} {
			body := s.jsonBody(withdrawal(account, "e2e time "+randomSuffix(), date, "1"))

			stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "store"))

			s.Equal(want, s.str(s.items(stored, "data", "attributes", "transactions")[0], "date"))
		}
	})

	for _, tc := range []struct {
		group, id string
		fields    []string
	}{
		{"tags", tag, []string{"date"}},
		{"bills", bill, []string{"date"}},
		{"piggy-banks", s.storePiggyBank(shared, account), []string{"start_date"}},
		{"recurrences", recurrence, []string{"first_date", "repeat_until"}},
	} {
		s.Run(tc.group+" update takes the dates that get prints", func() {
			attributes := s.field(s.requireJSON(s.run(shared, tc.group, "get", tc.id)), "data", "attributes")
			body := map[string]any{}
			for _, field := range tc.fields {
				body[field] = s.str(attributes, field)
			}
			if tc.group == "recurrences" { // an update needs the transactions
				kept := s.str(s.items(attributes, "transactions")[0], "id")
				body["transactions"] = []any{map[string]string{"id": kept}}
			}

			res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, tc.group, "update", tc.id)

			updated := s.field(s.requireJSON(res), "data", "attributes")
			for _, field := range tc.fields {
				s.Equal(body[field], s.str(updated, field), field)
			}
		})
	}

	s.Run("transactions update takes the date that get prints", func() {
		id, journal := s.storeTransaction(shared,
			withdrawal(account, "e2e time "+randomSuffix(), "2026-01-31T10:00:00+00:00", "1"))
		split := func(res dockerResult) any {
			return s.items(s.requireJSON(res), "data", "attributes", "transactions")[0]
		}
		date := s.str(split(s.run(shared, "transactions", "get", id)), "date")
		body := s.jsonBody(map[string]any{"transactions": []any{
			map[string]any{"transaction_journal_id": journal, "date": date},
		}})

		res := s.runWith(shared, cliInput{stdin: body}, "transactions", "update", id)

		s.Equal(date, s.str(split(res), "date"))
	})

	s.Run("budgets update-limit takes the dates that list-limit prints", func() {
		limit := s.storeBudgetLimit(shared, budget, "2026-01-01", "2026-01-31", "5")
		listed := s.items(s.requireJSON(s.run(shared, "budgets", "list-limit", budget)), "data")
		s.Require().Len(listed, 1)
		dates := map[string]string{
			"start": s.str(listed[0], "attributes", "start"), "end": s.str(listed[0], "attributes", "end"),
		}

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(dates)}, "budgets", "update-limit", budget, limit)

		updated := s.field(s.requireJSON(res), "data", "attributes")
		s.Equal(dates["start"], s.str(updated, "start"))
		s.Equal(dates["end"], s.str(updated, "end"))
	})
}
