//go:build e2e

package e2e_test

// SummarySuite covers the summary group. The summary covers all accounts of the owner, whom all suites share, and has
// one entry per kind of sum and currency. The test books in an own currency in March 2036, a month no other suite
// uses, and asserts only the entries of that currency.
type SummarySuite struct {
	groupSuite
}

// storeSummaryData books on own objects in the currency on f through the API, not the CLI. In March 2036 the account
// gets 100, spends 10 (with a budget limited to 50 and a paid bill) and 3 and moves 5 to another own account; a
// second bill of 30 to 50 stays unpaid. A withdrawal of 1000 in April must not be in any sum of March.
func (s *groupSuite) storeSummaryData(f *firefly, currency ownCurrency) {
	s.T().Helper()

	account, _ := s.storeCurrencyAccount(f, currency)
	savings, _ := s.storeCurrencyAccount(f, currency)
	shop, employer := s.storeExpenseAccount(f), s.storeRevenueAccount(f)
	budget := s.storeBudget(f)
	s.storeCurrencyLimit(f, budget, "2036-03-01", "2036-03-31", "50", currency)
	paid := s.storeCurrencyBill(f, currency, "10", "20")
	s.storeCurrencyBill(f, currency, "30", "50")
	s.book(
		f,
		booking{kind: "deposit", from: employer, to: account, date: "2036-03-05", amount: "100"},
		booking{
			kind: "withdrawal", from: account, to: shop, date: "2036-03-10", amount: "10",
			fields: map[string]any{"budget_id": budget, "bill_id": paid},
		},
		booking{kind: "withdrawal", from: account, to: shop, date: "2036-03-12", amount: "3"},
		booking{kind: "transfer", from: account, to: savings, date: "2036-03-14", amount: "5"},
		booking{kind: "withdrawal", from: account, to: shop, date: "2036-04-12", amount: "1000"},
	)
}

// storeCurrencyBill creates an active monthly bill of lowest to highest in the currency, first due on 2036-03-05, on f
// through the API, not the CLI, and returns its id.
func (s *groupSuite) storeCurrencyBill(f *firefly, currency ownCurrency, lowest, highest string) string {
	s.T().Helper()

	body := bill(newBillName(), "2036-03-05")
	delete(body, "currency_code")
	body["currency_id"], body["amount_min"], body["amount_max"] = currency.id, lowest, highest

	return s.str(s.apiStore(f, "/v1/bills", s.jsonBody(body)), "id")
}

// summaryValues returns the monetary values of the entries of a summary in the currency by their keys. The spec
// declares them as numbers, 6.7.23 sends decimal strings.
func (s *groupSuite) summaryValues(summary any, currency ownCurrency) map[string]string {
	s.T().Helper()

	entries, ok := summary.(map[string]any)
	s.Require().True(ok, "not an object: %v", summary)
	values := map[string]string{}
	for key, entry := range entries {
		if s.str(entry, "currency_code") == currency.code {
			s.Equal(key, s.str(entry, "key"))
			values[key] = s.decimal(s.str(entry, "monetary_value"))
		}
	}

	return values
}

func (s *SummarySuite) TestGetBasic() {
	shared := s.env.shared
	currency := s.storeOwnCurrency(shared)
	s.storeSummaryData(shared, currency)
	march := map[string]string{
		"balance-in-" + currency.code:       "87",
		"spent-in-" + currency.code:         "-13",
		"earned-in-" + currency.code:        "100",
		"bills-paid-in-" + currency.code:    "10",
		"bills-unpaid-in-" + currency.code:  "-40",
		"left-to-spend-in-" + currency.code: "40",
		"net-worth-in-" + currency.code:     "87",
	}

	s.Run("get-basic has every sum of the own currency in the date range", func() {
		summary := s.requireJSON(s.run(shared, "summary", "get-basic", "--start", "2036-03-01", "--end", "2036-03-31"))

		s.Equal(march, s.summaryValues(summary, currency))
	})

	s.Run("get-basic sums up to --end", func() {
		summary := s.requireJSON(s.run(shared, "summary", "get-basic", "--start", "2036-03-01", "--end", "2036-03-11"))

		values := s.summaryValues(summary, currency)
		s.Equal("-10", values["spent-in-"+currency.code])
		s.Equal("90", values["net-worth-in-"+currency.code])
	})

	// The spec calls the parameter currency_code, which 6.7.23 ignores silently; the overlay renames it to code
	// (docs/firefly-iii-api.md, "Query parameters").
	s.Run("get-basic --code has the sums of that currency only", func() {
		other := s.storeOwnCurrency(shared)
		s.storeSummaryData(shared, other)

		summary := s.requireJSON(s.run(shared, "summary", "get-basic", "--start", "2036-03-01", "--end", "2036-03-31",
			"--code", currency.code))

		s.Equal(march, s.summaryValues(summary, currency))
		entries, ok := summary.(map[string]any)
		s.Require().True(ok, "not an object: %v", summary)
		for key, entry := range entries {
			s.Equal(currency.code, s.str(entry, "currency_code"), "currency of %s", key)
		}
	})

	s.Run("get-basic with an unknown currency is rejected with the field message", func() {
		res := s.run(shared, "summary", "get-basic", "--start", "2036-03-01", "--end", "2036-03-31", "--code", "NOPE")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The selected code is invalid\.\n`+
			`  code: The selected code is invalid\.$`)
	})

	s.Run("get-basic --batch reports the missing query parameters of an envelope and sends the others", func() {
		stdin := `{"query":{"start":"2036-03-01"}}` + "\n{}\n" +
			`{"query":{"start":"2036-03-01","end":"2036-03-31","code":"` + currency.code + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "summary", "get-basic", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for i, reason := range []string{"missing query parameter end", "missing query parameters start, end"} {
			s.Equal("invalid", lines[i].Result)
			s.Equal("invalid-request", lines[i].Kind)
			s.Equal(reason, lines[i].Error)
		}
		s.Equal("ok", lines[2].Result)
		s.Equal(march, s.summaryValues(s.decodeJSON(lines[2].Body), currency))
	})
}

func (s *SummarySuite) TestUsage() {
	shared := s.env.shared

	s.Run("dates that are too early are rejected with one line per field, sorted", func() {
		s.requireFailure(s.run(shared, "summary", "get-basic", "--start", "1970-01-01", "--end", "1970-01-01"), 1,
			`(?m)^error: firefly api: rejected: The start must be a date after 1970-01-02\. \(and 1 more error\)\n`+
				`  end: The end must be a date after 1970-01-02\.\n`+
				`  start: The start must be a date after 1970-01-02\.$`)
	})
}
