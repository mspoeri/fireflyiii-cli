//go:build e2e

package e2e_test

import (
	"maps"
	"slices"
)

const (
	// chartPeriods is the value list of the --period flag of the chart commands, in spec order.
	chartPeriods = "1D, 1W, 1M, 3M, 6M, 1Y"
	// chartPreselected is the value list of the --preselected flag of the chart commands, in spec order. The overlay
	// removes the value empty of the spec, which 6.7.23 rejects (section 14 of docs/architecture.md).
	chartPreselected = "all, assets, liabilities"
)

// ChartSuite covers the chart group. The charts cover all objects of the owner, whom all suites share, and return one
// data set per object and currency. Every test books in an own currency in March 2035, a month no other suite uses,
// and asserts only the data sets of that currency.
type ChartSuite struct {
	groupSuite
}

// chartData is what one test of [ChartSuite] booked, see [ChartSuite.storeChartData].
type chartData struct {
	currency ownCurrency
	// account is the asset account of all bookings, savings the one that a transfer goes to.
	account, accountName string
	savings, savingsName string
	category             string
	// kept is the name of the budget that stays within its limit, exceeded the one that does not, unlimited the one
	// without a limit.
	kept, exceeded, unlimited string
}

// storeNamed creates an object with a unique name on f through the API endpoint path, not the CLI, and returns its id
// and name.
func (s *ChartSuite) storeNamed(f *firefly, path string) (string, string) {
	s.T().Helper()

	name := "e2e chart " + randomSuffix()

	return s.str(s.apiStore(f, path, `{"name":"`+name+`"}`), "id"), name
}

// storeChartData books on own objects on f through the API, not the CLI. In March 2035 the account gets 100 on the
// 5th, spends 10 on the 10th (budget kept, category), 3 on the 12th, 60 on the 14th (budget exceeded, category) and 8
// on the 16th (budget unlimited), and moves 5 to savings on the 20th. Both limits are 50 for March. A withdrawal of
// 1000 in April, with budget and category, must not be in any chart of March.
func (s *ChartSuite) storeChartData(f *firefly) chartData {
	s.T().Helper()

	d := chartData{currency: s.storeOwnCurrency(f)}
	d.account, d.accountName = s.storeCurrencyAccount(f, d.currency)
	d.savings, d.savingsName = s.storeCurrencyAccount(f, d.currency)
	categoryID, category := s.storeNamed(f, "/v1/categories")
	d.category = category
	keptID, kept := s.storeNamed(f, "/v1/budgets")
	exceededID, exceeded := s.storeNamed(f, "/v1/budgets")
	unlimitedID, unlimited := s.storeNamed(f, "/v1/budgets")
	d.kept, d.exceeded, d.unlimited = kept, exceeded, unlimited
	for _, budget := range []string{keptID, exceededID} {
		s.storeCurrencyLimit(f, budget, "2035-03-01", "2035-03-31", "50", d.currency)
	}

	shop, employer := s.storeExpenseAccount(f), s.storeRevenueAccount(f)
	in := func(budget string) map[string]any {
		return map[string]any{"budget_id": budget, "category_id": categoryID}
	}
	s.book(
		f,
		booking{kind: "deposit", from: employer, to: d.account, date: "2035-03-05", amount: "100"},
		booking{kind: "withdrawal", from: d.account, to: shop, date: "2035-03-10", amount: "10", fields: in(keptID)},
		booking{kind: "withdrawal", from: d.account, to: shop, date: "2035-03-12", amount: "3"},
		booking{kind: "withdrawal", from: d.account, to: shop, date: "2035-03-14", amount: "60", fields: in(exceededID)},
		booking{
			kind: "withdrawal", from: d.account, to: shop, date: "2035-03-16", amount: "8",
			fields: map[string]any{"budget_id": unlimitedID},
		},
		booking{kind: "transfer", from: d.account, to: d.savings, date: "2035-03-20", amount: "5"},
		booking{kind: "withdrawal", from: d.account, to: shop, date: "2035-04-12", amount: "1000", fields: in(keptID)},
	)

	return d
}

