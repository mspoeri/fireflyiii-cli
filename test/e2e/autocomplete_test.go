//go:build e2e

package e2e_test

import (
	"strings"
)

// AutocompleteSuite covers the autocomplete group. Every test queries for objects it created itself, named with a
// marker of its own, and asserts only that its own objects are, or are not, among the suggestions. The answers are
// plain JSON arrays of objects with id and name. Transactions are booked in December 2026 on the test's own accounts.
type AutocompleteSuite struct {
	groupSuite
}

// newAutocompleteMarker returns a unique word for the names of the objects of one test, the query that finds them.
func newAutocompleteMarker() string {
	return "e2eac" + randomSuffix()
}

// suggestions returns the suggestions of a successful autocomplete run, a JSON array of objects.
func (s *AutocompleteSuite) suggestions(res dockerResult) []any {
	s.T().Helper()

	return s.items(s.requireJSON(res))
}

// names returns the names of the suggestions items.
func (s *AutocompleteSuite) names(items []any) []string {
	s.T().Helper()

	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, s.str(item, "name"))
	}

	return names
}

// suggestion returns the suggestion of items with the id, and fails the test if there is none.
func (s *AutocompleteSuite) suggestion(items []any, id string) any {
	s.T().Helper()

	for _, item := range items {
		if s.str(item, "id") == id {
			return item
		}
	}
	s.Require().Failf("no suggestion", "no suggestion with id %s in %v", id, items)

	return nil
}

// storeNamed creates the object body on f through the API endpoint path, not the CLI.
func (s *AutocompleteSuite) storeNamed(f *firefly, path string, body map[string]any) {
	s.T().Helper()

	s.apiStore(f, path, s.jsonBody(body))
}

// namedObject is an object of one autocomplete command: the verb and how a test creates one with a given name.
type namedObject struct {
	verb  string
	store func(f *firefly, name string)
}

// namedObjects returns the autocomplete commands whose suggestions are found by the name of an own object, each with
// a fixture that creates such an object on f through the API, not the CLI.
func (s *AutocompleteSuite) namedObjects() []namedObject {
	return []namedObject{
		{"get-bills", func(f *firefly, name string) { s.storeNamed(f, "/v1/bills", bill(name, "2032-02-05")) }},
		{"get-subscriptions", func(f *firefly, name string) {
			s.storeNamed(f, "/v1/subscriptions", bill(name, "2032-02-05"))
		}},
		{"get-budgets", func(f *firefly, name string) { s.storeNamed(f, "/v1/budgets", map[string]any{"name": name}) }},
		{"get-categories", func(f *firefly, name string) {
			s.storeNamed(f, "/v1/categories", map[string]any{"name": name})
		}},
		{"get-tag", func(f *firefly, name string) { s.storeNamed(f, "/v1/tags", map[string]any{"tag": name}) }},
		{"get-currencies", func(f *firefly, name string) {
			s.storeNamed(f, "/v1/currencies", map[string]any{
				"code": "E2E" + strings.ToUpper(randomSuffix()), "name": name, "symbol": "s" + randomSuffix(),
				"decimal_places": 2,
			})
		}},
		{"get-object-groups", func(f *firefly, name string) {
			body := bill(newBillName(), "2032-02-05")
			body["object_group_title"] = name
			s.storeNamed(f, "/v1/bills", body)
		}},
		{"get-piggies", func(f *firefly, name string) {
			s.storeNamed(f, "/v1/piggy-banks", map[string]any{
				"name":                      name,
				"accounts":                  []any{map[string]string{"account_id": s.storeAccount(f), "current_amount": "0"}},
				"target_amount":             "100",
				"start_date":                "2026-01-01",
				"transaction_currency_code": seededPrimaryCurrency,
			})
		}},
		{"get-recurring", func(f *firefly, name string) {
			s.storeNamed(f, "/v1/recurrences", recurrence(name, s.storeAccount(f), s.storeExpenseAccount(f)))
		}},
		{"get-rule-groups", func(f *firefly, name string) {
			s.storeNamed(f, "/v1/rule-groups", map[string]any{"title": name})
		}},
		{"get-rules", func(f *firefly, name string) {
			s.storeNamed(f, "/v1/rules", rule(name, s.storeRuleGroup(f), "update-journal", randomSuffix(), "e2e"))
		}},
	}
}

func (s *AutocompleteSuite) TestNamedObjects() {
	shared := s.env.shared

	for _, object := range s.namedObjects() {
		s.Run(object.verb+" suggests the own object by its name and not the one without the marker", func() {
			marker := newAutocompleteMarker()
			name := "e2e " + marker + " " + randomSuffix()
			other := "e2e " + newAutocompleteMarker()
			object.store(shared, name)
			object.store(shared, other)

			found := s.names(s.suggestions(s.run(shared, "autocomplete", object.verb, "--query", marker)))

			s.Contains(found, name)
			s.NotContains(found, other, "an object without the marker must not be suggested")
		})

		s.Run(object.verb+" takes the limit flag", func() {
			marker := newAutocompleteMarker()
			object.store(shared, "e2e "+marker+" a")
			object.store(shared, "e2e "+marker+" b")

			found := s.suggestions(s.run(shared, "autocomplete", object.verb, "--query", marker, "--limit", "1"))

			s.LessOrEqual(len(found), 1, "suggestions with --limit 1: %v", found)
		})
	}
}

