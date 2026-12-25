//go:build e2e

package e2e_test

import (
	"encoding/json"
	"net/http"
)

// accountSearchFieldFilter is the value list of the query enum AccountSearchFieldFilter, the --field flag of `search
// accounts`, in spec order.
const accountSearchFieldFilter = "all, iban, name, number, id"

// SearchSuite covers the search group. Every test searches for objects it created itself, named with a marker of its
// own, and asserts only that its own objects are, or are not, among the results. Transactions are booked in December
// 2026 on the test's own accounts.
type SearchSuite struct {
	groupSuite
}

// newSearchMarker returns a unique word for the names of the objects of one test, the query that finds them.
func newSearchMarker() string {
	return "e2esearch" + randomSuffix()
}

// storeMarkedAccount creates an account of the type (asset or expense) named with marker on f through the API, not
// the CLI, and returns its id.
func (s *SearchSuite) storeMarkedAccount(f *firefly, kind, marker string) string {
	s.T().Helper()

	body := map[string]string{"name": "e2e " + kind + " " + marker + " " + randomSuffix(), "type": kind}
	if kind == "asset" {
		body["account_role"] = "defaultAsset"
	}

	return s.str(s.apiStore(f, "/v1/accounts", s.jsonBody(body)), "id")
}

// storeMarkedTransaction books a withdrawal from the asset account sourceID whose description contains marker on f
// through the API, not the CLI, with the split fields fields, and returns the id of its transaction group and its
// description.
func (s *SearchSuite) storeMarkedTransaction(f *firefly, sourceID, marker string, fields map[string]any) (string,
	string,
) {
	s.T().Helper()

	description := "e2e search " + marker + " " + randomSuffix()
	group, _ := s.storeTransaction(f, s.withSplit(withdrawal(sourceID, description, "2026-12-08", "1"), fields))

	return group, description
}

// count returns the count of the output of `search count-transactions`, which must succeed.
func (s *SearchSuite) count(res dockerResult) int64 {
	s.T().Helper()

	number, ok := s.field(s.requireJSON(res), "count").(json.Number)
	s.Require().True(ok, "count is not a number: %s", res.stdout)
	count, err := number.Int64()
	s.Require().NoError(err)

	return count
}