// chart runs `firefly chart verb` for March 2035 with the further flags on f and returns the entries of the data sets
// in the currency by their labels, with normalised amounts.
func (s *ChartSuite) chart(f *firefly, currency ownCurrency, verb string,
	flags ...string,
) map[string]map[string]string {
	s.T().Helper()

	args := append([]string{"chart", verb, "--start", "2035-03-01", "--end", "2035-03-31"}, flags...)
	entries := map[string]map[string]string{}
	for _, set := range s.inCurrency(s.items(s.requireJSON(s.run(f, args...))), currency) {
		label := s.str(set, "label")
		s.Require().NotContains(entries, label, "data set %q twice", label)
		entries[label] = s.decimals(set, "entries")
	}

	return entries
}

// chartDay returns the key of the data point of day (YYYY-MM-DD) in the entries of a chart over time.
func chartDay(day string) string {
	return day + "T00:00:00+00:00"
}

// TestGetAccountOverview always sends --preselected or --accounts: without them 6.7.23 shows the accounts of the
// preference frontpageAccounts, and stores the preference with the accounts that exist at that moment when it is
// missing.
func (s *ChartSuite) TestGetAccountOverview() {
	shared := s.env.shared
	d := s.storeChartData(shared)

	s.Run("get-account-overview --period 1D has the balance of the own account on every day", func() {
		overview := s.chart(shared, d.currency, "get-account-overview", "--preselected", "assets", "--period", "1D")

		s.Require().Contains(overview, d.accountName)
		balances := overview[d.accountName]
		s.Len(balances, 31, "one balance per day of March")
		for day, want := range map[string]string{
			"2035-03-01": "0", "2035-03-04": "0", "2035-03-05": "100", "2035-03-09": "100", "2035-03-10": "90",
			"2035-03-12": "87", "2035-03-14": "27", "2035-03-16": "19", "2035-03-20": "14", "2035-03-31": "14",
		} {
			s.Equal(want, balances[chartDay(day)], "balance on %s", day)
		}
	})

	s.Run("get-account-overview --period 1W has one balance per week", func() {
		overview := s.chart(shared, d.currency, "get-account-overview", "--preselected", "all", "--period", "1W")

		s.Equal(map[string]string{
			chartDay("2035-03-01"): "0", chartDay("2035-03-08"): "100", chartDay("2035-03-15"): "27",
			chartDay("2035-03-22"): "14", chartDay("2035-03-29"): "14",
		}, overview[d.accountName])
	})

	s.Run("get-account-overview --preselected liabilities has no asset account", func() {
		s.Empty(s.chart(shared, d.currency, "get-account-overview", "--preselected", "liabilities"))
	})

	// The overlay adds --accounts, which the spec lacks (section 14 of docs/architecture.md). A third own account shows
	// that the filter leaves accounts out.
	s.Run("get-account-overview --accounts has only the accounts of the flag", func() {
		_, third := s.storeCurrencyAccount(shared, d.currency)
		names := func(flags ...string) []string {
			return slices.Sorted(maps.Keys(s.chart(shared, d.currency, "get-account-overview", flags...)))
		}

		s.ElementsMatch([]string{d.accountName, d.savingsName, third}, names("--preselected", "assets"))
		s.Equal([]string{d.savingsName}, names("--accounts", d.savings))
		s.ElementsMatch([]string{d.accountName, d.savingsName}, names("--accounts", d.account, "--accounts", d.savings))
	})

	for _, verb := range []string{"get-account-overview", "get-balance"} {
		s.Run(verb+" --preselected empty, a value the server never accepts, is a usage error", func() {
			s.requireUsage(s.run(shared, "chart", verb, "--start", "2035-03-01", "--end", "2035-03-31", "--preselected",
				"empty"), "error: usage error: chart "+verb+`: --preselected: invalid value "empty", expected one of `+
				chartPreselected)
		})
	}
}