func (s *AutocompleteSuite) TestGetAccounts() {
	shared := s.env.shared
	marker := newAutocompleteMarker()
	asset := "e2e asset " + marker
	expense := "e2e expense " + marker
	revenue := "e2e revenue " + marker
	assetID := s.str(s.apiStore(shared, "/v1/accounts", assetAccount(asset)), "id")
	s.apiStore(shared, "/v1/accounts", `{"name":"`+expense+`","type":"expense"}`)
	s.apiStore(shared, "/v1/accounts", `{"name":"`+revenue+`","type":"revenue"}`)

	s.Run("get-accounts suggests the own accounts by their names", func() {
		items := s.suggestions(s.run(shared, "autocomplete", "get-accounts", "--query", marker))

		s.Subset(s.names(items), []string{asset, expense})
		s.Equal(asset, s.str(s.suggestion(items, assetID), "name"))
		s.Equal("Asset account", s.str(s.suggestion(items, assetID), "type"))
	})

	s.Run("get-accounts filters by one type", func() {
		found := s.names(s.suggestions(s.run(shared, "autocomplete", "get-accounts", "--query", marker, "--types",
			"asset")))

		s.Contains(found, asset)
		s.NotContains(found, expense, "an expense account must not be suggested for type asset")
	})

	// The server keeps only the last value of a repeated types parameter, so the CLI has to join the values.
	s.Run("get-accounts filters by several types, as repeated flags or as a list in one value", func() {
		for _, types := range [][]string{{"--types", "asset", "--types", "expense"}, {"--types", "asset,expense"}} {
			args := append([]string{"autocomplete", "get-accounts", "--query", marker}, types...)
			found := s.names(s.suggestions(s.run(shared, args...)))

			s.Subset(found, []string{asset, expense}, "suggestions for %v", types)
			s.NotContains(found, revenue, "a revenue account must not be suggested for %v", types)
		}
	})

	s.Run("a type outside the enum is a usage error that lists every value in spec order", func() {
		s.requireUsage(s.run(shared, "autocomplete", "get-accounts", "--query", marker, "--types", "bogus"),
			`error: usage error: autocomplete get-accounts: --types: invalid value "bogus", expected one of `+
				accountTypeFilter)
	})

	s.Run("get-accounts --date shows the balance of that day", func() {
		s.storeTransaction(shared, withdrawal(assetID, "e2e balance "+randomSuffix(), "2026-01-10", "5"))

		for date, balance := range map[string]string{"2026-01-09": "€0.00", "2026-01-31": "-€5.00"} {
			items := s.suggestions(s.run(shared, "autocomplete", "get-accounts", "--query", marker, "--date", date))
			s.Equal(asset+" ("+balance+")", s.str(s.suggestion(items, assetID), "name_with_balance"), "on %s", date)
		}
	})

	s.Run("get-accounts takes the limit flag", func() {
		found := s.suggestions(s.run(shared, "autocomplete", "get-accounts", "--query", marker, "--limit", "1"))

		s.LessOrEqual(len(found), 1, "suggestions with --limit 1: %v", found)
	})

	// The server sends two messages on date; the CLI prints both in the server's order.
	s.Run("a date the server cannot read is rejected with both messages of the field in server order", func() {
		s.requireFailure(s.run(shared, "autocomplete", "get-accounts", "--query", marker, "--date", "bogus"), 1,
			`(?m)^error: firefly api: rejected: The date is not a valid date\. \(and 1 more error\)\n`+
				`  date: The date is not a valid date\.\n`+
				`  date: The date must be a date after 1970-01-02\.$`)
	})

	s.Run("a limit that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "autocomplete", "get-accounts", "--limit", "ten"),
			`error: usage error: autocomplete get-accounts: --limit: invalid value "ten", expected integer`)
	})
}

