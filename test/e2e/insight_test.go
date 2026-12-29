//go:build e2e

package e2e_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// insightTotal is the key of the single row of an insight without groups, which has no id.
const insightTotal = "total"

// categoryExpenses is the insight whose two filters [ReportsSuite.TestInsight] combines.
const categoryExpenses = "expense-category"

// InsightSuite covers the insight group: 26 commands that sum expenses, income or transfers, each by another object.
type InsightSuite struct {
	insightBase
}

// insightBase has the bookings that the tests of a suite share, those of one [insightData]. They are made in an own
// currency in March 2034, a month that nothing else uses, and the tests assert only the rows of that currency. No test
// changes them.
type insightBase struct {
	groupSuite

	data insightData
}

// insightData holds the ids of the objects that [insightBase] books on.
type insightData struct {
	currency ownCurrency
	// source, target and third are own asset accounts; transfers go from source to target and from target to third.
	source, target, third string
	shop, employer        string
	// Of each kind of label there are three, so that a filter with two values differs from one and from none.
	bills, budgets, categories, tags [3]string
	tagNames                         [3]string
}

// insightCase is one insight command with the sums it must return for the bookings of [insightBase.bookings], by the
// id of the group, or by [insightTotal].
type insightCase struct {
	verb string
	// all are the sums without a filter.
	all map[string]string
	// account is the value of --accounts for the sums filtered.
	account  string
	filtered map[string]string
	// labels and values are the flag that selects groups and the ids of its three groups; empty for the commands
	// without such a flag.
	labels string
	values [3]string
}

func (s *insightBase) SetupSuite() {
	s.groupSuite.SetupSuite()

	f := s.env.shared
	d := insightData{currency: s.storeOwnCurrency(f), shop: s.storeExpenseAccount(f), employer: s.storeRevenueAccount(f)}
	d.source, _ = s.storeCurrencyAccount(f, d.currency)
	d.target, _ = s.storeCurrencyAccount(f, d.currency)
	d.third, _ = s.storeCurrencyAccount(f, d.currency)
	for i := range 3 {
		d.bills[i], _ = s.storeBill(f, "bills", "2034-03-05")
		d.budgets[i] = s.storeBudget(f)
		name := "e2e insight " + randomSuffix()
		d.categories[i] = s.str(s.apiStore(f, "/v1/categories", `{"name":"`+name+`"}`), "id")
		d.tags[i] = s.str(s.apiStore(f, "/v1/tags", `{"tag":"`+name+`"}`), "id")
		d.tagNames[i] = name
	}
	s.data = d
	s.book(f, s.bookings()...)
}

