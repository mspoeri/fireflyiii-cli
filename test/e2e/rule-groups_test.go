//go:build e2e

package e2e_test

import (
	"encoding/json"
	"strings"
)

// ruleGroupUpdateFields returns the body fields of `rule-groups update`, the properties of RuleGroupUpdate in the
// spec, sorted by name as the operation help prints them.
func ruleGroupUpdateFields() []string {
	return []string{"active", "description", "order", "title"}
}

// RuleGroupsSuite covers the rule-groups group. Rule groups belong to the owner, whom all suites share, so every test
// works on rule groups it created itself, whose rules match only journals with a unique marker in the description on
// the test's own accounts. `rule-groups fire` changes journals and runs on a fresh instance (docs/development.md,
// "Writing end-to-end tests").
type RuleGroupsSuite struct {
	groupSuite
}

// ruleGroupAttributes returns the attributes of the rule group id on f, read through the API, or nil if it does not
// exist.
func (s *RuleGroupsSuite) ruleGroupAttributes(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/rule-groups/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// ruleGroupTitles returns the titles of all rule groups on f, read through the API.
func (s *RuleGroupsSuite) ruleGroupTitles(f *firefly) []string {
	s.T().Helper()

	groups := s.apiAll(f, "/v1/rule-groups", nil)
	titles := make([]string, 0, len(groups))
	for _, group := range groups {
		titles = append(titles, s.str(group, "attributes", "title"))
	}

	return titles
}

// groupMatch is a rule group of the test with one rule and the own transaction that the rule matches.
type groupMatch struct {
	// group is the rule group id.
	group string
	// account is the id of the asset account of the transaction.
	account string
	// transaction is the id of the transaction group.
	transaction string
	// other and elsewhere are the account and the id of a second transaction on the same day that the rule matches too.
	other, elsewhere string
	// notes are the notes that the rule's action sets.
	notes string
}

// matched stores a new own rule group on f with a rule in it, and a withdrawal on date (YYYY-MM-DD) from a new own
// asset account whose description the rule matches, and a second one like it from another own asset account.
func (s *RuleGroupsSuite) matched(f *firefly, date string) groupMatch {
	s.T().Helper()

	marker := randomSuffix()
	match := groupMatch{
		group: s.storeRuleGroup(f), account: s.storeAccount(f), other: s.storeAccount(f),
		notes: "e2e group fired " + marker,
	}
	s.storeRule(f, match.group, marker, match.notes)
	match.transaction, _ = s.storeTransaction(f, withdrawal(match.account, "e2e group match "+marker, date, "1"))
	match.elsewhere, _ = s.storeTransaction(f, withdrawal(match.other, "e2e group match "+marker, date, "1"))

	return match
}

func (s *RuleGroupsSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		title := newRuleGroupTitle()

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"title":"` + title + `","description":"e2e"}`},
			"rule-groups", "store"))

		s.Equal("rule_groups", s.str(stored, "data", "type"))
		s.Equal(title, s.str(stored, "data", "attributes", "title"))
		s.Equal("e2e", s.str(stored, "data", "attributes", "description"))
		s.Equal(title, s.str(s.ruleGroupAttributes(shared, s.str(stored, "data", "id")), "title"),
			"the rule group must exist")
	})

	s.Run("store rejects an unknown body field with exit code 2 and sends nothing", func() {
		title := newRuleGroupTitle()

		res := s.runWith(shared, cliInput{stdin: `{"title":"` + title + `","rules":[]}`}, "rule-groups", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: rules")
		s.NotContains(s.ruleGroupTitles(shared), title, "the rule group must not exist")
	})

	s.Run("store rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		title := newRuleGroupTitle()

		res := s.runWith(shared, cliInput{stdin: `{"title":"` + title + `","order":"1"}`}, "rule-groups", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: order: expected number, got string")
		s.NotContains(s.ruleGroupTitles(shared), title, "the rule group must not exist")
	})

	s.Run("a rule group without title is rejected with the field message", func() {
		res := s.runWith(shared, cliInput{stdin: `{"description":"e2e"}`}, "rule-groups", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The title field is required\.\n`+
			`  title: The title field is required\.$`)
	})

	s.Run("a taken title is rejected with the field message", func() {
		id := s.storeRuleGroup(shared)
		taken := s.str(s.ruleGroupAttributes(shared, id), "title")

		res := s.runWith(shared, cliInput{stdin: `{"title":"` + taken + `"}`}, "rule-groups", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This name is already in use\.\n`+
			`  title: This name is already in use\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		titles := []string{newRuleGroupTitle(), newRuleGroupTitle(), newRuleGroupTitle()}
		var stdin strings.Builder
		for i, title := range titles {
			body := map[string]any{"title": title}
			if i == 1 {
				body["bogus"] = 1
			}
			stdin.WriteString(`{"body":` + s.jsonBody(body) + "}\n")
		}

		res := s.runWith(shared, cliInput{stdin: stdin.String()}, "rule-groups", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(titles[i], s.str(s.decodeJSON(lines[i].Body), "data", "attributes", "title"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		stored := s.ruleGroupTitles(shared)
		s.Contains(stored, titles[0])
		s.NotContains(stored, titles[1], "the rule group of the invalid line must not exist")
		s.Contains(stored, titles[2])
	})
}

func (s *RuleGroupsSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the rule group by id", func() {
		id := s.storeRuleGroup(shared)

		got := s.requireJSON(s.run(shared, "rule-groups", "get", id))

		s.Equal("rule_groups", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(s.str(s.ruleGroupAttributes(shared, id), "title"), s.str(got, "data", "attributes", "title"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "rule-groups", "get", unknownID))
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "rule-groups", "get"),
			"error: usage error: rule-groups get: missing argument <id>, see 'ff3 help rule-groups get'")
	})
}

