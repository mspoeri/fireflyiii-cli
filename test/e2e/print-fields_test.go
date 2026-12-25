//go:build e2e

package e2e_test

import (
	"fmt"
	"maps"
	"strconv"
	"strings"
)

const (
	printFields = "--print-fields"

	// jqKeep defines the functions of the jq programs of [PrintFieldsSuite.rewrite], as docs/scripting.md, "Change a
	// list inside an entry", has them: keep drops every field that the shape $s lacks, at every level, and clean drops
	// nulls and empty strings, which 6.7.23 rejects in several fields.
	jqKeep = `def keep($s):
  if ($s | type) == "object" and type == "object" then
    with_entries(select(.key as $k | $s | has($k)) | .key as $k | .value |= keep($s[$k]))
  elif ($s | type) == "array" and type == "array" then map(keep($s[0]))
  else . end;
def clean: del(..|nulls) | del(.. | select(. == ""));
`
	// jqBody is the start of the programs that send the whole object back.
	jqBody = `.data.attributes | keep($s) | clean | `
)

// PrintFieldsSuite covers `--print-fields`, the flag of every operation with a JSON body, and the pipelines
// `get | jq | update` that it is made for. It needs jq on the machine that runs the tests and fails without it: the
// pipelines are the promise to the users, and only the real jq shows that they work. Every test works on objects it
// created itself.
type PrintFieldsSuite struct {
	groupSuite
}

// shape returns the output of `ff3 <group> update --print-fields`. The CLI gets neither URL nor token.
func (s *PrintFieldsSuite) shape(group string) string {
	s.T().Helper()

	res := runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{}, group, "update", printFields)
	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)

	return res.stdout
}

// rewrite runs the pipeline `ff3 <group> get <id> | jq <program> | ff3 <group> update <id>` on the shared
// instance, with the shape of the update as $s and the functions of [jqKeep], and requires that the update succeeds.
func (s *PrintFieldsSuite) rewrite(group, id, program string) {
	s.T().Helper()

	got := s.run(s.env.shared, group, "get", id)
	s.Require().Zero(got.exitCode, "exit code of get; stderr:\n%s", got.stderr)
	body, err := execute(s.T().Context(), dockerTimeout, got.stdout, "jq", "--argjson", "s", s.shape(group),
		jqKeep+program)
	s.Require().NoError(err, "the e2e tests need jq, see docs/development.md")
	s.Require().Zero(body.exitCode, "exit code of jq; stderr:\n%s", body.stderr)
	updated := s.runWith(s.env.shared, cliInput{stdin: body.stdout}, group, "update", id)
	s.Require().Zero(updated.exitCode, "exit code of update with the body %s; stderr:\n%s", body.stdout, updated.stderr)
}

// attributes returns the attributes of the object id of the group on the shared instance, read through the API,
// without the two times that differ between two reads: of the last change, and the balance date of an account, which
// is the time of the read.
func (s *PrintFieldsSuite) attributes(group, id string) map[string]any {
	s.T().Helper()

	attributes, ok := s.field(s.apiData(s.env.shared, "/v1/"+group+"/"+id), "attributes").(map[string]any)
	s.Require().True(ok, "%s %s has no attributes", group, id)
	delete(attributes, "updated_at")
	delete(attributes, "current_balance_date")

	return attributes
}

// ruleList returns the triggers or actions of a rule, the list key of its attributes, in their order and without what
// the server renews when an update replaces the list: the ids and times. The number in the field order is left out too,
// because 6.7.23 can renumber the triggers, but not reorder them, also when an update does not send them.
func (s *PrintFieldsSuite) ruleList(attributes map[string]any, key string) []any {
	s.T().Helper()

	list := s.items(attributes, key)
	for _, item := range list {
		fields, ok := item.(map[string]any)
		s.Require().True(ok, "%s: not an object: %v", key, item)
		for _, field := range []string{"id", "created_at", "updated_at", "order"} {
			delete(fields, field)
		}
	}

	return list
}

// byKey returns the objects of items by the string value of their field key.
func (s *PrintFieldsSuite) byKey(items []any, key string) map[string]any {
	s.T().Helper()

	objects := map[string]any{}
	for _, item := range items {
		objects[s.str(item, key)] = item
	}
	s.Require().Len(objects, len(items), "%s must be unique: %v", key, items)

	return objects
}