func (s *ChartSuite) TestGetBalance() {
	shared := s.env.shared
	d := s.storeChartData(shared)
	month := chartDay("2035-03-01")

	s.Run("get-balance --accounts sums what the own account earned and spent, with the transfer", func() {
		balance := s.chart(shared, d.currency, "get-balance", "--accounts", d.account)

		s.Equal(map[string]map[string]string{"earned": {month: "100"}, "spent": {month: "-86"}}, balance)
	})

	s.Run("get-balance with another own account sums only that account", func() {
		balance := s.chart(shared, d.currency, "get-balance", "--accounts", d.savings)

		s.Equal(map[string]map[string]string{"earned": {month: "5"}, "spent": {month: "0"}}, balance)
	})

	// The transfer between the two accounts is neither earned nor spent, so both values were sent.
	s.Run("get-balance with both own accounts leaves out the transfer between them", func() {
		balance := s.chart(shared, d.currency, "get-balance", "--accounts", d.account, "--accounts", d.savings)

		s.Equal(map[string]map[string]string{"earned": {month: "100"}, "spent": {month: "-81"}}, balance)
	})

	// 6.7.23 shows a transaction at the start of the next week: the deposit of the 5th is in the data point of the 8th.
	s.Run("get-balance --period 1W has one data point per week", func() {
		balance := s.chart(shared, d.currency, "get-balance", "--accounts", d.account, "--period", "1W")

		first, second, third := chartDay("2035-03-01"), chartDay("2035-03-08"), chartDay("2035-03-15")
		fourth, fifth := chartDay("2035-03-22"), chartDay("2035-03-29")
		s.Equal(map[string]map[string]string{
			"earned": {first: "0", second: "100", third: "0", fourth: "0", fifth: "0"},
			"spent":  {first: "0", second: "-10", third: "-71", fourth: "-5", fifth: "0"},
		}, balance)
	})

	s.Run("get-balance --preselected assets contains the own accounts", func() {
		balance := s.chart(shared, d.currency, "get-balance", "--preselected", "assets")

		s.Equal(map[string]map[string]string{"earned": {month: "100"}, "spent": {month: "-81"}}, balance)

		// Without any liability on the instance 6.7.23 shows all accounts, so the test needs one of its own.
		s.apiStore(shared, "/v1/accounts", s.jsonBody(map[string]any{
			"name": "e2e loan " + randomSuffix(), "type": "liability", "liability_type": "loan",
			"liability_direction": "debit", "interest": "0", "interest_period": "monthly",
		}))
		s.Empty(s.chart(shared, d.currency, "get-balance", "--preselected", "liabilities"),
			"the own accounts are no liabilities")
	})

	s.Run("an unknown account is rejected with the field message", func() {
		res := s.run(shared, "chart", "get-balance", "--start", "2035-03-01", "--end", "2035-03-31", "--accounts",
			unknownID)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The selected accounts\.0 is invalid\.\n`+
			`  accounts\.0: The selected accounts\.0 is invalid\.$`)
	})

	s.Run("a list of accounts in one value is a usage error", func() {
		s.requireUsage(s.run(shared, "chart", "get-balance", "--start", "2035-03-01", "--end", "2035-03-31",
			"--accounts", "1,2"),
			`error: usage error: chart get-balance: --accounts: invalid value "1,2", expected integer`)
	})
}

func (s *ChartSuite) TestGetBudgetOverview() {
	shared := s.env.shared
	d := s.storeChartData(shared)

	s.Run("get-budget-overview compares the spending of the own budgets with their limits", func() {
		s.Equal(map[string]map[string]string{
			d.kept:      {"budgeted": "50", "spent": "-10", "left": "40", "overspent": "0"},
			d.exceeded:  {"budgeted": "50", "spent": "-60", "left": "0", "overspent": "10"},
			d.unlimited: {"budgeted": "0", "spent": "-8", "left": "0", "overspent": "0"},
		}, s.chart(shared, d.currency, "get-budget-overview"))
	})
}

func (s *ChartSuite) TestGetBudgetOverviewWithLimits() {
	shared := s.env.shared
	d := s.storeChartData(shared)

	// The label of a budget without a limit carries a translated remark, unlike in get-budget-overview.
	s.Run("get-budget-overview-with-limits has one data set per own limit and one for the spending outside", func() {
		s.Equal(map[string]map[string]string{
			d.kept:     {"budgeted": "50", "spent": "-10", "left": "40", "overspent": "0"},
			d.exceeded: {"budgeted": "50", "spent": "-60", "left": "0", "overspent": "10"},
			d.unlimited + " (outside of pre-set budget amounts)": {
				"budgeted": "0", "spent": "-8", "left": "0", "overspent": "0",
			},
		}, s.chart(shared, d.currency, "get-budget-overview-with-limits"))
	})
}

func (s *ChartSuite) TestGetCategoryOverview() {
	shared := s.env.shared
	d := s.storeChartData(shared)

	// Spending is positive here, but negative in the budget charts.
	s.Run("get-category-overview sums the own category and the transactions without one", func() {
		s.Equal(map[string]map[string]string{
			d.category:      {"spent": "70", "earned": "0"},
			"(no category)": {"spent": "11", "earned": "100"},
		}, s.chart(shared, d.currency, "get-category-overview"))
	})
}

func (s *ChartSuite) TestUsage() {
	shared := s.env.shared

	for _, verb := range []string{
		"get-account-overview", "get-balance", "get-budget-overview", "get-budget-overview-with-limits",
		"get-category-overview",
	} {
		s.Run(verb+" without --start and --end is a usage error that names both", func() {
			s.requireUsage(s.run(shared, "chart", verb), missingFlagsLine("chart "+verb, "flags --start, --end"))
		})

		s.Run(verb+" with a date the server cannot read is rejected with both messages of the field", func() {
			res := s.run(shared, "chart", verb, "--start", "bogus", "--end", "2035-03-31")

			s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The start is not a valid date\. `+
				`\(and 1 more error\)\n`+
				`  start: The start is not a valid date\.\n`+
				`  start: The start must be a date after 1970-01-02\.$`)
		})
	}

	s.Run("a missing --end is a usage error", func() {
		s.requireUsage(s.run(shared, "chart", "get-balance", "--start", "2035-03-01"),
			missingFlagsLine("chart get-balance", "flag --end"))
	})

	s.Run("a missing --start is a usage error", func() {
		s.requireUsage(s.run(shared, "chart", "get-balance", "--end", "2035-03-31"),
			missingFlagsLine("chart get-balance", "flag --start"))
	})

	for _, verb := range []string{"get-account-overview", "get-balance"} {
		s.Run(verb+" with a value outside an enum is a usage error that lists every value in spec order", func() {
			for flag, values := range map[string]string{"--period": chartPeriods, "--preselected": chartPreselected} {
				s.requireUsage(s.run(shared, "chart", verb, "--start", "2035-03-01", "--end", "2035-03-31", flag, "bogus"),
					"error: usage error: chart "+verb+": "+flag+`: invalid value "bogus", expected one of `+values)
			}
		})
	}
}