func (s *RuleGroupsSuite) TestList() {
	shared := s.env.shared
	id := s.storeRuleGroup(shared)

	s.Run("list contains the own rule group", func() {
		s.Contains(s.ids(s.allPages(shared, "rule-groups", "list")), id)
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.storeRuleGroup(shared)
		}

		s.requireSecondPage(shared, "rule-groups")
	})

	s.Run("a limit that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "rule-groups", "list", "--limit", "1.5"),
			`error: usage error: rule-groups list: --limit: invalid value "1.5", expected integer`)
	})
}

func (s *RuleGroupsSuite) TestListRule() {
	shared := s.env.shared

	s.Run("list-rule contains the rule of the own rule group", func() {
		group := s.storeRuleGroup(shared)
		rule := s.storeRule(shared, group, randomSuffix(), "e2e notes")

		rules := s.allPages(shared, "rule-groups", "list-rule", group)

		s.Contains(s.ids(rules), rule)
		for _, item := range rules {
			s.Equal(group, s.str(item, "attributes", "rule_group_id"))
		}
	})

	// The own rule group has only the own rules.
	s.Run("list-rule --page --limit pages through the rules of the own rule group", func() {
		group := s.storeRuleGroup(shared)
		rules := []string{
			s.storeRule(shared, group, randomSuffix(), "e2e notes"),
			s.storeRule(shared, group, randomSuffix(), "e2e notes"),
			s.storeRule(shared, group, randomSuffix(), "e2e notes"),
		}

		s.requirePaged(rules, func(page string) any {
			return s.requireJSON(s.run(shared, "rule-groups", "list-rule", "--page", page, "--limit", "1", group))
		})
	})

	s.Run("list-rule of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "rule-groups", "list-rule", unknownID))
	})
}

