//go:build e2e

package e2e_test

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strings"
	"unicode"
)

// accountSearchFieldFilter is the value list of the query enum AccountSearchFieldFilter, the --field flag of `search
// accounts`, in spec order.
const accountSearchFieldFilter = "all, iban, name, number, id"

// ignoredOperatorMessage is the message of the warning about an operator in the query of `search transactions` that
// Firefly III drops, because it does not know the name or reads no value for it.
const ignoredOperatorMessage = "search operator ignored by Firefly III"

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

// randomLetters returns a unique word without digits.
func randomLetters() string {
	return strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r - '2' + 'a' // the digits of rand.Text are 2 to 7, its letters upper case
		}

		return r
	}, rand.Text())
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

	// Go decodes what it cannot read as U+FFFD, so the search would look for another text and find nothing.
	s.Run("search transactions --batch reports unreadable queries as invalid and sends the others", func() {
		stdin := "{\"query\":{\"query\":\"K\xfcche\"}}\n" + `{"query":{"query":"K\ud800che"}}` + "\n" +
			s.jsonBody(map[string]any{"query": map[string]string{"query": "description_contains:" + marker}}) + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "search", "transactions", "--batch")

		s.Require().Equal(1, res.exitCode, res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3)
		s.Equal([]string{"invalid", "invalid", "ok"}, []string{lines[0].Result, lines[1].Result, lines[2].Result})
		s.Equal("invalid JSON: not valid UTF-8; save the input as UTF-8 without a byte order mark", lines[0].Error)
		s.Equal(`invalid JSON: unpaired surrogate \ud800`, lines[1].Error)
	})

	s.Run("search transactions without --query is a usage error", func() {
		s.requireUsage(s.run(shared, "search", "transactions"),
			"error: usage error: search transactions: missing flag --query, see 'ff3 help search transactions'")
	})

	// The positional arguments are checked before the required flags (docs/architecture.md, "Checks before sending").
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

// noBreakSpace is a space that other programs put into copied text.
const noBreakSpace = "\u00a0"

// leftToRightMark is an invisible character that other programs put in front of copied text.
const leftToRightMark = "\u200e"

// loggedOperator is a log line about a search operator, in the JSON format of `--log-format json`.
type loggedOperator struct {
	Level    string `json:"level"`
	Message  string `json:"msg"`
	Operator string `json:"operator"`
}

// jsonLog makes a run of the CLI write its log as JSON, for [SearchSuite.ignoredOperators].
func jsonLog() map[string]string {
	return map[string]string{"FIREFLY_LOG_FORMAT": "json"}
}

// ignoredOperators returns the operators that a run with [jsonLog] warned about, in the order of the log. Every line on
// stderr must be such a warning.
func (s *SearchSuite) ignoredOperators(res dockerResult) []string {
	s.T().Helper()

	var operators []string
	for line := range strings.Lines(res.stderr) {
		var logged loggedOperator
		s.Require().NoError(json.Unmarshal([]byte(line), &logged), "log line %q", line)
		s.Equal("WARN", logged.Level, "level of %q", line)
		s.Equal(ignoredOperatorMessage, logged.Message, "message of %q", line)
		operators = append(operators, logged.Operator)
	}

	return operators
}

// searchBatch runs `search transactions --batch` on f with one line per query and returns the ids that each line has
// found, and the operators that the run warned about.
func (s *SearchSuite) searchBatch(f *firefly, queries ...string) ([][]string, []string) {
	s.T().Helper()

	var stdin strings.Builder
	for _, query := range queries {
		stdin.WriteString(s.jsonBody(map[string]any{"query": map[string]string{"query": query}}) + "\n")
	}
	res := s.runWith(f, cliInput{stdin: stdin.String(), env: jsonLog()}, "search", "transactions", "--batch")
	s.Require().Zero(res.exitCode, "exit code; stdout:\n%s\nstderr:\n%s", res.stdout, res.stderr)

	lines := s.batch(res)
	s.Require().Len(lines, len(queries), res.stdout)
	found := make([][]string, 0, len(lines))
	for _, line := range lines {
		found = append(found, s.ids(s.items(s.decodeJSON(line.Body), "data")))
	}

	return found, s.ignoredOperators(res)
}

// operatorTransactions are the transactions that the tests of the search operators look for. The descriptions of all
// three contain marker.
type operatorTransactions struct {
	marker string
	// tag is the tag of tagged only.
	tag string
	// tagged, untagged and colon are ids. The description of colon is the marker, a space and `memo:paid`.
	tagged, untagged, colon string
}

