//go:build e2e

package e2e_test

import (
	"strings"
)

// ruleUpdateFields returns the body fields of `rules update`, the properties of RuleUpdate in the spec, sorted by
// name as the operation help prints them.
func ruleUpdateFields() []string {
	return []string{
		"actions", "active", "description", "order", "rule_group_id", "stop_processing", "strict", "title", "trigger",
		"triggers",
	}
}

// The values of enums in the body of a rule, sorted by name as the CLI prints them.
const (
	// ruleMoments are the values of the field trigger, which says when the rule runs.
	ruleMoments = "manual-activation, store-journal, update-journal"
	// ruleActionTypes are the types of the items of actions.
	ruleActionTypes = "add_tag, append_description, append_notes, clear_budget, clear_category, clear_notes, " +
		"convert_deposit, convert_transfer, convert_withdrawal, delete_transaction, link_to_bill, prepend_description, " +
		"prepend_notes, remove_all_tags, remove_tag, set_budget, set_category, set_description, " +
		"set_destination_account, set_notes, set_source_account, user_action"
	// ruleTriggerTypes are the types of the items of triggers.
	ruleTriggerTypes = "amount_exactly, amount_less, amount_more, any_notes, budget_is, category_is, currency_is, " +
		"description_contains, description_ends, description_is, description_starts, destination_account_is, " +
		"from_account_contains, from_account_ends, from_account_is, from_account_starts, has_any_budget, " +
		"has_any_category, has_any_tag, has_attachments, has_no_budget, has_no_category, has_no_tag, no_notes, " +
		"notes_are, notes_contains, notes_end, notes_starts, source_account_is, source_account_starts, tag_is, " +
		"to_account_contains, to_account_ends, to_account_is, to_account_starts, transaction_type"
)

// RulesSuite covers the rules group. Rules belong to the owner, whom all suites share, so every test works on rules it
// created itself, in rule groups it created itself, whose triggers match only journals with a unique marker in the
// description on the test's own accounts. `rules fire` changes journals and runs on a fresh instance
// (docs/development.md, "Writing end-to-end tests").
type RulesSuite struct {
	groupSuite
}