func (s *RuleGroupsSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		id := s.storeRuleGroup(shared)
		title := newRuleGroupTitle()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"title":"` + title + `","active":false}`},
			"rule-groups", "update", id))

		s.Equal(title, s.str(updated, "data", "attributes", "title"))
		s.Equal(title, s.str(s.ruleGroupAttributes(shared, id), "title"))
		s.Equal(false, s.field(s.ruleGroupAttributes(shared, id), "active"))
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		id := s.storeRuleGroup(shared)
		got := s.requireJSON(s.run(shared, "rule-groups", "get", id))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		title := s.str(attributes, "title")
		attributes["title"] = newRuleGroupTitle()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "rule-groups", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+
			s.unknownFields(attributes, ruleGroupUpdateFields()))
		s.Equal(title, s.str(s.ruleGroupAttributes(shared, id), "title"), "the rule group must be unchanged")

		stripped := s.withoutNulls(attributes, ruleGroupUpdateFields())
		res = s.runWith(shared, cliInput{stdin: s.jsonBody(stripped)}, "rule-groups", "update", id)

		s.Equal(attributes["title"], s.str(s.requireJSON(res), "data", "attributes", "title"))
		s.Equal(attributes["title"], s.str(s.ruleGroupAttributes(shared, id), "title"))
	})

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"title":"` + newRuleGroupTitle() + `"}`}, "rule-groups", "update",
			unknownID)

		s.requireNotFound(res)
	})
}

func (s *RuleGroupsSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own rule group with its rule and prints nothing", func() {
		id := s.storeRuleGroup(shared)
		rule := s.storeRule(shared, id, randomSuffix(), "e2e notes")

		res := s.run(shared, "rule-groups", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.ruleGroupAttributes(shared, id), "the rule group must be deleted")
		s.Nil(s.apiData(shared, "/v1/rules/"+rule), "the rule of the group must be deleted")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "rule-groups", "delete", unknownID))
	})
}

// TestTest only reads: `rule-groups test` lists the journals the rules of a group would change, without changing
// them. 6.7.23 puts all results on one page, whatever --limit says, as for `rules test` (docs/firefly-iii-api.md,
// "Ignored query parameters"), so the paging flags are only passed.
func (s *RuleGroupsSuite) TestTest() {
	shared := s.env.shared
	match := s.matched(shared, "2026-07-21")

	s.Run("test lists only the transaction of the account that the group's rule matches in the range", func() {
		list := s.requireJSON(s.run(shared, "rule-groups", "test", "--start", "2026-07-01", "--end", "2026-07-31",
			"--accounts", match.account, match.group))

		s.Equal([]string{match.transaction}, s.ids(s.items(list, "data")))
		s.Nil(s.splitNotes(shared, match.transaction), "test must not change the transaction")
	})

	s.Run("test with two accounts lists the transactions of both", func() {
		list := s.requireJSON(s.run(shared, "rule-groups", "test", "--start", "2026-07-01", "--end", "2026-07-31",
			"--accounts", match.account, "--accounts", match.other, match.group))

		s.ElementsMatch([]string{match.transaction, match.elsewhere}, s.ids(s.items(list, "data")))
	})

	// 6.7.23 reads only --page, and only for the page number in the answer: every page has all transactions.
	s.Run("test takes the paging and search limit flags and passes the page", func() {
		list := s.requireJSON(s.run(shared, "rule-groups", "test", "--page", "2", "--limit", "5", "--start",
			"2026-07-01", "--end", "2026-07-31", "--search-limit", "100", "--triggered-limit", "10", "--accounts",
			match.account, match.group))

		s.Contains(s.ids(s.items(list, "data")), match.transaction)
		s.Equal(json.Number("2"), s.field(list, "meta", "pagination", "current_page"))
	})

	s.Run("test of another range does not list the own transaction", func() {
		list := s.requireJSON(s.run(shared, "rule-groups", "test", "--start", "2026-08-01", "--end", "2026-08-31",
			"--accounts", match.account, match.group))

		s.NotContains(s.ids(s.items(list, "data")), match.transaction)
	})

	s.Run("a search limit that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "rule-groups", "test", "--search-limit", "all", match.group),
			`error: usage error: rule-groups test: --search-limit: invalid value "all", expected integer`)
	})

	s.Run("test of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "rule-groups", "test", "--start", "2026-07-01", "--end", "2026-07-31",
			unknownID))
	})
}