// bookings returns the transactions of the suite. The amounts are chosen so that every command, with and without its
// filters, has other sums than the commands it could be mixed up with. Bookings in April 2034 carry every label and
// must not be in any sum of March.
func (s *insightBase) bookings() []booking {
	s.T().Helper()

	d := s.data
	category := map[string]any{"category_id": d.categories[0]}
	tag := map[string]any{"tags": []string{d.tagNames[0]}}
	// labels returns the i-th category and tag, spending adds the i-th bill and budget, which only withdrawals have.
	labels := func(i int) map[string]any {
		return map[string]any{"category_id": d.categories[i], "tags": []string{d.tagNames[i]}}
	}
	spending := func(i int) map[string]any {
		fields := labels(i)
		fields["bill_id"], fields["budget_id"] = d.bills[i], d.budgets[i]

		return fields
	}
	const march, april = "2034-03-10", "2034-04-10"

	return []booking{
		{"withdrawal", d.source, d.shop, march, "10", map[string]any{"bill_id": d.bills[0]}},
		{"withdrawal", d.source, d.shop, march, "20", map[string]any{"budget_id": d.budgets[0]}},
		{"withdrawal", d.source, d.shop, march, "40", category},
		{"withdrawal", d.source, d.shop, march, "80", tag},
		{"withdrawal", d.source, d.shop, march, "3", spending(1)},
		{"withdrawal", d.source, d.shop, march, "2", spending(2)},
		{"withdrawal", d.target, d.shop, march, "5", spending(0)},
		{"withdrawal", d.target, d.shop, march, "1", nil},
		{"withdrawal", d.third, d.shop, march, "4", nil},
		{"withdrawal", d.source, d.shop, april, "1000", spending(0)},

		{"deposit", d.employer, d.source, march, "100", category},
		{"deposit", d.employer, d.source, march, "400", tag},
		{"deposit", d.employer, d.source, march, "7", labels(1)},
		{"deposit", d.employer, d.source, march, "6", labels(2)},
		{"deposit", d.employer, d.target, march, "30", labels(0)},
		{"deposit", d.employer, d.target, march, "50", nil},
		{"deposit", d.employer, d.third, march, "9", nil},
		{"deposit", d.employer, d.source, april, "1000", labels(0)},

		{"transfer", d.source, d.target, march, "60", category},
		{"transfer", d.source, d.target, march, "90", tag},
		{"transfer", d.source, d.target, march, "4", labels(1)},
		{"transfer", d.source, d.target, march, "8", labels(2)},
		{"transfer", d.target, d.third, march, "11", labels(0)},
		{"transfer", d.target, d.third, march, "12", nil},
		{"transfer", d.source, d.target, april, "1000", labels(0)},
	}
}

// sums returns the sums of three groups by their ids.
func sums(ids [3]string, first, second, third string) map[string]string {
	return map[string]string{ids[0]: first, ids[1]: second, ids[2]: third}
}

// total returns the sums of an insight without groups.
func total(sum string) map[string]string {
	return map[string]string{insightTotal: sum}
}

// cases returns every command of the group.
func (s *insightBase) cases() []insightCase {
	return slices.Concat(s.expenseCases(), s.incomeCases(), s.transferCases())
}

func (s *insightBase) expenseCases() []insightCase {
	d := s.data
	bills := insightCase{
		all: sums(d.bills, "-15", "-3", "-2"), account: d.source, filtered: sums(d.bills, "-10", "-3", "-2"),
		labels: "--bills", values: d.bills,
	}
	bill, subscription := bills, bills
	bill.verb, subscription.verb = "expense-bill", "expense-subscription"

	return []insightCase{
		{
			verb: "expense-asset", all: map[string]string{d.source: "-155", d.target: "-6", d.third: "-4"},
			account: d.source, filtered: map[string]string{d.source: "-155"},
		},
		bill,
		{
			verb: "expense-budget", all: sums(d.budgets, "-25", "-3", "-2"),
			account: d.source, filtered: sums(d.budgets, "-20", "-3", "-2"), labels: "--budgets", values: d.budgets,
		},
		{
			verb: categoryExpenses, all: sums(d.categories, "-45", "-3", "-2"),
			account: d.source, filtered: sums(d.categories, "-40", "-3", "-2"),
			labels: "--categories", values: d.categories,
		},
		{
			verb: "expense-expense", all: map[string]string{d.shop: "-165"},
			account: d.source, filtered: map[string]string{d.shop: "-155"},
		},
		{verb: "expense-no-bill", all: total("-145"), account: d.source, filtered: total("-140")},
		{verb: "expense-no-budget", all: total("-135"), account: d.source, filtered: total("-130")},
		{verb: "expense-no-category", all: total("-115"), account: d.source, filtered: total("-110")},
		{verb: "expense-no-subscription", all: total("-145"), account: d.source, filtered: total("-140")},
		{verb: "expense-no-tag", all: total("-75"), account: d.source, filtered: total("-70")},
		subscription,
		{
			verb: "expense-tag", all: sums(d.tags, "-85", "-3", "-2"),
			account: d.source, filtered: sums(d.tags, "-80", "-3", "-2"), labels: "--tags", values: d.tags,
		},
		{verb: "expense-total", all: total("-165"), account: d.source, filtered: total("-155")},
	}
}