// storeOperatorTransactions books the transactions on f through the API, not the CLI.
func (s *SearchSuite) storeOperatorTransactions(f *firefly) operatorTransactions {
	s.T().Helper()

	own := operatorTransactions{marker: newSearchMarker(), tag: newSearchMarker()}
	account := s.storeAccount(f)
	own.tagged, _ = s.storeMarkedTransaction(f, account, own.marker, map[string]any{"tags": []string{own.tag}})
	own.untagged, _ = s.storeMarkedTransaction(f, account, own.marker, nil)
	own.colon, _ = s.storeMarkedTransaction(f, account, own.marker,
		map[string]any{"description": own.marker + " memo:paid"})

	return own
}

// TestIgnoredOperators compares the warnings with the found transactions: Firefly III drops these operators without an
// error, so the transactions show how it has read each query.
func (s *SearchSuite) TestIgnoredOperators() {
	shared := s.env.shared
	own := s.storeOperatorTransactions(shared)
	marked, tag := "description_contains:"+own.marker+" ", own.tag
	all := []string{own.tagged, own.untagged, own.colon}

	for _, tc := range []struct {
		name, query string
		want        []string
		ignored     []string
	}{
		{"unknown, next to a valid one", marked + "tagg_is:" + tag, all, []string{"tagg_is"}},
		{"unknown, alone", "tagg_is:" + tag, nil, []string{"tagg_is"}},
		{"unknown, at the end without a value", marked + "tagg_is:", all, []string{"tagg_is"}},
		{
			"several unknown, in the order of the query, once each and in lower case",
			marked + "Zeta:1 -alpha:2 (beta:3 zeta:4)", all,
			[]string{"zeta", "alpha", "beta"},
		},
		{"unknown, another one follows after a space", "tagg_is: " + marked, all, []string{"tagg_is"}},
		{"unknown, another one follows directly", "tagg_is:" + marked, all, []string{"tagg_is"}},
		{"known, another one follows after a space", "tag_is: " + marked, all, []string{"tag_is"}},
		{"known, another one follows directly", "tag_is:" + marked, all, []string{"tag_is"}},
		// The text before the last colon outside quotes is the name, so the value of the first operator becomes one.
		{
			"a value with a colon and without quotes", "description_contains:memo:paid", nil,
			[]string{"description_contains", "memo"},
		},
		// No transaction has the marker as its tag; the text in the brackets is searched in the descriptions.
		{"unknown, before a bracket", "tagg_is:(" + own.marker + ")", all, []string{"tagg_is"}},
		{"known, before a bracket", "tag_is:(" + own.marker + ")", all, []string{"tag_is"}},
		{"known, a bracket closes before a value", marked + "(tag_is:)", all, []string{"tag_is"}},
		// Firefly III has this operator in its list, but does nothing with it, so it does not narrow the result.
		{"known, never applied", marked + "user_action:" + tag, all, []string{"user_action"}},
		// Firefly III replaces this space before it reads the query, so a term and a quoted text start after it.
		{
			"unknown, before a no-break space", "tagg_is:" + tag + noBreakSpace + marked, all, []string{"tagg_is"},
		},
		{
			"unknown, after a no-break space and a quoted text",
			"description_contains:" + own.marker + noBreakSpace + `"memo " tagg_is:y`,
			[]string{own.colon},
			[]string{"tagg_is"},
		},
		// It removes this mark at the start, so the bracket is the first character.
		{
			"known, in brackets after an invisible character", leftToRightMark + "(" + own.marker + " tag_is:)", all,
			[]string{"tag_is"},
		},
		// It removes a line feed without a replacement.
		{
			"known, joined with the word before a line feed", marked + own.marker + "\ntag_is:" + tag, all,
			[]string{own.marker + "tag_is"},
		},
	} {
		s.Run(tc.name, func() {
			res := s.runWith(shared, cliInput{env: jsonLog()}, "search", "transactions", "--query", tc.query)

			s.ElementsMatch(tc.want, s.ids(s.items(s.requireJSON(res), "data")))
			s.Equal(tc.ignored, s.ignoredOperators(res))
		})
	}
}

// TestUnsupportedOperators expects an error of the server: 6.7.23 lists these operators, but has no code for them.
func (s *SearchSuite) TestUnsupportedOperators() {
	shared := s.env.shared
	own := s.storeOperatorTransactions(shared)
	marked := "description_contains:" + own.marker + " "

	for _, operator := range []string{
		"created_on:today", "-created_on:today", "updated_on:today", "-updated_on:today", "-sepa_ct_is:x", "-user_action:x",
	} {
		s.Run(operator+" reaches the server, which fails with a server error", func() {
			res := s.run(shared, "search", "transactions", "--query", marked+operator)

			s.requireFailure(res, 1, `(?m)^error: firefly api: server error: .*Unsupported search operator`)
		})
	}

	for _, operator := range []string{"created_at_on:today", "updated_at_on:today"} {
		s.Run(operator+" finds the transactions of today", func() {
			found := s.ids(s.allPages(shared, "search", "transactions", "--query", marked+operator))

			s.ElementsMatch([]string{own.tagged, own.untagged, own.colon}, found)
		})
	}
}