// ruleAttributes returns the attributes of the rule id on f, read through the API, or nil if it does not exist.
func (s *RulesSuite) ruleAttributes(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/rules/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// ruleTitles returns the titles of all rules on f, read through the API.
func (s *RulesSuite) ruleTitles(f *firefly) []string {
	s.T().Helper()

	rules := s.apiAll(f, "/v1/rules", nil)
	titles := make([]string, 0, len(rules))
	for _, item := range rules {
		titles = append(titles, s.str(item, "attributes", "title"))
	}

	return titles
}

// cliRule returns the body of [rule] titled title in a new own rule group on f, run on store-journal, for the CLI.
func (s *RulesSuite) cliRule(f *firefly, title string) map[string]any {
	s.T().Helper()

	group := s.storeRuleGroup(f)

	return rule(title, group, "store-journal", randomSuffix(), "e2e notes")
}

// first returns the first item of the array key of the body, a body built by [rule], to change its fields.
func (s *RulesSuite) first(body map[string]any, key string) map[string]any {
	s.T().Helper()

	items, ok := body[key].([]any)
	s.Require().True(ok, "no %s in %v", key, body)
	item, ok := items[0].(map[string]any)
	s.Require().True(ok, "%s[0] is not an object: %v", key, items[0])

	return item
}

// negatedRule returns the body of [RulesSuite.cliRule] with a first trigger that is negated and a second one that is
// not. A negated trigger matches almost every journal, so the rule is inactive: an active one would change the
// journals of other tests.
func (s *RulesSuite) negatedRule(f *firefly, title string) map[string]any {
	s.T().Helper()

	body := s.cliRule(f, title)
	body["active"] = false
	s.first(body, "triggers")["prohibited"] = true
	triggers, ok := body["triggers"].([]any)
	s.Require().True(ok)
	body["triggers"] = append(triggers, map[string]any{"type": "amount_more", "value": "5"})

	return body
}

// negations returns for every trigger of the rule id on f, read through the API, whether it is negated, by the type
// and value of the trigger.
func (s *RulesSuite) negations(f *firefly, id string) map[string]any {
	s.T().Helper()

	negations := map[string]any{}
	for _, trigger := range s.items(s.ruleAttributes(f, id), "triggers") {
		negations[s.str(trigger, "type")+" "+s.str(trigger, "value")] = s.field(trigger, "prohibited")
	}

	return negations
}

// ruleMatch is a rule of the test and the own transaction that it matches.
type ruleMatch struct {
	// rule is the rule id.
	rule string
	// account is the id of the asset account of the transaction.
	account string
	// transaction is the id of the transaction group.
	transaction string
	// other and elsewhere are the account and the id of a second transaction on the same day that the rule matches too.
	other, elsewhere string
	// notes are the notes that the rule's action sets.
	notes string
}

// matched stores a rule in a new own rule group on f and a withdrawal on date (YYYY-MM-DD) from a new own asset
// account whose description the rule matches, and a second one like it from another own asset account.
func (s *RulesSuite) matched(f *firefly, date string) ruleMatch {
	s.T().Helper()

	marker := randomSuffix()
	group := s.storeRuleGroup(f)
	match := ruleMatch{account: s.storeAccount(f), other: s.storeAccount(f), notes: "e2e fired " + marker}
	match.rule = s.storeRule(f, group, marker, match.notes)
	match.transaction, _ = s.storeTransaction(f, withdrawal(match.account, "e2e rule match "+marker, date, "1"))
	match.elsewhere, _ = s.storeTransaction(f, withdrawal(match.other, "e2e rule match "+marker, date, "1"))

	return match
}

func (s *RulesSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		title := newRuleTitle()
		body := s.cliRule(shared, title)

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "rules", "store"))

		s.Equal("rules", s.str(stored, "data", "type"))
		s.Equal(title, s.str(stored, "data", "attributes", "title"))
		s.Equal(body["rule_group_id"], s.str(stored, "data", "attributes", "rule_group_id"))
		s.Equal("store-journal", s.str(stored, "data", "attributes", "trigger"))
		triggers := s.items(stored, "data", "attributes", "triggers")
		values := make([]string, 0, len(triggers))
		for _, trigger := range triggers {
			values = append(values, s.str(trigger, "value"))
		}
		s.Contains(values, s.first(body, "triggers")["value"])
		s.Equal(title, s.str(s.ruleAttributes(shared, s.str(stored, "data", "id")), "title"), "the rule must exist")
	})

	s.Run("store takes a negated trigger", func() {
		body := s.negatedRule(shared, newRuleTitle())
		marker := s.str(s.first(body, "triggers"), "value")

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "rules", "store"))

		s.Equal(map[string]any{"description_contains " + marker: true, "amount_more 5": false},
			s.negations(shared, s.str(stored, "data", "id")))
	})

	s.Run("store leaves out rule_group_id, which the spec requires, if rule_group_title is given", func() {
		title := newRuleTitle()
		body := s.cliRule(shared, title)
		group := body["rule_group_id"]
		id, ok := group.(string)
		s.Require().True(ok)
		body["rule_group_title"] = s.str(s.apiData(shared, "/v1/rule-groups/"+id), "attributes", "title")
		delete(body, "rule_group_id")

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "rules", "store"))

		s.Equal(group, s.str(s.ruleAttributes(shared, s.str(stored, "data", "id")), "rule_group_id"))
	})

	// The rule is inactive, because its trigger matches the journals of other tests.
	s.Run("store leaves out the value of a trigger, which the spec requires, if its type needs none", func() {
		body := s.cliRule(shared, newRuleTitle())
		body["active"] = false
		body["triggers"] = []any{map[string]any{"type": "has_no_category"}}

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "rules", "store"))

		triggers := s.items(s.ruleAttributes(shared, s.str(stored, "data", "id")), "triggers")
		s.Require().Len(triggers, 1)
		s.Equal("has_no_category", s.str(triggers[0], "type"))
	})

	s.Run("store rejects an unknown nested body field with exit code 2 and sends nothing", func() {
		title := newRuleTitle()
		body := s.cliRule(shared, title)
		s.first(body, "triggers")["bogus"] = true

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "rules", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: triggers[0].bogus")
		s.NotContains(s.ruleTitles(shared), title, "the rule must not exist")
	})

	s.Run("store rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		title := newRuleTitle()
		body := s.cliRule(shared, title)
		body["active"] = "yes"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "rules", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: active: expected boolean, got string")
		s.NotContains(s.ruleTitles(shared), title, "the rule must not exist")
	})

	s.Run("store rejects a trigger outside the enum with exit code 2 and sends nothing", func() {
		title := newRuleTitle()
		body := s.cliRule(shared, title)
		body["trigger"] = "bogus"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "rules", "store")

		s.requireUsage(res, `error: usage error: -: invalid request: trigger: invalid value "bogus", expected one of `+
			ruleMoments)
		s.NotContains(s.ruleTitles(shared), title, "the rule must not exist")
	})

	s.Run("store rejects a nested action type outside the enum with exit code 2 and sends nothing", func() {
		title := newRuleTitle()
		body := s.cliRule(shared, title)
		s.first(body, "actions")["type"] = "bogus"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "rules", "store")

		s.requireUsage(res, `error: usage error: -: invalid request: actions[0].type: invalid value "bogus", `+
			"expected one of "+ruleActionTypes)
		s.NotContains(s.ruleTitles(shared), title, "the rule must not exist")
	})

	s.Run("a rule in an unknown rule group is rejected with the field message", func() {
		body := s.cliRule(shared, newRuleTitle())
		body["rule_group_id"] = unknownID

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "rules", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The value of rule group id is unknown\.\n`+
			`  rule_group_id: The value of rule group id is unknown\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		titles := []string{newRuleTitle(), newRuleTitle(), newRuleTitle()}
		var stdin strings.Builder
		for i, title := range titles {
			body := s.cliRule(shared, title)
			if i == 1 {
				body["bogus"] = 1
			}
			stdin.WriteString(`{"body":` + s.jsonBody(body) + "}\n")
		}

		res := s.runWith(shared, cliInput{stdin: stdin.String()}, "rules", "store", "--batch")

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
		stored := s.ruleTitles(shared)
		s.Contains(stored, titles[0])
		s.NotContains(stored, titles[1], "the rule of the invalid line must not exist")
		s.Contains(stored, titles[2])
	})
}