func (s *insightBase) incomeCases() []insightCase {
	d := s.data

	return []insightCase{
		{
			verb: "income-asset", all: map[string]string{d.source: "513", d.target: "80", d.third: "9"},
			account: d.source, filtered: map[string]string{d.source: "513"},
		},
		{
			verb: "income-category", all: sums(d.categories, "130", "7", "6"),
			account: d.source, filtered: sums(d.categories, "100", "7", "6"),
			labels: "--categories", values: d.categories,
		},
		{verb: "income-no-category", all: total("459"), account: d.source, filtered: total("400")},
		{verb: "income-no-tag", all: total("159"), account: d.source, filtered: total("100")},
		{
			verb: "income-revenue", all: map[string]string{d.employer: "602"},
			account: d.source, filtered: map[string]string{d.employer: "513"},
		},
		{
			verb: "income-tag", all: sums(d.tags, "430", "7", "6"),
			account: d.source, filtered: sums(d.tags, "400", "7", "6"), labels: "--tags", values: d.tags,
		},
		{verb: "income-total", all: total("602"), account: d.source, filtered: total("513")},
	}
}

// transferCases filters by the account that shows how 6.7.23 reads --accounts: transfer-asset, transfer-category and
// transfer-no-category count transfers from and to the account, the other three only transfers to it.
func (s *insightBase) transferCases() []insightCase {
	d := s.data

	return []insightCase{
		{
			verb: "transfer-asset", all: map[string]string{d.source: "-162", d.target: "139", d.third: "23"},
			account: d.source, filtered: map[string]string{d.source: "-162", d.target: "162"},
		},
		{
			verb: "transfer-category", all: sums(d.categories, "71", "4", "8"),
			account: d.source, filtered: sums(d.categories, "60", "4", "8"),
			labels: "--categories", values: d.categories,
		},
		{verb: "transfer-no-category", all: total("102"), account: d.source, filtered: total("90")},
		{verb: "transfer-no-tag", all: total("72"), account: d.target, filtered: total("60")},
		{
			verb: "transfer-tag", all: sums(d.tags, "101", "4", "8"),
			account: d.target, filtered: sums(d.tags, "90", "4", "8"), labels: "--tags", values: d.tags,
		},
		{verb: "transfer-total", all: total("185"), account: d.target, filtered: total("162")},
	}
}

// insight runs `ff3 insight verb` for March 2034 with the further flags and returns the rows of the own currency.
func (s *insightBase) insight(verb string, flags ...string) []any {
	s.T().Helper()

	args := append([]string{"insight", verb, "--start", "2034-03-01", "--end", "2034-03-31"}, flags...)

	return s.inCurrency(s.items(s.requireJSON(s.run(s.env.shared, args...))), s.data.currency)
}

// differences returns the sums of rows by the ids of their groups, or by [insightTotal] for a row without id.
func (s *insightBase) differences(rows []any) map[string]string {
	s.T().Helper()

	out := map[string]string{}
	for _, row := range rows {
		obj, ok := row.(map[string]any)
		s.Require().True(ok, "not an object: %v", row)
		key := insightTotal
		if _, grouped := obj["id"]; grouped {
			key = s.str(row, "id")
		}
		s.Require().NotContains(out, key, "group %s twice in %v", key, rows)
		out[key] = s.decimal(s.str(row, "difference"))
	}

	return out
}

func (s *InsightSuite) TestSums() {
	for _, c := range s.cases() {
		s.Run(c.verb+" sums the own transactions of the date range", func() {
			s.Equal(c.all, s.differences(s.insight(c.verb)))
		})

		s.Run(c.verb+" --accounts sums only the transactions of the account", func() {
			s.Equal(c.filtered, s.differences(s.insight(c.verb, "--accounts", c.account)))
		})
	}
}

