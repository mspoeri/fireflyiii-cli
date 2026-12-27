//go:build e2e

package e2e_test

import (
	"net/http"
	"slices"
)

// budgetUpdateFields returns the body fields of `budgets update`, the properties of BudgetUpdate in the spec.
func budgetUpdateFields() []string {
	return []string{
		"active", "auto_budget_amount", "auto_budget_currency_code", "auto_budget_currency_id", "auto_budget_period",
		"auto_budget_type", "fire_webhooks", "name", "notes", "order",
	}
}

// autoBudgetPeriods is the value list of the body enum AutoBudgetPeriod, sorted by name as the CLI prints it, without
// the null of the spec.
const autoBudgetPeriods = "daily, half-year, monthly, quarterly, weekly, yearly"

// BudgetsSuite covers the budgets group, including the limits of a budget. Budgets belong to the owner, whom all
// suites share, so every test works on budgets it created itself with a unique name, books only on its own asset
// accounts, and uses a month of 2027 that no other test of the run uses for its limits and transactions.
type BudgetsSuite struct {
	groupSuite
}

// budget returns the attributes of the budget id on f, read through the API, or nil if it does not exist.
func (s *BudgetsSuite) budget(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/budgets/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// budgetLimit returns the attributes of the limit limitID of the budget id on f, read through the API, or nil if it
// does not exist.
func (s *BudgetsSuite) budgetLimit(f *firefly, id, limitID string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/budgets/"+id+"/limits/"+limitID)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// budgetNames returns the names of all budgets on f, read through the API.
func (s *BudgetsSuite) budgetNames(f *firefly) []string {
	s.T().Helper()

	budgets := s.apiAll(f, "/v1/budgets", nil)
	names := make([]string, 0, len(budgets))
	for _, budget := range budgets {
		names = append(names, s.str(budget, "attributes", "name"))
	}

	return names
}

// limitIDs returns the ids of the limits of the budget id on f, read through the API.
func (s *BudgetsSuite) limitIDs(f *firefly, id string) []string {
	s.T().Helper()

	status, res := s.api(f, http.MethodGet, "/v1/budgets/"+id+"/limits", "")
	s.Require().Equal(http.StatusOK, status, "limits of budget %s: %v", id, res)

	return s.ids(s.items(res, "data"))
}

// storeBudgeted books a withdrawal of amount on date in the budget id on an own asset account of f through the API
// and returns the transaction group id.
func (s *BudgetsSuite) storeBudgeted(f *firefly, id, date, amount string) string {
	s.T().Helper()

	body := withdrawal(s.storeAccount(f), "e2e budgeted "+randomSuffix(), date, amount)
	group, _ := s.storeTransaction(f, s.withSplit(body, map[string]any{"budget_id": id}))

	return group
}

// spent returns the sums of the spent array at path in v by currency code.
func (s *BudgetsSuite) spent(v any, path ...string) map[string]string {
	s.T().Helper()

	sums := map[string]string{}
	for _, spent := range s.items(v, path...) {
		sums[s.str(spent, "currency_code")] = s.str(spent, "sum")
	}

	return sums
}

func (s *BudgetsSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		name := newBudgetName()

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"name":"` + name + `","notes":"e2e"}`},
			"budgets", "store"))

		s.Equal("budgets", s.str(stored, "data", "type"))
		s.Equal(name, s.str(stored, "data", "attributes", "name"))
		s.Equal("e2e", s.str(stored, "data", "attributes", "notes"))
		s.NotNil(s.budget(shared, s.str(stored, "data", "id")), "the budget must exist")
	})

	s.Run("store sends the auto-budget fields", func() {
		name := newBudgetName()
		body := s.jsonBody(map[string]any{
			"name":                      name,
			"auto_budget_type":          "reset",
			"auto_budget_period":        "monthly",
			"auto_budget_amount":        "50",
			"auto_budget_currency_code": seededPrimaryCurrency,
		})

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "budgets", "store"))

		s.Equal("reset", s.str(stored, "data", "attributes", "auto_budget_type"))
		s.Equal("monthly", s.str(stored, "data", "attributes", "auto_budget_period"))
		s.equalDecimal("50", s.str(stored, "data", "attributes", "auto_budget_amount"))
	})

	s.Run("store rejects an unknown body field with exit code 2 and sends nothing", func() {
		name := newBudgetName()

		res := s.runWith(shared, cliInput{stdin: `{"name":"` + name + `","spent":[]}`}, "budgets", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: spent")
		s.NotContains(s.budgetNames(shared), name, "the budget must not exist")
	})

	s.Run("store rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		name := newBudgetName()

		res := s.runWith(shared, cliInput{stdin: `{"name":"` + name + `","active":"yes"}`}, "budgets", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: active: expected boolean, got string")
		s.NotContains(s.budgetNames(shared), name, "the budget must not exist")
	})

	s.Run("store rejects a value outside the enum with exit code 2 and sends nothing", func() {
		name := newBudgetName()

		res := s.runWith(shared, cliInput{stdin: `{"name":"` + name + `","auto_budget_period":"fortnightly"}`},
			"budgets", "store")

		s.requireUsage(res, `error: usage error: -: invalid request: auto_budget_period: invalid value "fortnightly", `+
			"expected one of "+autoBudgetPeriods)
		s.NotContains(s.budgetNames(shared), name, "the budget must not exist")
	})

	s.Run("a taken name is rejected with the field message", func() {
		name := newBudgetName()
		s.apiStore(shared, "/v1/budgets", `{"name":"`+name+`"}`)

		res := s.runWith(shared, cliInput{stdin: `{"name":"` + name + `"}`}, "budgets", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This name is already in use\.\n`+
			`  name: This name is already in use\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		names := []string{newBudgetName(), newBudgetName(), newBudgetName()}
		stdin := `{"body":{"name":"` + names[0] + `"}}` + "\n" +
			`{"body":{"name":"` + names[1] + `","bogus":1}}` + "\n" +
			`{"body":{"name":"` + names[2] + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "budgets", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(names[i], s.str(s.decodeJSON(lines[i].Body), "data", "attributes", "name"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		stored := s.budgetNames(shared)
		s.Contains(stored, names[0])
		s.NotContains(stored, names[1], "the budget of the invalid line must not exist")
		s.Contains(stored, names[2])
	})
}

func (s *BudgetsSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the budget by id", func() {
		id := s.storeBudget(shared)

		got := s.requireJSON(s.run(shared, "budgets", "get", id))

		s.Equal("budgets", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(s.str(s.budget(shared, id), "name"), s.str(got, "data", "attributes", "name"))
	})

	s.Run("get --start --end sums the spending of the own budget in the range", func() {
		id := s.storeBudget(shared)
		s.storeBudgeted(shared, id, "2027-01-03", "7.5")

		got := s.requireJSON(s.run(shared, "budgets", "get", "--start", "2027-01-01", "--end", "2027-01-31", id))

		sums := s.spent(got, "data", "attributes", "spent")
		s.Require().Contains(sums, seededPrimaryCurrency, "spent: %v", sums)
		s.equalDecimal("-7.5", sums[seededPrimaryCurrency])
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "budgets", "get", unknownID))
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "budgets", "get"),
			"error: usage error: budgets get: missing argument <id>, see 'ff3 help budgets get'")
	})
}