// storeSplits stores a transaction with three splits, each with a category of its own, from a new own account on the
// shared instance. It returns the id of the transaction, its splits by their journal id, and the journal id of the
// second split.
func (s *PrintFieldsSuite) storeSplits() (string, map[string]any, string) {
	s.T().Helper()

	account := s.storeAccount(s.env.shared)
	splits := make([]any, 0, 3)
	for i := range 3 {
		splits = append(splits, map[string]any{
			"type": "withdrawal", "date": "2026-05-04", "amount": strconv.Itoa(i + 1), "source_id": account,
			"description": fmt.Sprintf("e2e split %d", i+1), "destination_name": "e2e shop " + randomSuffix(),
			"category_name": "e2e category " + randomSuffix(), "notes": "e2e notes",
			"tags": []string{"e2e " + randomSuffix()},
		})
	}
	id, _ := s.storeTransaction(s.env.shared, map[string]any{"group_title": "e2e splits", "transactions": splits})
	stored := s.byKey(s.items(s.attributes("transactions", id), "transactions"), "transaction_journal_id")
	s.Require().Len(stored, 3)
	var journal string
	for key, split := range stored {
		if s.str(split, "description") == "e2e split 2" {
			journal = key
		}
	}
	s.Require().NotEmpty(journal, "no split 2 in %v", stored)

	return id, stored, journal
}

func (s *PrintFieldsSuite) TestShape() {
	const (
		ruleAction  = `{"active":true,"order":true,"stop_processing":true,"type":true,"value":true}`
		ruleTrigger = `{"active":true,"order":true,"prohibited":true,"stop_processing":true,"type":true,"value":true}`
	)

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"an object": {
			args: []string{"categories", "update"},
			want: `{"color":true,"name":true,"notes":true}`,
		},
		"arrays of objects": {
			args: []string{"rules", "update"},
			want: `{"actions":[` + ruleAction + `],"active":true,"description":true,"order":true,"rule_group_id":true,` +
				`"stop_processing":true,"strict":true,"title":true,"trigger":true,"triggers":[` + ruleTrigger + `]}`,
		},
		"a map with free keys": {
			args: []string{"exchange-rates", "store-by-pair"},
			want: `true`,
		},
	} {
		s.Run(strings.Join(tc.args, " ")+" prints the shape of "+name+" without URL and token", func() {
			res := runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{}, append(tc.args, printFields)...)

			s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
			s.Equal(tc.want+"\n", res.stdout)
		})
	}

	s.Run("accounts update prints the fields of its help, with the one that the overlay adds", func() {
		shape, ok := s.decodeJSON([]byte(s.shape("accounts"))).(map[string]any)

		s.Require().True(ok, "the shape must be an object")
		want := map[string]any{}
		for _, field := range accountUpdateFields() {
			want[field] = true
		}
		s.Equal(want, shape)
	})

	s.Run("--print-fields=false runs the operation", func() {
		id, name := s.storeAccount(s.env.shared), newAccountName()

		res := s.runWith(s.env.shared, cliInput{stdin: `{"name":"` + name + `"}`}, "accounts", "update",
			printFields+"=false", id)

		s.Equal(name, s.str(s.requireJSON(res), "data", "attributes", "name"))
	})
}

func (s *PrintFieldsSuite) TestUsage() {
	shared := s.env.shared

	for name, args := range map[string][]string{
		"a path argument": {"accounts", "update", printFields, unknownID},
		"an input":        {"accounts", "store", printFields, "body.json"},
		"--batch":         {"accounts", "update", printFields, "--batch"},
	} {
		s.Run(printFields+" with "+name+" is a usage error", func() {
			command := strings.Join(args[:2], " ")

			s.requireUsage(s.run(shared, args...), "error: usage error: "+command+": --print-fields takes no other flags "+
				"or arguments, see 'ff3 help "+command+"'")
		})
	}

	s.Run(printFields+" after an argument is an unexpected argument without a hint", func() {
		s.requireUsage(s.run(shared, "accounts", "update", unknownID, printFields),
			`error: usage error: accounts update: unexpected argument "--print-fields", `+
				`see 'ff3 help accounts update'`)
	})

	for name, args := range map[string][]string{
		"without a body":     {"accounts", "get", printFields},
		"with a binary body": {"attachments", "upload", printFields},
	} {
		s.Run(printFields+" of an operation "+name+" is an unknown flag", func() {
			s.requireUsage(s.run(shared, args...), "error: invalid flag: flag provided but not defined: -print-fields")
		})
	}
}

