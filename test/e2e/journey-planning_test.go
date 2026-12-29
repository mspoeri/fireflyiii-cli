//go:build e2e

package e2e_test

// PlanningSuite covers what lies ahead: budget limits, bills, piggy banks and recurrences.
type PlanningSuite struct {
	groupSuite
}

func (s *PlanningSuite) TestBudget() {
	shared := s.env.shared

	s.Run("store-limit stores a limit on the budget of the path", func() {
		id := s.storeBudget(shared)
		body := `{"start":"2027-04-01","end":"2027-04-30","amount":"100","currency_code":"` + seededPrimaryCurrency +
			`","notes":"e2e"}`

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "budgets", "store-limit", id))

		s.Equal("budget_limits", s.str(stored, "data", "type"))
		s.Equal(id, s.str(stored, "data", "attributes", "budget_id"))
		s.equalDecimal("100", s.str(stored, "data", "attributes", "amount"))
		limit := s.budgetLimit(shared, id, s.str(stored, "data", "id"))
		s.Require().NotNil(limit, "the limit must exist")
		s.equalDecimal("100", s.str(limit, "amount"))
	})
}

func (s *PlanningSuite) TestBill() {
	shared := s.env.shared

	// The pay dates are those of the range after the last payment in it.
	s.Run("get --start --end lists the pay dates still open and the payments of the range", func() {
		id, _ := s.storeBill(shared, "bills", "2028-02-05")
		group := s.storeBillPayment(shared, id, "2028-02-05", "15")

		got := s.requireJSON(s.run(shared, "bills", "get", "--start", "2028-02-01", "--end", "2028-03-31", id))

		s.Equal([]any{"2028-03-05T00:00:00+00:00"}, s.items(got, "data", "attributes", "pay_dates"))
		paid := s.items(got, "data", "attributes", "paid_dates")
		s.Require().Len(paid, 1)
		s.Equal(group, s.str(paid[0], "transaction_group_id"))
	})
}

func (s *PlanningSuite) TestPiggyBank() {
	shared := s.env.shared

	// The flow of docs/scripting.md, get | jq | update.
	s.Run("update takes the IDs of a get response", func() {
		id, group := s.storeGroupedPiggyBank(shared, s.fundedAccount(shared))
		got := s.field(s.requireJSON(s.run(shared, "piggy-banks", "get", id)), "data", "attributes")
		account := s.items(got, "accounts")[0]
		body := s.jsonBody(map[string]any{
			"object_group_id": s.field(got, "object_group_id"),
			"accounts":        []any{map[string]any{"account_id": s.field(account, "account_id"), "current_amount": "7"}},
		})

		s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "piggy-banks", "update", id))

		after := s.piggy(shared, id)
		s.equalDecimal("7", s.str(after, "current_amount"))
		s.Equal(group, s.str(after, "object_group_id"))
	})
}

func (s *PlanningSuite) TestRecurrence() {
	shared := s.env.shared

	s.Run("trigger --date creates the transaction of the occurrence on that date", func() {
		id, title := s.storeRecurrence(shared)

		created := s.items(s.requireJSON(s.run(shared, "recurrences", "trigger", "--date", "2030-03-01", id)), "data")

		s.Require().NotEmpty(created, "trigger must create the transaction of the occurrence")
		for _, group := range created {
			s.Equal("transactions", s.str(group, "type"))
			splits := s.items(group, "attributes", "transactions")
			s.Require().NotEmpty(splits)
			s.Equal(title+" transaction", s.str(splits[0], "description"))
		}
		s.NotNil(s.apiData(shared, "/v1/transactions/"+s.str(created[0], "id")), "the transaction must exist")
	})
}