// TestLabels covers the flags that select groups. The server ignores such a filter if it is encoded in a way it does
// not read, and then returns all three groups.
func (s *InsightSuite) TestLabels() {
	for _, c := range s.cases() {
		if c.labels == "" {
			continue
		}

		s.Run(c.verb+" "+c.labels+" returns only the selected group", func() {
			id := c.values[1]

			s.Equal(map[string]string{id: c.all[id]}, s.differences(s.insight(c.verb, c.labels, id)))
		})

		s.Run(c.verb+" "+c.labels+" twice returns both selected groups", func() {
			first, second := c.values[0], c.values[1]

			s.Equal(map[string]string{first: c.all[first], second: c.all[second]},
				s.differences(s.insight(c.verb, c.labels, first, c.labels, second)))
		})

		if c.verb == categoryExpenses {
			continue // see [ReportsSuite.TestInsight]
		}

		s.Run(c.verb+" "+c.labels+" and --accounts filter together", func() {
			id := c.values[0]

			s.Equal(map[string]string{id: c.filtered[id]},
				s.differences(s.insight(c.verb, c.labels, id, "--accounts", c.account)))
		})
	}
}

func (s *InsightSuite) TestAccounts() {
	d := s.data

	s.Run("--accounts twice sums the transactions of both accounts", func() {
		both := []string{"--accounts", d.source, "--accounts", d.target}

		s.Equal(total("-161"), s.differences(s.insight("expense-total", both...)))
		s.Equal(total("593"), s.differences(s.insight("income-total", both...)))
		s.Equal(map[string]string{d.source: "-155", d.target: "-6"}, s.differences(s.insight("expense-asset", both...)))
	})

	// Unlike transfer-category, these commands compare --accounts with the destination of a transfer only.
	s.Run("transfers from the account are not in the totals and tags of --accounts", func() {
		for _, verb := range []string{"transfer-total", "transfer-tag", "transfer-no-tag"} {
			s.Empty(s.insight(verb, "--accounts", d.source), verb)
		}
	})
}

// ofServer returns the rows of the own currency that the server itself answers for the insight at path in the month,
// such as 2034-03, with the filter given as a query, for example "bills[]" and an id.
func (s *InsightSuite) ofServer(path, month string, filter ...string) map[string]string {
	s.T().Helper()

	query := url.Values{"start": {month + "-01"}, "end": {month + "-31"}}
	if len(filter) > 0 {
		query[filter[0]] = filter[1:]
	}
	status, res := s.api(s.env.shared, http.MethodGet, "/v1/insight/"+path+"?"+query.Encode(), "")
	s.Require().Equal(http.StatusOK, status, "%s: %v", path, res)

	return s.differences(s.inCurrency(s.items(res), s.data.currency))
}