// TestIgnoredOperatorsLog checks where the warning goes and which commands give it.
func (s *SearchSuite) TestIgnoredOperatorsLog() {
	shared := s.env.shared
	own := s.storeOperatorTransactions(shared)
	marked, tag := "description_contains:"+own.marker+" ", own.tag

	s.Run("the warning is a normal log line", func() {
		res := s.run(shared, "search", "transactions", "--query", "tagg_is:"+tag)

		s.requireJSON(res)
		s.Regexp(`^time=\S+ level=WARN msg="`+ignoredOperatorMessage+`" operator=tagg_is\n$`, res.stderr)
	})

	s.Run("--batch warns for each line", func() {
		found, ignored := s.searchBatch(shared, marked+"tagg_is:"+tag, marked+"tag_is:"+tag, "tagg_is:"+tag)

		s.ElementsMatch([]string{own.tagged, own.untagged, own.colon}, found[0])
		s.Equal([]string{own.tagged}, found[1])
		s.Empty(found[2])
		s.Equal([]string{"tagg_is", "tagg_is"}, ignored)
	})

	s.Run("search accounts has no operators and gives no warning", func() {
		res := s.run(shared, "search", "accounts", "--query", "tagg_is:"+tag, "--field", "name")

		s.requireJSON(res)
		s.Empty(res.stderr)
	})
}

// TestKnownOperators checks that a query gives no warning if Firefly III applies all its operators.
func (s *SearchSuite) TestKnownOperators() {
	shared := s.env.shared
	own := s.storeOperatorTransactions(shared)
	marked, tag := "description_contains:"+own.marker+" ", own.tag
	untagged := []string{own.untagged, own.colon}

	cases := []struct {
		name, query string
		want        []string
	}{
		{"an operator", marked + "tag_is:" + tag, []string{own.tagged}},
		{"an alias", marked + "tag:" + tag, []string{own.tagged}},
		{"a negated operator", marked + "-tag_is:" + tag, untagged},
		{"an operator in brackets", marked + "(tag_is:" + tag + ")", []string{own.tagged}},
		{"negated brackets", marked + "-(tag_is:" + tag + ")", untagged},
		{"upper case", "DESCRIPTION_CONTAINS:" + own.marker + " Tag_Is:" + tag, []string{own.tagged}},
		{"a space after the colon", marked + "tag_is: " + tag, []string{own.tagged}},
		{"an operator after a quote", `description_contains:"` + own.marker + `"tag_is:` + tag, []string{own.tagged}},
		{"a no-break space between two", "tag_is:" + tag + noBreakSpace + marked, []string{own.tagged}},
		{"a line break of Windows between two", "tag_is:" + tag + "\r\n" + marked, []string{own.tagged}},
		// At the end, the operator is applied with an empty value, and no transaction has an empty tag.
		{"no value at the end", marked + "tag_is:", nil},
		{"no value, alone", "tag_is:", nil},
		{"an empty value in quotes", marked + `tag_is:""`, nil},
		{"a colon in quoted words", `"` + own.marker + ` memo:paid"`, []string{own.colon}},
		{"a colon in a quoted value", `description_contains:"` + own.marker + ` memo:paid"`, []string{own.colon}},
	}

	s.Run("known operators and quoted colons give no warning", func() {
		queries := make([]string, 0, len(cases))
		for _, tc := range cases {
			queries = append(queries, tc.query)
		}

		found, ignored := s.searchBatch(shared, queries...)

		s.Empty(ignored)
		for i, tc := range cases {
			s.ElementsMatch(tc.want, found[i], "%s: %s", tc.name, tc.query)
		}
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
		// The search for the id finds it anywhere in a name, so the name of this account has no digit.
		unnamed := s.str(s.apiStore(shared, "/v1/accounts",
			`{"name":"search by id `+randomLetters()+`","type":"asset","account_role":"defaultAsset"}`), "id")
		named := s.storeMarkedAccount(shared, "asset", "named after "+unnamed)
		search := func(field string) []string {
			return s.ids(s.items(s.requireJSON(s.run(shared, "search", "accounts", "--query", unnamed, "--field",
				field)), "data"))
		}

		byID := search("id")
		s.Contains(byID, unnamed)
		s.NotContains(byID, named, "an account with the id in its name must not be found by id")
		byName := search("name")
		s.Contains(byName, named)
		s.NotContains(byName, unnamed, "the account with the id must not be found by name")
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

	// The required flags are checked before the values (docs/architecture.md, "Checks before sending").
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
