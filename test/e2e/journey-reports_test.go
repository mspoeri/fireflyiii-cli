//go:build e2e

package e2e_test

import "slices"

// ReportsSuite covers the numbers that Firefly III computes from bookings: insight, chart and summary, and the export
// of its data.
type ReportsSuite struct {
	insightBase
}

func (s *ReportsSuite) TestInsight() {
	all := s.cases()
	c := all[slices.IndexFunc(all, func(c insightCase) bool { return c.verb == categoryExpenses })]

	s.Run(c.verb+" "+c.labels+" and --accounts filter together", func() {
		id := c.values[0]

		s.Equal(map[string]string{id: c.filtered[id]},
			s.differences(s.insight(c.verb, c.labels, id, "--accounts", c.account)))
	})
}

func (s *ReportsSuite) TestChart() {
	shared := s.env.shared
	d := s.storeChartData(shared)
	month := chartDay("2035-03-01")

	// The transfer between the two accounts is neither earned nor spent, so both values were sent.
	s.Run("get-balance with both own accounts leaves out the transfer between them", func() {
		balance := s.chart(shared, d.currency, "get-balance", "--accounts", d.account, "--accounts", d.savings)

		s.Equal(map[string]map[string]string{"earned": {month: "100"}, "spent": {month: "-81"}}, balance)
	})
}

func (s *ReportsSuite) TestSummary() {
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
}

// TestExport covers an export without a filter. The CLI runs in a container without a terminal, so its stdout is a
// pipe: what the test reads is what the next program in a pipe gets.
func (s *ReportsSuite) TestExport() {
	shared := s.env.shared
	all := s.exports()
	accounts := all[slices.IndexFunc(all, func(e export) bool { return e.verb == accountsExport })]

	s.Run(accounts.verb+" prints the CSV file unchanged, with the own object", func() {
		id, want := accounts.store(shared)

		res := s.run(shared, "data", accounts.verb)

		rows := s.requireCSV(res, accounts.header)
		i := slices.IndexFunc(rows, func(row []string) bool { return row[1] == id })
		s.Require().GreaterOrEqual(i, 0, "no row with the id %s in:\n%s", id, res.stdout)
		got := map[string]string{}
		for name := range want {
			got[name] = s.column(accounts.header, rows[i], name)
		}
		s.Equal(want, got)
		s.requireSameBytes(shared, accounts.path, res)
	})
}