func (s *BudgetsSuite) TestList() {
	shared := s.env.shared
	id := s.storeBudget(shared)

	s.Run("list contains the own budget", func() {
		s.Contains(s.ids(s.allPages(shared, "budgets", "list")), id)
	})

	// The range does not select the budgets but the spending shown with them.
	s.Run("list --start --end contains the own budget with its spending in the range", func() {
		s.storeBudgeted(shared, id, "2027-01-03", "7.5")
		// spent returns the spending of the own budget in the list of the range.
		spent := func(start, end string) map[string]string {
			items := s.allPages(shared, "budgets", "list", "--start", start, "--end", end)
			i := slices.Index(s.ids(items), id)
			s.Require().GreaterOrEqual(i, 0, "budget %s not in the list", id)

			return s.spent(items[i], "attributes", "spent")
		}

		january := spent("2027-01-01", "2027-01-31")
		s.Require().Contains(january, seededPrimaryCurrency)
		s.equalDecimal("-7.5", january[seededPrimaryCurrency])
		s.Empty(spent("2027-02-01", "2027-02-28"))
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.storeBudget(shared)
		}

		s.requireSecondPage(shared, "budgets")
	})
}

func (s *BudgetsSuite) TestListAttachment() {
	shared := s.env.shared

	s.Run("list-attachment contains the attachment of the own budget", func() {
		id := s.storeBudget(shared)
		attachment := s.storeAttachment(shared, "Budget", id)

		s.Contains(s.ids(s.allPages(shared, "budgets", "list-attachment", id)), attachment)
	})

	s.Run("list-attachment of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "budgets", "list-attachment", unknownID))
	})
}