func (s *RulesSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the rule by id", func() {
		group := s.storeRuleGroup(shared)
		id := s.storeRule(shared, group, randomSuffix(), "e2e notes")

		got := s.requireJSON(s.run(shared, "rules", "get", id))

		s.Equal("rules", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(group, s.str(got, "data", "attributes", "rule_group_id"))
		s.Equal("update-journal", s.str(got, "data", "attributes", "trigger"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "rules", "get", unknownID))
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "rules", "get"),
			"error: usage error: rules get: missing argument <id>, see 'ff3 help rules get'")
	})
}

func (s *RulesSuite) TestList() {
	shared := s.env.shared
	group := s.storeRuleGroup(shared)
	id := s.storeRule(shared, group, randomSuffix(), "e2e notes")

	s.Run("list contains the own rule", func() {
		s.Contains(s.ids(s.allPages(shared, "rules", "list")), id)
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.storeRule(shared, group, randomSuffix(), "e2e notes")
		}

		s.requireSecondPage(shared, "rules")
	})

	s.Run("a page that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "rules", "list", "--page", "one"),
			`error: usage error: rules list: --page: invalid value "one", expected integer`)
	})
}

func (s *RulesSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		group := s.storeRuleGroup(shared)
		id := s.storeRule(shared, group, randomSuffix(), "e2e notes")
		title := newRuleTitle()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"title":"` + title + `","active":false}`},
			"rules", "update", id))

		s.Equal(title, s.str(updated, "data", "attributes", "title"))
		s.Equal(title, s.str(s.ruleAttributes(shared, id), "title"))
		s.Equal(false, s.field(s.ruleAttributes(shared, id), "active"))
	})

	// The spec lacks the field on update, and the server negates only the triggers that carry it.
	s.Run("update takes a negated trigger", func() {
		id := s.str(s.apiStore(shared, "/v1/rules", s.jsonBody(s.negatedRule(shared, newRuleTitle()))), "id")
		body := `{"triggers":[{"type":"description_contains","value":"e2e new","prohibited":true},` +
			`{"type":"amount_more","value":"7","prohibited":false}]}`

		res := s.runWith(shared, cliInput{stdin: body}, "rules", "update", id)

		s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
		s.Equal(map[string]any{"description_contains e2e new": true, "amount_more 7": false}, s.negations(shared, id))
	})

	s.Run("update of the title keeps the triggers and their negation", func() {
		id := s.str(s.apiStore(shared, "/v1/rules", s.jsonBody(s.negatedRule(shared, newRuleTitle()))), "id")
		before, title := s.negations(shared, id), newRuleTitle()

		res := s.runWith(shared, cliInput{stdin: `{"title":"` + title + `"}`}, "rules", "update", id)

		s.Equal(title, s.str(s.requireJSON(res), "data", "attributes", "title"))
		s.Require().Len(before, 2)
		s.Equal(before, s.negations(shared, id))
	})

	s.Run("update rejects a trigger outside the enum with exit code 2 and sends nothing", func() {
		group := s.storeRuleGroup(shared)
		id := s.storeRule(shared, group, randomSuffix(), "e2e notes")

		res := s.runWith(shared, cliInput{stdin: `{"trigger":"sometimes"}`}, "rules", "update", id)

		s.requireUsage(res, `error: usage error: -: invalid request: trigger: invalid value "sometimes", `+
			"expected one of "+ruleMoments)
		s.Equal("update-journal", s.str(s.ruleAttributes(shared, id), "trigger"), "the rule must be unchanged")
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		group := s.storeRuleGroup(shared)
		id := s.storeRule(shared, group, randomSuffix(), "e2e notes")
		got := s.requireJSON(s.run(shared, "rules", "get", id))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		title := s.str(attributes, "title")
		attributes["title"] = newRuleTitle()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "rules", "update", id)

		s.requireFailure(res, 2, `(?m)^error: usage error: -: invalid request: unknown fields: .*\bcreated_at\b`)
		s.Equal(title, s.str(s.ruleAttributes(shared, id), "title"), "the rule must be unchanged")

		// jq '.data.attributes | {title, description, rule_group_id, order, trigger, active, strict,
		// stop_processing} | del(..|nulls)'; the triggers and actions stay as they are.
		stripped := s.withoutNulls(attributes, []string{
			"title", "description", "rule_group_id", "order", "trigger", "active", "strict", "stop_processing",
		})
		res = s.runWith(shared, cliInput{stdin: s.jsonBody(stripped)}, "rules", "update", id)

		s.Equal(attributes["title"], s.str(s.requireJSON(res), "data", "attributes", "title"))
		s.Equal(attributes["title"], s.str(s.ruleAttributes(shared, id), "title"))
	})

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"title":"` + newRuleTitle() + `"}`}, "rules", "update", unknownID)

		s.requireNotFound(res)
	})
}

