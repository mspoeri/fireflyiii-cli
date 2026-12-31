//go:build e2e

package e2e_test

import "net/http"

// RulesSuite covers the rules group. Rules belong to the owner, whom all suites share, so every test works on rules it
// created itself, in rule groups it created itself, whose triggers match only journals with a unique marker in the
// description on the test's own accounts. `rules fire` changes journals and runs on a fresh instance
// (docs/development.md, "Writing contract tests").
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

// storeRuleMatch stores a rule in a new own rule group on f and a withdrawal on date (YYYY-MM-DD) from a new own asset
// account whose description the rule matches, and a second one like it from another own asset account.
func (s *groupSuite) storeRuleMatch(f *firefly, date string) ruleMatch {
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

	s.Run("a rule in an unknown rule group is rejected with the field message", func() {
		body := s.cliRule(shared, newRuleTitle())
		body["rule_group_id"] = unknownID

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "rules", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The value of rule group id is unknown\.\n`+
			`  rule_group_id: The value of rule group id is unknown\.$`)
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
}

// TestMissingValues backs valuelessAction and valuelessTrigger in ff3, which refuse these bodies, so they go through
// the API. The rules are inactive, because some of them match the journals of other tests.
func (s *RulesSuite) TestMissingValues() {
	shared := s.env.shared
	const noValue = `Undefined array key "value"`
	inactive := func() map[string]any {
		body := s.cliRule(shared, newRuleTitle())
		body["active"] = false

		return body
	}
	id := s.str(s.apiStore(shared, "/v1/rules", s.jsonBody(inactive())), "id")

	// The server refuses the types that need a value, such as set_category, with a message.
	for _, kind := range []string{
		"clear_budget", "clear_category", "clear_notes", "convert_deposit", "convert_withdrawal", "delete_transaction",
		"remove_all_tags",
	} {
		s.Run("an action "+kind+" without value is a server error on 6.7.25, and an empty one or null is stored", func() {
			body := inactive()
			body["actions"] = []any{map[string]any{"type": kind}}
			change := s.jsonBody(map[string]any{"actions": body["actions"]})

			status, res := s.api(shared, http.MethodPost, "/v1/rules", s.jsonBody(body))
			s.Equal(http.StatusInternalServerError, status, "%v", res)
			s.Contains(s.str(res, "message"), noValue)
			status, res = s.api(shared, http.MethodPut, "/v1/rules/"+id, change)
			s.Equal(http.StatusInternalServerError, status, "%v", res)
			s.Contains(s.str(res, "message"), noValue)

			for _, value := range []any{"", nil} {
				body["title"], s.first(body, "actions")["value"] = newRuleTitle(), value
				change = s.jsonBody(map[string]any{"actions": body["actions"]})
				s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "rules", "store"))
				s.requireJSON(s.runWith(shared, cliInput{stdin: change}, "rules", "update", id))
				s.Equal(kind, s.str(s.items(s.ruleAttributes(shared, id), "actions")[0], "type"))
			}
		})
	}

	s.Run("an action set_category without value is rejected with the field message", func() {
		body := inactive()
		body["actions"] = []any{map[string]any{"type": "set_category"}}

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "rules", "store")

		s.requireFailure(res, 1, `(?m)^  actions\.0\.value: The actions\.0\.value field is required when `)
	})

	for _, kind := range []string{"has_no_category", "description_contains", "reconciled"} {
		s.Run("an update with a trigger "+kind+" without value is a server error on 6.7.25", func() {
			status, res := s.api(shared, http.MethodPut, "/v1/rules/"+id, `{"triggers":[{"type":"`+kind+`"}]}`)

			s.Equal(http.StatusInternalServerError, status, "%v", res)
			s.Contains(s.str(res, "message"), noValue)
		})
	}

	s.Run("update takes a trigger that needs no value with true", func() {
		s.requireJSON(s.runWith(shared, cliInput{stdin: `{"triggers":[{"type":"has_no_category","value":"true"}]}`},
			"rules", "update", id))

		triggers := s.items(s.ruleAttributes(shared, id), "triggers")
		s.Require().Len(triggers, 1)
		s.Equal("has_no_category", s.str(triggers[0], "type"))
	})
}

// TestInvalidIDs covers the limits of a check of ff3: it refuses a rule group ID that is no whole number, but leading
// zeros must pass.
func (s *RulesSuite) TestInvalidIDs() {
	shared := s.env.shared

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
}

// TestTest only reads: `rules test` lists the journals a rule would change, without changing them.
func (s *RulesSuite) TestTest() {
	shared := s.env.shared
	match := s.storeRuleMatch(shared, "2026-07-14")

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
}

// TestFire changes transactions. The rule matches only those of the test, see [groupSuite.storeRuleMatch].
func (s *RulesSuite) TestFire() {
	shared := s.env.shared

	s.Run("fire applies the rule to the transaction of the account in the range only, printing nothing", func() {
		match := s.storeRuleMatch(shared, "2026-07-15")
		fire := func(start, end string) {
			res := s.run(shared, "rules", "fire", "--start", start, "--end", end, "--accounts", match.account, match.rule)
			s.Require().Zero(res.exitCode, res.stderr)
			s.Empty(res.stdout)
		}

		fire("2026-08-01", "2026-08-31")
		s.Nil(s.splitNotes(shared, match.transaction), "a transaction outside the range must not change")

		fire("2026-07-01", "2026-07-31")
		s.Equal(match.notes, s.splitNotes(shared, match.transaction), "the rule must set the notes")
		s.Nil(s.splitNotes(shared, match.elsewhere), "a transaction of another account must not change")
	})
}

func (s *RulesSuite) TestValidateActionExpression() {
	shared := s.env.shared

	s.Run("validate-action-expression is refused, because the server calls every expression valid", func() {
		res := s.run(shared, "rules", "validate-action-expression", "--expression", "{{ description | upper }}")

		s.requireFailure(res, 2, `(?m)^error: usage error: rules validate-action-expression: invalid request: `)
	})
}