// TestAccountTypes books on accounts of every type in May 2034, which no other test uses. ff3 refuses the types that
// the server ignores, so what the server does with them is read without ff3.
func (s *InsightSuite) TestAccountTypes() {
	f, d := s.env.shared, s.data
	loan, debt := s.storeLiability(f, "loan", d.currency), s.storeLiability(f, "debt", d.currency)
	mortgage, shop := s.storeLiability(f, "mortgage", d.currency), s.storeExpenseAccount(f)
	employer := s.storeRevenueAccount(f)
	const month, day = "2034-05", "2034-05-10"
	s.book(f,
		booking{"withdrawal", d.source, d.shop, day, "1", nil}, booking{"withdrawal", loan, d.shop, day, "2", nil},
		booking{"withdrawal", debt, d.shop, day, "4", nil}, booking{"withdrawal", mortgage, d.shop, day, "8", nil},
		booking{"withdrawal", d.source, shop, day, "16", nil},
		booking{"deposit", d.employer, d.source, day, "1", nil}, booking{"deposit", d.employer, loan, day, "2", nil},
		booking{"deposit", employer, d.source, day, "16", nil},
	)

	s.Run("the server names the types as ff3 expects them", func() {
		for id, want := range map[string]string{
			d.source: "asset", loan: "liabilities", debt: "liabilities", mortgage: "liabilities", shop: "expense",
			employer: "revenue",
		} {
			s.Equal(want, s.str(s.apiData(f, "/v1/accounts/"+id), "attributes", "type"))
		}
	})

	for _, c := range []struct {
		verb, path string
		all        map[string]string
		// applied are the sums by the account that filters them, ignored the types by the account.
		applied map[string]map[string]string
		ignored map[string]string
	}{
		{
			verb: "expense-total", path: "expense/total", all: total("-31"),
			applied: map[string]map[string]string{
				d.source: total("-17"), loan: total("-2"), debt: total("-4"), mortgage: total("-8"),
			},
			ignored: map[string]string{shop: "expense", employer: "revenue"},
		},
		{
			verb: "expense-expense", path: "expense/expense", all: map[string]string{d.shop: "-15", shop: "-16"},
			applied: map[string]map[string]string{loan: {d.shop: "-2"}, shop: {shop: "-16"}},
			ignored: map[string]string{employer: "revenue"},
		},
		{
			verb: "income-revenue", path: "income/revenue", all: map[string]string{d.employer: "3", employer: "16"},
			applied: map[string]map[string]string{loan: {d.employer: "2"}, employer: {employer: "16"}},
			ignored: map[string]string{shop: "expense"},
		},
	} {
		s.Run("the server ignores the types that "+c.verb+" does not take", func() {
			s.Equal(c.all, s.ofServer(c.path, month))
			for id, kind := range c.ignored {
				s.Equal(c.all, s.ofServer(c.path, month, "accounts[]", id), kind)
			}
		})

		s.Run(c.verb+" applies the types that it takes and refuses the others", func() {
			ids := slices.Concat(slices.Sorted(maps.Keys(c.applied)), slices.Sorted(maps.Keys(c.ignored)))
			var stdin strings.Builder
			for _, id := range ids {
				stdin.WriteString(`{"query":{"start":"` + month + `-01","end":"` + month + `-31","accounts[]":[` + id + "]}}\n")
			}

			res := s.runWith(f, cliInput{stdin: stdin.String()}, "insight", c.verb, "--batch")

			lines := s.batch(res)
			s.Require().Len(lines, len(ids), res.stdout)
			for i, id := range ids {
				if want, ok := c.applied[id]; ok {
					s.Require().Equal("ok", lines[i].Result, lines[i].Error)
					s.Equal(want, s.differences(s.inCurrency(s.items(s.decodeJSON(lines[i].Body)), d.currency)))

					continue
				}
				s.Equal("invalid", lines[i].Result, "type %s", c.ignored[id])
				s.Equal("invalid-request", lines[i].Kind)
				s.Contains(lines[i].Error, c.ignored[id])
			}
		})
	}
}

// TestMissingIDs has an ID that does not exist for every flag that ff3 checks.
func (s *InsightSuite) TestMissingIDs() {
	d := s.data
	for _, c := range []struct {
		verb, path, flag string
		all              map[string]string
	}{
		{"expense-total", "expense/total", "accounts", total("-165")},
		{"expense-budget", "expense/budget", "budgets", sums(d.budgets, "-25", "-3", "-2")},
		{"expense-category", "expense/category", "categories", sums(d.categories, "-45", "-3", "-2")},
		{"expense-bill", "expense/bill", "bills", sums(d.bills, "-15", "-3", "-2")},
	} {
		s.Run(c.verb+" refuses a missing ID in --"+c.flag+", which the server ignores", func() {
			s.Equal(c.all, s.ofServer(c.path, "2034-03", c.flag+"[]", unknownID))

			res := s.run(s.env.shared, "insight", c.verb, "--start", "2034-03-01", "--end", "2034-03-31",
				"--"+c.flag, unknownID)

			s.requireFailure(res, 1, `(?m)^error: .*--`+c.flag+`\b.*\b`+unknownID+`\b.*does not exist`)
		})
	}
}