// TestInvalidIDs covers a rule group ID that is no whole number. Firefly III cuts it to a number.
func (s *RulesSuite) TestInvalidIDs() {
	shared := s.env.shared

	for _, test := range []struct{ name, prefix, suffix string }{
		{"with a sign", "+", ""}, {"with a space", " ", ""}, {"with text behind the number", "", "abc"},
	} {
		s.Run("store refuses a rule group ID "+test.name+" and sends nothing", func() {
			title := newRuleTitle()
			value := test.prefix + s.storeRuleGroup(shared) + test.suffix
			body := s.jsonBody(rule(title, value, "store-journal", randomSuffix(), "e2e notes"))

			res := s.runWith(shared, cliInput{stdin: body}, "rules", "store")

			s.requireInvalidID(res, "rule_group_id", value)
			s.NotContains(s.ruleTitles(shared), title, "the rule must not exist")
		})

		s.Run("update refuses a rule group ID "+test.name+" and changes nothing", func() {
			id := s.storeRule(shared, s.storeRuleGroup(shared), randomSuffix(), "e2e notes")
			before := s.ruleAttributes(shared, id)
			value := test.prefix + s.storeRuleGroup(shared) + test.suffix

			res := s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]any{"rule_group_id": value})}, "rules", "update",
				id)

			s.requireInvalidID(res, "rule_group_id", value)
			s.Equal(before, s.ruleAttributes(shared, id), "the rule must be unchanged")
		})
	}

	s.Run("update takes a rule group ID with leading zeros", func() {
		id := s.storeRule(shared, s.storeRuleGroup(shared), randomSuffix(), "e2e notes")
		group := s.storeRuleGroup(shared)

		s.requireJSON(s.runWith(shared, cliInput{stdin: `{"rule_group_id":"0` + group + `"}`}, "rules", "update", id))

		s.Equal(group, s.str(s.ruleAttributes(shared, id), "rule_group_id"))
	})
}

func (s *RulesSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own rule and prints nothing", func() {
		group := s.storeRuleGroup(shared)
		id := s.storeRule(shared, group, randomSuffix(), "e2e notes")

		res := s.run(shared, "rules", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.ruleAttributes(shared, id), "the rule must be deleted")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "rules", "delete", unknownID))
	})
}