func (s *BudgetsSuite) TestListTransaction() {
	shared := s.env.shared
	id := s.storeBudget(shared)
	group := s.storeBudgeted(shared, id, "2027-02-03", "1")

	s.Run("list-transaction contains the transaction of the own budget", func() {
		s.Contains(s.ids(s.allPages(shared, "budgets", "list-transaction", id)), group)
	})

	s.Run("list-transaction filters by date range and type", func() {
		in := s.allPages(shared, "budgets", "list-transaction",
			"--start", "2027-02-01", "--end", "2027-02-28", "--type", "withdrawal", id)
		s.Contains(s.ids(in), group)

		out := s.allPages(shared, "budgets", "list-transaction", "--start", "2027-03-01", "--end", "2027-03-31", id)
		s.NotContains(s.ids(out), group)

		deposits := s.allPages(shared, "budgets", "list-transaction", "--type", "deposit", id)
		s.NotContains(s.ids(deposits), group)
	})

	s.Run("list-transaction of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "budgets", "list-transaction", unknownID))
	})
}

func (s *BudgetsSuite) TestListTransactionWithoutBudget() {
	shared := s.env.shared
	account := s.storeAccount(shared)
	without, _ := s.storeTransaction(shared, withdrawal(account, "e2e unbudgeted "+randomSuffix(), "2027-03-03", "2"))
	budgeted := s.storeBudgeted(shared, s.storeBudget(shared), "2027-03-04", "3")

	s.Run("list-transaction-without-budget contains the own unbudgeted transaction of the range", func() {
		ids := s.ids(s.allPages(shared, "budgets", "list-transaction-without-budget",
			"--start", "2027-03-01", "--end", "2027-03-31"))

		s.Contains(ids, without)
		s.NotContains(ids, budgeted, "a transaction with a budget must not be listed")
	})

	s.Run("list-transaction-without-budget filters by date range", func() {
		ids := s.ids(s.allPages(shared, "budgets", "list-transaction-without-budget",
			"--start", "2027-04-01", "--end", "2027-04-30"))

		s.NotContains(ids, without)
	})

	s.Run("list-transaction-without-budget takes no positional argument", func() {
		s.requireUsage(s.run(shared, "budgets", "list-transaction-without-budget", "x"),
			`error: usage error: budgets list-transaction-without-budget: unexpected argument "x", `+
				`see 'ff3 help budgets list-transaction-without-budget'`)
	})
}