// TestFire uses a fresh instance, because firing the rules of a group changes journals (docs/development.md, "Writing
// end-to-end tests").
func (s *RuleGroupsSuite) TestFire() {
	fresh := s.env.fresh(s.T())

	s.Run("fire applies the group's rule to the transaction of the account in the range only, printing nothing", func() {
		match := s.matched(fresh, "2026-07-21")
		out := s.matched(fresh, "2026-07-21")

		res := s.run(fresh, "rule-groups", "fire", "--start", "2026-07-01", "--end", "2026-07-31", "--accounts",
			match.account, match.group)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Equal(match.notes, s.splitNotes(fresh, match.transaction), "the rule must set the notes")
		s.Nil(s.splitNotes(fresh, match.elsewhere), "a transaction of another account must not change")

		res = s.run(fresh, "rule-groups", "fire", "--start", "2026-08-01", "--end", "2026-08-31", "--accounts",
			out.account, out.group)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Nil(s.splitNotes(fresh, out.transaction), "a transaction outside the range must not change")
	})

	s.Run("fire of an unknown id is not found", func() {
		s.requireNotFound(s.run(fresh, "rule-groups", "fire", unknownID))
	})
}

func (s *RuleGroupsSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help rule-groups lists the verbs of the group", func() {
		res := s.run(shared, "help", "rule-groups")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{"delete", "fire", "get", "list", "list-rule", "store", "test", "update"} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("help rule-groups test lists the path argument and every flag", func() {
		s.requireOperationHelp(s.run(shared, "help", "rule-groups", "test"), operationHelp{
			usage: "Usage: ff3 [global flags] rule-groups test [flags] <id>",
			args:  []string{"<id>"},
			flags: []helpFlag{
				{entry: "--limit integer"},
				{entry: "--page integer"},
				{entry: "--start string"},
				{entry: "--end string"},
				{entry: "--search-limit integer", key: "search_limit"},
				{entry: "--triggered-limit integer", key: "triggered_limit"},
				accountsFlag(),
				batchFlag(),
			},
		})
	})

	s.Run("help rule-groups fire lists the path argument and the range flags", func() {
		s.requireOperationHelp(s.run(shared, "help", "rule-groups", "fire"), operationHelp{
			usage: "Usage: ff3 [global flags] rule-groups fire [flags] <id>",
			args:  []string{"<id>"},
			flags: []helpFlag{
				{entry: "--start string"},
				{entry: "--end string"},
				accountsFlag(),
				batchFlag(),
			},
		})
	})

	s.Run("help rule-groups store lists the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "rule-groups", "store"), operationHelp{
			usage: "Usage: ff3 [global flags] rule-groups store [flags] [input...]",
			flags: []helpFlag{batchFlag()},
			body:  []string{"active", "description", "order", "title"},
		})
	})

	s.Run("help rule-groups update lists the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "rule-groups", "update"), operationHelp{
			usage: "Usage: ff3 [global flags] rule-groups update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body:  ruleGroupUpdateFields(),
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "rule-groups", "frob"),
			`error: usage error: unknown command "rule-groups frob", see 'ff3 help rule-groups'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "rule-groups"),
			"error: usage error: no command given, see 'ff3 help rule-groups'")
	})

	s.Run("a flag after the id is an unexpected argument with a hint at the order", func() {
		id := s.storeRuleGroup(shared)

		s.requireUsage(s.run(shared, "rule-groups", "list-rule", id, "--limit", "1"),
			`error: usage error: rule-groups list-rule: unexpected argument "--limit"; flags go before arguments, `+
				`see 'ff3 help rule-groups list-rule'`)
	})
}