func (s *AutocompleteSuite) TestGetTransactions() {
	shared := s.env.shared
	marker := newAutocompleteMarker()
	description := "e2e " + marker + " " + randomSuffix()
	account := s.storeAccount(shared)
	group, journal := s.storeTransaction(shared, withdrawal(account, description, "2026-12-10", "3"))
	s.storeTransaction(shared, withdrawal(account, "e2e "+marker+" "+randomSuffix(), "2026-12-10", "4"))
	other := "e2e " + newAutocompleteMarker()
	s.storeTransaction(shared, withdrawal(account, other, "2026-12-10", "3"))

	s.Run("get-transactions suggests the own transaction by its description", func() {
		items := s.suggestions(s.run(shared, "autocomplete", "get-transactions", "--query", marker))

		own := s.suggestion(items, journal)
		s.Equal(description, s.str(own, "description"))
		s.Equal(group, s.str(own, "transaction_group_id"))
		s.NotContains(s.names(items), other, "a transaction without the marker must not be suggested")
	})

	s.Run("get-transactions-with-meta suggests the own transaction with its currency", func() {
		items := s.suggestions(s.run(shared, "autocomplete", "get-transactions-with-meta", "--query", marker))

		own := s.suggestion(items, journal)
		s.Equal(description, s.str(own, "description"))
		s.Equal(group, s.str(own, "transaction_group_id"))
		s.Equal(seededPrimaryCurrency, s.str(own, "currency_code"))
		s.equalDecimal("3", s.str(own, "amount"))
		s.NotContains(s.names(items), other, "a transaction without the marker must not be suggested")
	})

	s.Run("get-transactions takes the limit flag", func() {
		found := s.suggestions(s.run(shared, "autocomplete", "get-transactions", "--query", marker, "--limit", "1"))

		s.LessOrEqual(len(found), 1, "suggestions with --limit 1: %v", found)
	})

	s.Run("get-transactions-with-meta takes the limit flag", func() {
		found := s.suggestions(s.run(shared, "autocomplete", "get-transactions-with-meta", "--query", marker,
			"--limit", "1"))

		s.LessOrEqual(len(found), 1, "suggestions with --limit 1: %v", found)
	})
}

// TestGetTransactionTypes queries a seeded transaction type: the types are fixed, English names of the server.
// Without a query, 6.7.23 ignores limit and suggests every type, so the limit case sends a query that several types
// match.
func (s *AutocompleteSuite) TestGetTransactionTypes() {
	shared := s.env.shared

	s.Run("get-transaction-types suggests the seeded type by its name", func() {
		found := s.names(s.suggestions(s.run(shared, "autocomplete", "get-transaction-types", "--query",
			"Withdrawal")))

		s.Contains(found, "Withdrawal")
		s.NotContains(found, "Deposit")
	})

	s.Run("get-transaction-types takes the limit flag", func() {
		found := s.suggestions(s.run(shared, "autocomplete", "get-transaction-types", "--query", "e", "--limit", "1"))

		s.LessOrEqual(len(found), 1, "suggestions with --limit 1: %v", found)
	})
}

func (s *AutocompleteSuite) TestUsage() {
	shared := s.env.shared

	s.Run("a positional argument is an unexpected argument", func() {
		s.requireUsage(s.run(shared, "autocomplete", "get-tag", "x"),
			`error: usage error: autocomplete get-tag: unexpected argument "x", see 'firefly help autocomplete get-tag'`)
	})

	s.Run("a limit that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "autocomplete", "get-recurring", "--limit", "ten"),
			`error: usage error: autocomplete get-recurring: --limit: invalid value "ten", expected integer`)
	})

	s.Run("an unknown flag is a usage error", func() {
		s.requireUsage(s.run(shared, "autocomplete", "get-budgets", "--page", "2"),
			"error: invalid flag: flag provided but not defined: -page")
	})
}

func (s *AutocompleteSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help autocomplete lists the verbs of the group", func() {
		res := s.run(shared, "help", "autocomplete")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{
			"get-accounts", "get-bills", "get-budgets", "get-categories", "get-currencies", "get-object-groups",
			"get-piggies", "get-recurring", "get-rule-groups", "get-rules", "get-subscriptions", "get-tag",
			"get-transaction-types", "get-transactions", "get-transactions-with-meta",
		} {
			s.Contains(res.stdout, verb)
		}
	})

	for _, verb := range []string{
		"get-bills", "get-budgets", "get-categories", "get-currencies", "get-object-groups", "get-piggies",
		"get-recurring", "get-rule-groups", "get-rules", "get-subscriptions", "get-tag", "get-transaction-types",
		"get-transactions", "get-transactions-with-meta",
	} {
		s.Run("help autocomplete "+verb+" lists the query and limit flags", func() {
			s.requireOperationHelp(s.run(shared, "help", "autocomplete", verb), operationHelp{
				usage: "Usage: firefly [global flags] autocomplete " + verb + " [flags]",
				flags: []helpFlag{{entry: "--query string"}, {entry: "--limit integer"}, batchFlag()},
			})
		})
	}

	s.Run("help autocomplete get-accounts lists the flags with the values of the repeatable types", func() {
		s.requireOperationHelp(s.run(shared, "help", "autocomplete", "get-accounts"), operationHelp{
			usage: "Usage: firefly [global flags] autocomplete get-accounts [flags]",
			flags: []helpFlag{
				{entry: "--query string"},
				{entry: "--limit integer"},
				{entry: "--date string"},
				{entry: "--types string (repeatable)", oneOf: accountTypeFilter},
				batchFlag(),
			},
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "autocomplete", "frob"),
			`error: usage error: unknown command "autocomplete frob", see 'firefly help autocomplete'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "autocomplete"),
			"error: usage error: no command given, see 'firefly help autocomplete'")
	})
}