func (s *BudgetsSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		id := s.storeBudget(shared)
		name := newBudgetName()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"name":"` + name + `","active":false}`},
			"budgets", "update", id))

		s.Equal(name, s.str(updated, "data", "attributes", "name"))
		s.Equal(name, s.str(s.budget(shared, id), "name"))
		s.Equal(false, s.field(s.budget(shared, id), "active"))
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		id := s.storeBudget(shared)
		got := s.requireJSON(s.run(shared, "budgets", "get", id))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		name := s.str(attributes, "name")
		attributes["name"] = newBudgetName()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "budgets", "update", id)

		unknown := s.unknownFields(attributes, budgetUpdateFields())
		s.Contains(unknown, "created_at")
		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+unknown)
		s.Equal(name, s.str(s.budget(shared, id), "name"), "the budget must be unchanged")

		stripped := s.withoutNulls(attributes, budgetUpdateFields())
		res = s.runWith(shared, cliInput{stdin: s.jsonBody(stripped)}, "budgets", "update", id)

		s.Equal(attributes["name"], s.str(s.requireJSON(res), "data", "attributes", "name"))
		s.Equal(attributes["name"], s.str(s.budget(shared, id), "name"))
	})

	s.Run("help lists the path argument, the flags and the body fields that update accepts", func() {
		s.requireOperationHelp(s.run(shared, "help", "budgets", "update"), operationHelp{
			usage: "Usage: ff3 [global flags] budgets update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body: []string{
				"active", "auto_budget_amount", "auto_budget_currency_code", "auto_budget_currency_id",
				"auto_budget_period", "auto_budget_type", "fire_webhooks", "name", "notes", "order",
			},
		})
	})

	s.Run("update to a taken name is rejected with the field message", func() {
		taken := newBudgetName()
		s.apiStore(shared, "/v1/budgets", `{"name":"`+taken+`"}`)
		id := s.storeBudget(shared)

		res := s.runWith(shared, cliInput{stdin: `{"name":"` + taken + `"}`}, "budgets", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This name is already in use\.\n`+
			`  name: This name is already in use\.$`)
	})

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"name":"` + newBudgetName() + `"}`}, "budgets", "update", unknownID)

		s.requireNotFound(res)
	})
}

func (s *BudgetsSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own budget and prints nothing", func() {
		id := s.storeBudget(shared)

		res := s.run(shared, "budgets", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.budget(shared, id), "the budget must be deleted")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "budgets", "delete", unknownID))
	})
}

func (s *BudgetsSuite) TestStoreLimit() {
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

	// The spec types currency_id as a string, for which 6.7.23 answers 500; the overlay makes it an integer
	// (docs/firefly-iii-api.md, "Body fields"). USD is not the primary currency, which a limit gets without
	// currency_id.
	s.Run("store-limit takes the currency as a numeric currency_id", func() {
		id := s.storeBudget(shared)
		currency := s.str(s.apiData(shared, "/v1/currencies/USD"), "id")

		stored := s.requireJSON(s.runWith(shared, cliInput{
			stdin: `{"start":"2027-04-01","end":"2027-04-30","amount":"100","currency_id":` + currency + `}`,
		}, "budgets", "store-limit", id))

		s.Equal("USD", s.str(stored, "data", "attributes", "currency_code"))
		limit := s.budgetLimit(shared, id, s.str(stored, "data", "id"))
		s.Require().NotNil(limit, "the limit must exist")
		s.Equal("USD", s.str(limit, "currency_code"))
	})

	s.Run("store-limit rejects a currency_id in a string with exit code 2 and sends nothing", func() {
		id := s.storeBudget(shared)

		res := s.runWith(shared, cliInput{
			stdin: `{"start":"2027-04-01","end":"2027-04-30","amount":"100","currency_id":"1"}`,
		}, "budgets", "store-limit", id)

		s.requireUsage(res, "error: usage error: -: invalid request: currency_id: expected number, got string")
		s.Empty(s.limitIDs(shared, id), "the budget must have no limit")
	})

	s.Run("store-limit rejects an unknown body field with exit code 2 and sends nothing", func() {
		id := s.storeBudget(shared)

		res := s.runWith(shared, cliInput{stdin: `{"start":"2027-04-01","end":"2027-04-30","amount":"1","spent":[]}`},
			"budgets", "store-limit", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: spent")
		s.Empty(s.limitIDs(shared, id), "the budget must have no limit")
	})

	s.Run("a limit without amount is rejected with the field message", func() {
		id := s.storeBudget(shared)

		res := s.runWith(shared, cliInput{stdin: `{"start":"2027-04-01","end":"2027-04-30"}`},
			"budgets", "store-limit", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The amount field is required\.\n`+
			`  amount: The amount field is required\.$`)
	})

	s.Run("store-limit on an unknown budget is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"start":"2027-04-01","end":"2027-04-30","amount":"1"}`},
			"budgets", "store-limit", unknownID)

		s.requireNotFound(res)
	})

	s.Run("store-limit without the budget id is a usage error", func() {
		s.requireUsage(s.run(shared, "budgets", "store-limit"),
			"error: usage error: budgets store-limit: missing argument <id>, see 'ff3 help budgets store-limit'")
	})

	s.Run("store-limit --batch sends the valid lines and reports the invalid one", func() {
		id := s.storeBudget(shared)
		path := `{"path":{"id":"` + id + `"},"body":`
		stdin := path + `{"start":"2027-11-01","end":"2027-11-30","amount":"11"}}` + "\n" +
			path + `{"start":"2027-11-01","end":"2027-11-30","amount":"12","bogus":1}}` + "\n" +
			path + `{"start":"2027-12-01","end":"2027-12-31","amount":"13"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "budgets", "store-limit", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		stored := make([]string, 0, 2)
		for i, amount := range map[int]string{0: "11", 2: "13"} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			limit := s.decodeJSON(lines[i].Body)
			s.equalDecimal(amount, s.str(limit, "data", "attributes", "amount"))
			stored = append(stored, s.str(limit, "data", "id"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		s.ElementsMatch(stored, s.limitIDs(shared, id), "only the limits of the valid lines must exist")
	})
}

func (s *BudgetsSuite) TestGetLimit() {
	shared := s.env.shared
	id := s.storeBudget(shared)
	limit := s.storeBudgetLimit(shared, id, "2027-05-01", "2027-05-31", "50")

	s.Run("get-limit prints the limit by budget and limit id", func() {
		got := s.requireJSON(s.run(shared, "budgets", "get-limit", id, limit))

		s.Equal("budget_limits", s.str(got, "data", "type"))
		s.Equal(limit, s.str(got, "data", "id"))
		s.Equal(id, s.str(got, "data", "attributes", "budget_id"))
		s.equalDecimal("50", s.str(got, "data", "attributes", "amount"))
	})

	s.Run("get-limit of an unknown limit is not found", func() {
		s.requireNotFound(s.run(shared, "budgets", "get-limit", id, unknownID))
	})

	// 6.7.23 answers a limit of another budget with a server error, not 404 (docs/known-limits.md, "What does not
	// work").
	s.Run("get-limit of a limit of another own budget is a server error", func() {
		other := s.storeBudgetLimit(shared, s.storeBudget(shared), "2027-05-01", "2027-05-31", "50")

		s.requireFailure(s.run(shared, "budgets", "get-limit", id, other), 1, `(?m)^error: firefly api: server error: `+
			`Internal Firefly III Exception: 20028: The budget limit does not belong to the budget\.$`)
	})

	s.Run("get-limit without the limit id is a usage error", func() {
		s.requireUsage(s.run(shared, "budgets", "get-limit", id),
			"error: usage error: budgets get-limit: missing argument <limitId>, see 'ff3 help budgets get-limit'")
	})
}

func (s *BudgetsSuite) TestListLimit() {
	shared := s.env.shared
	id := s.storeBudget(shared)
	limit := s.storeBudgetLimit(shared, id, "2027-06-01", "2027-06-30", "60")

	s.Run("list-limit contains the limit of the own budget", func() {
		s.Contains(s.ids(s.allPages(shared, "budgets", "list-limit", id)), limit)
	})

	// The overlay adds the paging flags (docs/firefly-iii-api.md, "Query parameters"). The own budget has only the own
	// limits.
	s.Run("list-limit --page --limit pages through the limits of the own budget", func() {
		budget := s.storeBudget(shared)
		limits := []string{
			s.storeBudgetLimit(shared, budget, "2027-08-01", "2027-08-31", "1"),
			s.storeBudgetLimit(shared, budget, "2027-09-01", "2027-09-30", "2"),
			s.storeBudgetLimit(shared, budget, "2027-10-01", "2027-10-31", "3"),
		}

		s.requirePaged(limits, func(page string) any {
			return s.requireJSON(s.run(shared, "budgets", "list-limit", "--page", page, "--limit", "1", budget))
		})
	})

	s.Run("list-limit filters by date range", func() {
		in := s.requireJSON(s.run(shared, "budgets", "list-limit", "--start", "2027-06-01", "--end", "2027-06-30", id))
		s.Contains(s.ids(s.items(in, "data")), limit)

		out := s.requireJSON(s.run(shared, "budgets", "list-limit", "--start", "2027-07-01", "--end", "2027-07-31", id))
		s.NotContains(s.ids(s.items(out, "data")), limit)
	})

	s.Run("list-limit of an unknown budget is not found", func() {
		s.requireNotFound(s.run(shared, "budgets", "list-limit", unknownID))
	})
}

func (s *BudgetsSuite) TestListLimitTransaction() {
	shared := s.env.shared
	id := s.storeBudget(shared)
	limit := s.storeBudgetLimit(shared, id, "2027-08-01", "2027-08-31", "80")
	group := s.storeBudgeted(shared, id, "2027-08-03", "8")

	s.Run("list-limit-transaction contains the transaction of the own budget in the limit's range", func() {
		s.Contains(s.ids(s.allPages(shared, "budgets", "list-limit-transaction", id, limit)), group)
	})

	s.Run("list-limit-transaction filters by type", func() {
		withdrawals := s.allPages(shared, "budgets", "list-limit-transaction", "--type", "withdrawal", id, limit)
		s.Contains(s.ids(withdrawals), group)

		deposits := s.allPages(shared, "budgets", "list-limit-transaction", "--type", "deposit", id, limit)
		s.NotContains(s.ids(deposits), group)
	})

	s.Run("list-limit-transaction of an unknown limit is not found", func() {
		s.requireNotFound(s.run(shared, "budgets", "list-limit-transaction", id, unknownID))
	})
}

func (s *BudgetsSuite) TestUpdateLimit() {
	shared := s.env.shared

	s.Run("update-limit takes the JSON body from stdin and the change is visible", func() {
		id := s.storeBudget(shared)
		limit := s.storeBudgetLimit(shared, id, "2027-09-01", "2027-09-30", "90")

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"amount":"95","notes":"e2e"}`},
			"budgets", "update-limit", id, limit))

		s.equalDecimal("95", s.str(updated, "data", "attributes", "amount"))
		s.equalDecimal("95", s.str(s.budgetLimit(shared, id, limit), "amount"))
		s.Equal("e2e", s.str(s.budgetLimit(shared, id, limit), "notes"))
	})

	s.Run("update-limit rejects an unknown body field with exit code 2 and sends nothing", func() {
		id := s.storeBudget(shared)
		limit := s.storeBudgetLimit(shared, id, "2027-09-01", "2027-09-30", "90")

		res := s.runWith(shared, cliInput{stdin: `{"amount":"91","bogus":1}`}, "budgets", "update-limit", id, limit)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: bogus")
		s.equalDecimal("90", s.str(s.budgetLimit(shared, id, limit), "amount"), "the limit must be unchanged")
	})

	s.Run("update-limit of an unknown limit is not found", func() {
		id := s.storeBudget(shared)

		res := s.runWith(shared, cliInput{stdin: `{"amount":"1"}`}, "budgets", "update-limit", id, unknownID)

		s.requireNotFound(res)
	})
}