func (s *InsightSuite) TestRows() {
	d := s.data

	s.Run("expense-asset names the account and the currency of a row", func() {
		rows := s.insight("expense-asset", "--accounts", d.source)

		s.Require().Len(rows, 1)
		s.Equal(d.source, s.str(rows[0], "id"))
		s.Equal(s.str(s.apiData(s.env.shared, "/v1/accounts/"+d.source), "attributes", "name"), s.str(rows[0], "name"))
		s.Equal(d.currency.id, s.str(rows[0], "currency_id"))
		s.Equal(json.Number("-155"), s.field(rows[0], "difference_float"))
	})

	s.Run("transfer-asset splits the difference of an account into in and out", func() {
		type flow struct{ in, out string }
		flows := map[string]flow{}
		for _, row := range s.insight("transfer-asset") {
			flows[s.str(row, "id")] = flow{in: s.decimal(s.str(row, "in")), out: s.decimal(s.str(row, "out"))}
		}

		s.Equal(map[string]flow{
			d.source: {in: "0", out: "-162"}, d.target: {in: "162", out: "-23"}, d.third: {in: "23", out: "0"},
		}, flows)
	})
}

func (s *InsightSuite) TestDates() {
	shared := s.env.shared

	// 6.7.23 has no text for this rule and answers with its translation key.
	s.Run("an end before the start is rejected with the message of the server", func() {
		s.requireFailure(s.run(shared, "insight", "expense-asset", "--start", "2034-03-31", "--end", "2034-03-01"), 1,
			`(?m)^error: firefly api: rejected: validation\.after_or_equal\n`+
				`  end: validation\.after_or_equal$`)
	})
}

func (s *InsightSuite) TestBatch() {
	d := s.data

	s.Run("expense-asset --batch runs one insight per envelope and reports the rejected one", func() {
		const march = `"start":"2034-03-01","end":"2034-03-31"`
		stdin := `{"query":{` + march + `,"accounts[]":[` + d.source + `,` + d.target + `]}}` + "\n" +
			`{"query":{"start":"2034-03-31","end":"2034-03-01"}}` + "\n" +
			`{"query":{` + march + `,"accounts[]":"` + d.third + `"}}` + "\n"

		res := s.runWith(s.env.shared, cliInput{stdin: stdin}, "insight", "expense-asset", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for i, want := range map[int]map[string]string{
			0: {d.source: "-155", d.target: "-6"},
			2: {d.third: "-4"},
		} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(want, s.differences(s.inCurrency(s.items(s.decodeJSON(lines[i].Body)), d.currency)))
		}
		s.Equal("failed", lines[1].Result)
		s.Equal("rejected", lines[1].Kind)
		s.Equal("validation.after_or_equal", lines[1].Error)
		s.Equal(map[string][]string{"end": {"validation.after_or_equal"}}, lines[1].Fields)
	})

	s.Run("expense-asset --batch reports an empty value of a required parameter as an invalid line", func() {
		stdin := `{"query":{"start":"","end":"2034-03-31"}}` + "\n" +
			`{"query":{"start":"2034-03-01","end":"2034-03-31","accounts[]":[` + d.third + `]}}` + "\n"

		res := s.runWith(s.env.shared, cliInput{stdin: stdin}, "insight", "expense-asset", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 2, res.stdout)
		s.Equal("invalid", lines[0].Result)
		s.Equal("invalid-request", lines[0].Kind)
		s.Equal("query start: empty value", lines[0].Error)
		s.Equal("ok", lines[1].Result)
		s.Equal(map[string]string{d.third: "-4"},
			s.differences(s.inCurrency(s.items(s.decodeJSON(lines[1].Body)), d.currency)))
	})
}