// TestTest only reads: `rules test` lists the journals a rule would change, without changing them.
func (s *RulesSuite) TestTest() {
	shared := s.env.shared
	match := s.matched(shared, "2026-07-14")

	s.Run("test lists only the transaction of the account that the rule matches in the range", func() {
		list := s.requireJSON(s.run(shared, "rules", "test", "--start", "2026-07-01", "--end", "2026-07-31",
			"--accounts", match.account, match.rule))

		s.Equal([]string{match.transaction}, s.ids(s.items(list, "data")))
		s.Nil(s.splitNotes(shared, match.transaction), "test must not change the transaction")
	})

	s.Run("test with two accounts lists the transactions of both", func() {
		list := s.requireJSON(s.run(shared, "rules", "test", "--start", "2026-07-01", "--end", "2026-07-31",
			"--accounts", match.account, "--accounts", match.other, match.rule))

		s.ElementsMatch([]string{match.transaction, match.elsewhere}, s.ids(s.items(list, "data")))
	})

	s.Run("test of another range does not list the own transaction", func() {
		list := s.requireJSON(s.run(shared, "rules", "test", "--start", "2026-08-01", "--end", "2026-08-31",
			"--accounts", match.account, match.rule))

		s.NotContains(s.ids(s.items(list, "data")), match.transaction)
	})

	s.Run("an account that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "rules", "test", "--accounts", "mine", match.rule),
			`error: usage error: rules test: --accounts: invalid value "mine", expected integer`)
	})

	s.Run("test of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "rules", "test", "--start", "2026-07-01", "--end", "2026-07-31", unknownID))
	})
}

// TestFire uses a fresh instance, because firing a rule changes journals (docs/development.md, "Writing end-to-end
// tests").
func (s *RulesSuite) TestFire() {
	fresh := s.env.fresh(s.T())

	s.Run("fire applies the own rule to the transaction of the account in the range only and prints nothing", func() {
		match := s.matched(fresh, "2026-07-14")
		out := s.matched(fresh, "2026-07-14")

		res := s.run(fresh, "rules", "fire", "--start", "2026-07-01", "--end", "2026-07-31", "--accounts",
			match.account, match.rule)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Equal(match.notes, s.splitNotes(fresh, match.transaction), "the rule must set the notes")
		s.Nil(s.splitNotes(fresh, match.elsewhere), "a transaction of another account must not change")

		res = s.run(fresh, "rules", "fire", "--start", "2026-08-01", "--end", "2026-08-31", "--accounts", out.account,
			out.rule)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Nil(s.splitNotes(fresh, out.transaction), "a transaction outside the range must not change")
	})

	s.Run("fire --dry-run prints the flags with their API names, a repeatable one as an array, and fires nothing", func() {
		match := s.matched(fresh, "2026-07-13")

		s.requirePlanned(s.run(fresh, "rules", "fire", dryRun, "--start", "2026-07-01", "--end", "2026-07-31",
			"--accounts", match.account, "--accounts", match.other, match.rule),
			`{"command":"rules fire","result":"planned","path":{"id":"`+match.rule+`"},"query":{"accounts[]":["`+
				match.account+`","`+match.other+`"],"end":"2026-07-31","start":"2026-07-01"}}`)
		s.Nil(s.splitNotes(fresh, match.transaction), "the rule must not run")
		s.Nil(s.splitNotes(fresh, match.elsewhere), "the rule must not run")
	})

	s.Run("fire --dry-run prints a repeatable flag given once as an array", func() {
		s.requirePlanned(s.run(fresh, "rules", "fire", dryRun, "--accounts", "1", "2"),
			`{"command":"rules fire","result":"planned","path":{"id":"2"},"query":{"accounts[]":["1"]}}`)
	})

	// Without the check, an empty filter would be no filter: the rule would change the transactions of every account or
	// of every day.
	s.Run("fire --batch reports an empty filter as an invalid line, fires nothing for it and goes on", func() {
		allAccounts, allDays := s.matched(fresh, "2026-07-15"), s.matched(fresh, "2026-07-15")
		first, last := s.matched(fresh, "2026-07-15"), s.matched(fresh, "2026-07-15")
		envelope := func(rule, start, accounts string) string {
			return `{"path":{"id":"` + rule + `"},"query":{"start":"` + start + `","end":"2026-07-31","accounts[]":[` +
				accounts + `]}}` + "\n"
		}
		stdin := envelope(first.rule, "2026-07-01", first.account) + envelope(allAccounts.rule, "2026-07-01", "") +
			envelope(allDays.rule, "", allDays.account) + envelope(last.rule, "2026-07-01", last.account)

		res := s.runWith(fresh, cliInput{stdin: stdin}, "rules", "fire", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 4, res.stdout)
		for i, want := range map[int]string{
			1: "query accounts[]: empty list; leave the key out to send no filter",
			2: "query start: empty value; leave it out to send no filter",
		} {
			s.Equal("invalid", lines[i].Result)
			s.Equal("invalid-request", lines[i].Kind)
			s.Equal(want, lines[i].Error)
		}
		for _, match := range []ruleMatch{allAccounts, allDays} {
			s.Nil(s.splitNotes(fresh, match.transaction), "an invalid line must not be sent")
			s.Nil(s.splitNotes(fresh, match.elsewhere), "an invalid line must not be sent")
		}
		for i, match := range map[int]ruleMatch{0: first, 3: last} {
			s.Equal("ok", lines[i].Result)
			s.Equal("empty", lines[i].Kind)
			s.Equal(match.notes, s.splitNotes(fresh, match.transaction), "a valid line must be sent")
		}
	})

	s.Run("fire of an unknown id is not found", func() {
		s.requireNotFound(s.run(fresh, "rules", "fire", unknownID))
	})
}