func (s *BudgetsSuite) TestDeleteLimit() {
	shared := s.env.shared

	s.Run("delete-limit removes the own limit and prints nothing", func() {
		id := s.storeBudget(shared)
		limit := s.storeBudgetLimit(shared, id, "2027-10-01", "2027-10-31", "10")

		res := s.run(shared, "budgets", "delete-limit", id, limit)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.budgetLimit(shared, id, limit), "the limit must be deleted")
		s.NotNil(s.budget(shared, id), "the budget must still exist")
	})

	s.Run("delete-limit of an unknown limit is not found", func() {
		s.requireNotFound(s.run(shared, "budgets", "delete-limit", s.storeBudget(shared), unknownID))
	})

	s.Run("delete-limit with a third positional argument is a usage error", func() {
		id := s.storeBudget(shared)
		limit := s.storeBudgetLimit(shared, id, "2027-10-01", "2027-10-31", "10")

		s.requireUsage(s.run(shared, "budgets", "delete-limit", id, limit, "extra"),
			`error: usage error: budgets delete-limit: unexpected argument "extra", `+
				`see 'ff3 help budgets delete-limit'`)
		s.NotNil(s.budgetLimit(shared, id, limit), "the limit must still exist")
	})
}

func (s *BudgetsSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help budgets lists the verbs of the group", func() {
		res := s.run(shared, "help", "budgets")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{
			"delete", "delete-limit", "get", "get-limit", "list", "list-attachment", "list-limit",
			"list-limit-transaction", "list-transaction", "list-transaction-without-budget", "store", "store-limit",
			"update", "update-limit",
		} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "budgets", "frob"),
			`error: usage error: unknown command "budgets frob", see 'ff3 help budgets'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "budgets"), "error: usage error: no command given, see 'ff3 help budgets'")
	})
}