// TestRewrite runs pipelines such as those of docs/scripting.md, "Change a list inside an entry" and "Split
// transactions". Each one changes one value and must leave everything else as it was.
func (s *PrintFieldsSuite) TestRewrite() {
	shared := s.env.shared

	for kind, body := range map[string]map[string]any{
		"an asset account": {"type": "asset", "account_role": "defaultAsset", "notes": "e2e notes"},
		"a liability": {
			"type": "liability", "liability_type": "loan", "liability_direction": "credit", "interest": "1",
			"interest_period": "monthly", "notes": "e2e notes",
		},
	} {
		s.Run("get | jq | update renames "+kind, func() {
			body = maps.Clone(body)
			body["name"] = newAccountName()
			id := s.str(s.apiStore(shared, "/v1/accounts", s.jsonBody(body)), "id")
			want := s.attributes("accounts", id)
			name := newAccountName()

			s.rewrite("accounts", id, jqBody+`if .virtual_balance == "0" then del(.virtual_balance) else . end | .name = "`+
				name+`"`)

			want["name"] = name
			s.Equal(want, s.attributes("accounts", id))
		})
	}

	s.Run("get | jq | update changes one split of a transaction and keeps the others", func() {
		id, want, journal := s.storeSplits()

		s.rewrite("transactions", id, jqBody+`.transactions |= map(if .transaction_journal_id == "`+journal+
			`" then .description = "Rent" else . end)`)

		changed, ok := want[journal].(map[string]any)
		s.Require().True(ok)
		changed["description"] = "Rent"
		after := s.attributes("transactions", id)
		s.Equal("e2e splits", s.str(after, "group_title"))
		s.Equal(want, s.byKey(s.items(after, "transactions"), "transaction_journal_id"))
	})

	// This is the program of the user guide, which sends the splits and the title only.
	s.Run("get | jq | update with the splits only gives one split another category by name", func() {
		id, want, journal := s.storeSplits()
		name := "e2e groceries " + randomSuffix()

		s.rewrite("transactions", id, `.data.attributes | keep($s) | {group_title, transactions} | clean
			| .transactions |= map(if .transaction_journal_id == "`+journal+`"
			then del(.category_id) | .category_name = "`+name+`" else . end)`)

		after := s.attributes("transactions", id)
		s.Equal("e2e splits", s.str(after, "group_title"))
		splits := s.byKey(s.items(after, "transactions"), "transaction_journal_id")
		s.Require().Contains(splits, journal)
		changed, ok := want[journal].(map[string]any)
		s.Require().True(ok)
		s.NotEqual(changed["category_id"], s.field(splits[journal], "category_id"))
		changed["category_id"], changed["category_name"] = s.field(splits[journal], "category_id"), name
		s.Equal(want, splits)
	})

	// An ID wins over a name, so a new name alone changes nothing, and the server does not say so.
	s.Run("get | jq | update sets the category of a transaction by name only without the old id", func() {
		body := withdrawal(s.storeAccount(shared), "e2e category "+randomSuffix(), "2026-05-04", "1")
		id, _ := s.storeTransaction(shared, body)
		old, name := "e2e old category "+randomSuffix(), "e2e new category "+randomSuffix()
		category := func() string {
			splits := s.items(s.attributes("transactions", id), "transactions")
			s.Require().Len(splits, 1)

			return s.str(splits[0], "category_name")
		}
		s.rewrite("transactions", id, jqBody+`.transactions |= map(.category_name = "`+old+`")`)
		s.Require().Equal(old, category(), "a transaction without a category takes the name")

		s.rewrite("transactions", id, jqBody+`.transactions |= map(.category_name = "`+name+`")`)
		s.Equal(old, category(), "the id must win over the name")

		s.rewrite("transactions", id, jqBody+`.transactions |= map(del(.category_id) | .category_name = "`+name+`")`)
		s.Equal(name, category())
	})

	// An action without a value needs its empty value, so the programs do not clean the actions.
	for kind, program := range map[string]string{
		"the whole rule": `.data.attributes | keep($s)
			| if has("actions") then (del(.actions) | clean) + {actions} else clean end | `,
		"the triggers": `.data.attributes | keep($s) | {triggers} | clean | `,
	} {
		s.Run("get | jq | update with "+kind+" adds a trigger and keeps a negated one and all actions", func() {
			marker := randomSuffix()
			body := rule(newRuleTitle(), s.storeRuleGroup(shared), "update-journal", marker, "e2e notes")
			// A negated trigger matches almost every journal, so an active rule would change those of other tests.
			body["active"] = false
			// The fields of the first trigger and the first action differ from the defaults of the server, so that a
			// field that gets lost shows. The second trigger is there because a rule needs an active one.
			body["triggers"] = []any{
				map[string]any{
					"type": "description_contains", "value": marker, "prohibited": true, "active": false,
					"stop_processing": true,
				},
				map[string]any{"type": "description_starts", "value": marker},
			}
			body["actions"] = []any{
				map[string]any{"type": "set_category", "value": "e2e " + marker, "active": false, "stop_processing": true},
				map[string]any{"type": "clear_notes", "value": ""},
			}
			id := s.str(s.apiStore(shared, "/v1/rules", s.jsonBody(body)), "id")
			want := s.attributes("rules", id)

			s.rewrite("rules", id, program+`.triggers += [{"type":"amount_more","value":"1"}]`)

			want["triggers"] = append(s.ruleList(want, "triggers"), map[string]any{
				"type": "amount_more", "value": "1", "prohibited": false, "active": true, "stop_processing": false,
			})
			want["actions"] = s.ruleList(want, "actions")
			after := s.attributes("rules", id)
			after["triggers"], after["actions"] = s.ruleList(after, "triggers"), s.ruleList(after, "actions")
			s.Equal(want, after)
		})
	}

	// These are the programs of the user guide: they send one list, and its items go back exactly as returned.
	for key, added := range map[string]map[string]any{
		"triggers": {"type": "amount_more", "value": "10"},
		"actions":  {"type": "set_description", "value": "e2e description"},
	} {
		s.Run("get | jq | update with only the "+key+" as returned adds one and keeps the rest of the rule", func() {
			body := rule(newRuleTitle(), s.storeRuleGroup(shared), "update-journal", randomSuffix(), "e2e notes")
			body["active"] = false
			// The server returns the value "true" for a trigger without a value, and "" for such an action. The fields of
			// the first trigger and the first action differ from its defaults, so that a field that gets lost shows.
			body["triggers"] = []any{
				map[string]any{
					"type": "description_contains", "value": randomSuffix(), "prohibited": true, "active": false,
					"stop_processing": true,
				},
				map[string]any{"type": "has_no_category"},
			}
			body["actions"] = []any{
				map[string]any{"type": "clear_notes", "value": "", "active": false, "stop_processing": true},
				map[string]any{"type": "set_category", "value": "e2e category"},
			}
			id := s.str(s.apiStore(shared, "/v1/rules", s.jsonBody(body)), "id")
			want := s.attributes("rules", id)

			s.rewrite("rules", id, `.data.attributes | keep($s) | {`+key+`} | .`+key+` += [`+s.jsonBody(added)+`]`)

			stored := map[string]any{"active": true, "stop_processing": false}
			if key == "triggers" {
				stored["prohibited"] = false
			}
			maps.Copy(stored, added)
			after := s.attributes("rules", id)
			for _, list := range []string{"triggers", "actions"} {
				want[list], after[list] = s.ruleList(want, list), s.ruleList(after, list)
			}
			want[key] = append(s.items(want, key), stored)
			s.Equal(want, after)
		})
	}

	s.Run("get | jq | update changes the amount of a recurrence and keeps the rest", func() {
		// The fields differ from the defaults of the server where they can, so that one that is set back shows. A field
		// that gets lost in the pipe does not show, because 6.7.23 keeps what the update of a recurrence leaves out.
		category := s.str(s.apiStore(shared, "/v1/categories", `{"name":"e2e category `+randomSuffix()+`"}`), "id")
		id := s.str(s.apiStore(shared, "/v1/recurrences", s.jsonBody(map[string]any{
			"type": "withdrawal", "title": "e2e recurrence " + randomSuffix(), "description": "e2e recurrence description",
			"notes": "e2e notes", "active": false, "apply_rules": false,
			"first_date": "2030-01-01", "repeat_until": "2030-12-31",
			"repetitions": []any{map[string]any{"type": "monthly", "moment": "3", "skip": 1, "weekend": 2}},
			"transactions": []any{map[string]any{
				"description": "e2e recurrence transaction", "amount": "1", "source_id": s.storeAccount(shared),
				"destination_id": s.storeExpenseAccount(shared), "category_id": category,
				"budget_id": s.storeBudget(shared), "tags": []string{"e2e " + randomSuffix()},
			}},
		})), "id")
		want := s.attributes("recurrences", id)

		s.rewrite("recurrences", id, jqBody+`.transactions[0].amount = "4"`)

		transactions := s.items(want, "transactions")
		s.Require().Len(transactions, 1)
		changed, ok := transactions[0].(map[string]any)
		s.Require().True(ok)
		changed["amount"] = "4.000000000000"
		// The server changes nothing else, apart from the time of the change, which attributes leaves out.
		s.Equal(want, s.attributes("recurrences", id))
	})
}