func (s *SearchSuite) TestTransactions() {
	shared := s.env.shared
	marker := newSearchMarker()
	account := s.storeAccount(shared)
	first, _ := s.storeMarkedTransaction(shared, account, marker, nil)
	second, _ := s.storeMarkedTransaction(shared, account, marker, nil)
	other, _ := s.storeMarkedTransaction(shared, account, newSearchMarker(), nil)

	s.Run("search transactions finds the own transactions by the marker in their descriptions", func() {
		found := s.ids(s.allPages(shared, "search", "transactions", "--query", marker))

		s.Subset(found, []string{first, second})
		s.NotContains(found, other, "a transaction without the marker must not be found")
	})

	s.Run("search transactions pages by the paging flags", func() {
		s.requirePaged([]string{first, second}, func(page string) any {
			return s.requireJSON(s.run(shared, "search", "transactions", "--limit", "1", "--page", page, "--query",
				marker))
		})
	})

	s.Run("search transactions --batch runs one search per envelope and reports the invalid one", func() {
		stdin := `{"query":{"query":"` + marker + `"}}` + "\n" +
			`{"query":{"query":"` + marker + `","limit":"ten"}}` + "\n" +
			`{"query":{"query":"` + marker + `","limit":100}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "search", "transactions", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Contains(s.ids(s.items(s.decodeJSON(lines[i].Body), "data")), first)
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal(`query limit: invalid value "ten", expected integer`, lines[1].Error)
	})

	s.Run("search transactions without --query is a usage error", func() {
		s.requireUsage(s.run(shared, "search", "transactions"),
			"error: usage error: search transactions: missing flag --query, see 'ff3 help search transactions'")
	})

	// The positional arguments are checked before the required flags (docs/architecture.md, "Settings and flags").
	s.Run("an unexpected argument is reported before the missing --query", func() {
		s.requireUsage(s.run(shared, "search", "transactions", marker),
			`error: usage error: search transactions: unexpected argument "`+marker+`", `+
				`see 'ff3 help search transactions'`)
	})

	s.Run("a limit that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "search", "transactions", "--query", marker, "--limit", "ten"),
			`error: usage error: search transactions: --limit: invalid value "ten", expected integer`)
	})
}

func (s *SearchSuite) TestAccounts() {
	shared := s.env.shared
	marker := newSearchMarker()
	first := s.storeMarkedAccount(shared, "asset", marker)
	second := s.storeMarkedAccount(shared, "asset", marker)
	expense := s.storeMarkedAccount(shared, "expense", marker)
	other := s.storeMarkedAccount(shared, "asset", newSearchMarker())

	s.Run("search accounts finds the own accounts by the marker in their names", func() {
		found := s.ids(s.items(s.requireJSON(s.run(shared, "search", "accounts", "--query", marker, "--field",
			"name")), "data"))

		s.Subset(found, []string{first, second, expense})
		s.NotContains(found, other, "an account without the marker must not be found")
	})

	s.Run("search accounts filters by type", func() {
		found := s.ids(s.items(s.requireJSON(s.run(shared, "search", "accounts", "--query", marker, "--type",
			"expense", "--field", "all")), "data"))

		s.Contains(found, expense)
		s.NotContains(found, first, "an asset account must not be found as expense account")
	})

	s.Run("search accounts searches only the field of --field", func() {
		named := s.storeMarkedAccount(shared, "asset", "named after "+first)
		search := func(field string) []string {
			return s.ids(s.items(s.requireJSON(s.run(shared, "search", "accounts", "--query", first, "--field",
				field)), "data"))
		}

		byID := search("id")
		s.Contains(byID, first)
		s.NotContains(byID, named, "an account with the id in its name must not be found by id")
		byName := search("name")
		s.Contains(byName, named)
		s.NotContains(byName, first, "the account with the id must not be found by name")
	})

	// 6.7.23 ignores limit and page here and returns all results on one page, so only the run is asserted.
	s.Run("search accounts takes the paging flags", func() {
		list := s.requireJSON(s.run(shared, "search", "accounts", "--limit", "1", "--page", "1", "--query", marker,
			"--field", "name"))

		s.NotEmpty(s.items(list, "data"))
	})

	s.Run("search accounts without --query and --field is a usage error that names both in spec order", func() {
		s.requireUsage(s.run(shared, "search", "accounts"),
			"error: usage error: search accounts: missing flags --query, --field, "+
				"see 'ff3 help search accounts'")
	})

	s.Run("search accounts without --field is a usage error", func() {
		s.requireUsage(s.run(shared, "search", "accounts", "--query", marker),
			"error: usage error: search accounts: missing flag --field, see 'ff3 help search accounts'")
	})

	// The required flags (docs/architecture.md, "Settings and flags") are checked before the values
	// (docs/architecture.md, "Checks before sending").
	s.Run("a missing --query is reported before an invalid --field", func() {
		s.requireUsage(s.run(shared, "search", "accounts", "--field", "bogus"),
			"error: usage error: search accounts: missing flag --query, see 'ff3 help search accounts'")
	})

	s.Run("a field outside the enum is a usage error that lists every value in spec order", func() {
		s.requireUsage(s.run(shared, "search", "accounts", "--query", marker, "--field", "bogus"),
			`error: usage error: search accounts: --field: invalid value "bogus", expected one of `+
				accountSearchFieldFilter)
	})

	s.Run("a type outside the enum is a usage error that lists every value in spec order", func() {
		s.requireUsage(s.run(shared, "search", "accounts", "--query", marker, "--field", "name", "--type", "bogus"),
			`error: usage error: search accounts: --type: invalid value "bogus", expected one of `+accountTypeFilter)
	})
}

// TestCountTransactions asserts the count only against the test's own unique values: at least one for a value of an
// own transaction, and none for one whose only transaction was deleted.
func (s *SearchSuite) TestCountTransactions() {
	shared := s.env.shared
	marker := newSearchMarker()
	account := s.storeAccount(shared)
	notes, external, internal := "e2e notes "+marker, "e2e-external-"+marker, "e2e-internal-"+marker
	fields := map[string]any{"notes": notes, "external_id": external, "internal_reference": internal}
	_, description := s.storeMarkedTransaction(shared, account, marker, fields)

	s.Run("count-transactions counts the own transaction by each filter", func() {
		for _, filter := range [][]string{
			{"--description", description},
			{"--notes", notes},
			{"--external-identifier", external},
			{"--internal-reference", internal},
		} {
			args := append([]string{"search", "count-transactions"}, filter...)
			s.GreaterOrEqual(s.count(s.run(shared, args...)), int64(1), "count of %v", filter)
		}
	})

	s.Run("count-transactions counts a deleted own transaction only with --include-deleted", func() {
		deleted, deletedDescription := s.storeMarkedTransaction(shared, account, newSearchMarker(), nil)
		status, res := s.api(shared, http.MethodDelete, "/v1/transactions/"+deleted, "")
		s.Require().Equal(http.StatusNoContent, status, "delete transaction %s: %v", deleted, res)

		s.Zero(s.count(s.run(shared, "search", "count-transactions", "--description", deletedDescription)))
		s.GreaterOrEqual(s.count(s.run(shared, "search", "count-transactions", "--include-deleted", "--description",
			deletedDescription)), int64(1))
	})

	s.Run("count-transactions without filters prints a count", func() {
		s.count(s.run(shared, "search", "count-transactions"))
	})

	s.Run("an unknown flag is a usage error", func() {
		s.requireUsage(s.run(shared, "search", "count-transactions", "--bogus", "x"),
			"error: invalid flag: flag provided but not defined: -bogus")
	})
}

func (s *SearchSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help search lists the verbs of the group", func() {
		res := s.run(shared, "help", "search")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{"accounts", "count-transactions", "transactions"} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("help search accounts lists the flags with the required ones and both enums", func() {
		s.requireOperationHelp(s.run(shared, "help", "search", "accounts"), operationHelp{
			usage: "Usage: ff3 [global flags] search accounts [flags]",
			flags: []helpFlag{
				{entry: "--limit integer"},
				{entry: "--page integer"},
				{entry: "--query string", required: true},
				{entry: "--type string", oneOf: accountTypeFilter},
				{entry: "--field string", oneOf: accountSearchFieldFilter, required: true},
				batchFlag(),
			},
		})
	})

	s.Run("search transactions -h lists the flags with the required query", func() {
		s.requireOperationHelp(s.run(shared, "search", "transactions", "-h"), operationHelp{
			usage: "Usage: ff3 [global flags] search transactions [flags]",
			flags: []helpFlag{
				{entry: "--limit integer"},
				{entry: "--page integer"},
				{entry: "--query string", required: true},
				batchFlag(),
			},
		})
	})

	s.Run("help search count-transactions lists the filters with the boolean without a type word", func() {
		s.requireOperationHelp(s.run(shared, "help", "search", "count-transactions"), operationHelp{
			usage: "Usage: ff3 [global flags] search count-transactions [flags]",
			flags: []helpFlag{
				{entry: "--external-identifier string", key: "external_identifier"},
				{entry: "--internal-reference string", key: "internal_reference"},
				{entry: "--notes string"},
				{entry: "--description string"},
				{entry: "--include-deleted", key: "include_deleted"},
				batchFlag(),
			},
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "search", "frob"),
			`error: usage error: unknown command "search frob", see 'ff3 help search'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "search"), "error: usage error: no command given, see 'ff3 help search'")
	})
}