func (s *RulesSuite) TestValidateActionExpression() {
	shared := s.env.shared

	s.Run("validate-action-expression prints the verdict on the expression", func() {
		res := s.run(shared, "rules", "validate-action-expression", "--expression", "{{ description | upper }}")

		s.Equal(true, s.field(s.requireJSON(res), "valid"))
	})

	s.Run("validate-action-expression without --expression is a usage error", func() {
		s.requireUsage(s.run(shared, "rules", "validate-action-expression"),
			"error: usage error: rules validate-action-expression: missing flag --expression, "+
				"see 'ff3 help rules validate-action-expression'")
	})

	s.Run("validate-action-expression takes no positional argument", func() {
		s.requireUsage(s.run(shared, "rules", "validate-action-expression", "--expression", "x", "y"),
			`error: usage error: rules validate-action-expression: unexpected argument "y", `+
				`see 'ff3 help rules validate-action-expression'`)
	})
}

func (s *RulesSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help rules lists the verbs of the group", func() {
		res := s.run(shared, "help", "rules")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{
			"delete", "fire", "get", "list", "store", "test", "update", "validate-action-expression",
		} {
			s.Contains(res.stdout, verb)
		}
	})

	rangeFlags := []helpFlag{
		{entry: "--start string"}, {entry: "--end string"}, accountsFlag(), batchFlag(),
	}

	s.Run("help rules test lists the path argument and the range flags", func() {
		s.requireOperationHelp(s.run(shared, "help", "rules", "test"), operationHelp{
			usage: "Usage: ff3 [global flags] rules test [flags] <id>",
			args:  []string{"<id>"},
			flags: rangeFlags,
		})
	})

	s.Run("help rules fire lists the path argument and the range flags", func() {
		s.requireOperationHelp(s.run(shared, "help", "rules", "fire"), operationHelp{
			usage:   "Usage: ff3 [global flags] rules fire [flags] <id>",
			args:    []string{"<id>"},
			flags:   rangeFlags,
			changes: true,
		})
	})

	s.Run("help rules validate-action-expression lists the required expression flag", func() {
		s.requireOperationHelp(s.run(shared, "help", "rules", "validate-action-expression"), operationHelp{
			usage: "Usage: ff3 [global flags] rules validate-action-expression [flags]",
			flags: []helpFlag{{entry: "--expression string", required: true}, batchFlag()},
		})
	})

	s.Run("help rules store lists the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "rules", "store"), operationHelp{
			usage: "Usage: ff3 [global flags] rules store [flags] [input...]",
			flags: []helpFlag{batchFlag()},
			body: []string{
				"actions", "active", "description", "order", "rule_group_id", "rule_group_title", "stop_processing",
				"strict", "title", "trigger", "triggers",
			},
		})
	})

	s.Run("help rules update lists the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "rules", "update"), operationHelp{
			usage: "Usage: ff3 [global flags] rules update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body:  ruleUpdateFields(),
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "rules", "frob"),
			`error: usage error: unknown command "rules frob", see 'ff3 help rules'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "rules"), "error: usage error: no command given, see 'ff3 help rules'")
	})
}