func (s *ChartSuite) TestHelp() {
	shared := s.env.shared
	dates := []helpFlag{{entry: "--start string", required: true}, {entry: "--end string", required: true}}
	selection := []helpFlag{
		{entry: "--period string", oneOf: chartPeriods}, {entry: "--preselected string", oneOf: chartPreselected},
	}
	repeatable := []helpFlag{{entry: "--accounts integer (repeatable)"}}
	verbs := map[string][]helpFlag{
		"get-account-overview":            slices.Concat(dates, selection, repeatable),
		"get-balance":                     slices.Concat(dates, selection, repeatable),
		"get-budget-overview":             dates,
		"get-budget-overview-with-limits": dates,
		"get-category-overview":           dates,
	}

	s.Run("help chart lists the verbs of the group", func() {
		res := s.run(shared, "help", "chart")

		s.Require().Zero(res.exitCode, res.stderr)
		for verb := range verbs {
			s.Contains(res.stdout, verb)
		}
	})

	for verb, flags := range verbs {
		s.Run("help chart "+verb+" lists the flags", func() {
			s.requireOperationHelp(s.run(shared, "help", "chart", verb), operationHelp{
				usage: "Usage: firefly [global flags] chart " + verb + " [flags]",
				flags: slices.Concat(flags, []helpFlag{batchFlag()}),
			})
		})
	}

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "chart", "frob"),
			`error: usage error: unknown command "chart frob", see 'firefly help chart'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "chart"), "error: usage error: no command given, see 'firefly help chart'")
	})
}
