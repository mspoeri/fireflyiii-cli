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

	// jqKeep are the functions that the jq programs of [PrintFieldsSuite.rewrite] start with, as section 7 of
	// docs/architecture.md gives them to the users: keep drops every field that the shape $s lacks, at every level, and
	// clean drops nulls and empty strings, which 6.7.23 rejects in several fields.
	jqKeep = `def keep($s):
  if ($s | type) == "object" and type == "object" then
    with_entries(select(.key as $k | $s | has($k)) | .key as $k | .value |= keep($s[$k]))
  elif ($s | type) == "array" and type == "array" then map(keep($s[0]))
  else . end;
def clean: del(..|nulls) | del(.. | select(. == ""));
.data.attributes | keep($s) | clean`
)

// PrintFieldsSuite covers `--print-fields`, the flag of every operation with a JSON body, and the pipelines
// `get | jq | update` that it is made for. It needs jq on the machine that runs the tests and fails without it: the
// pipelines are the promise to the users, and only the real jq shows that they work. Every test works on objects it
// created itself.
type PrintFieldsSuite struct {
	groupSuite
}

// shape returns the output of `firefly <group> update --print-fields`. The CLI gets neither URL nor token.
func (s *PrintFieldsSuite) shape(group string) string {
	s.T().Helper()

	res := runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{}, group, "update", printFields)
	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)

	return res.stdout
}

// rewrite runs the pipeline `firefly <group> get <id> | jq <jqKeep> | <change> | firefly <group> update <id>` on the
// shared instance, with the shape of the update as $s, and requires that the update succeeds.
func (s *PrintFieldsSuite) rewrite(group, id, change string) {
	s.T().Helper()

	got := s.run(s.env.shared, group, "get", id)
	s.Require().Zero(got.exitCode, "exit code of get; stderr:\n%s", got.stderr)
	body, err := execute(s.T().Context(), dockerTimeout, got.stdout, "jq", "--argjson", "s", s.shape(group),
		jqKeep+" | "+change)
	s.Require().NoError(err, "the e2e tests need jq, see docs/development.md")
	s.Require().Zero(body.exitCode, "exit code of jq; stderr:\n%s", body.stderr)
	updated := s.runWith(s.env.shared, cliInput{stdin: body.stdout}, group, "update", id)
	s.Require().Zero(updated.exitCode, "exit code of update with the body %s; stderr:\n%s", body.stdout, updated.stderr)
}

// attributes returns the attributes of the object id of the group on the shared instance, read through the API,
// without the time of the last change.
func (s *PrintFieldsSuite) attributes(group, id string) map[string]any {
	s.T().Helper()

	attributes, ok := s.field(s.apiData(s.env.shared, "/v1/"+group+"/"+id), "attributes").(map[string]any)
	s.Require().True(ok, "%s %s has no attributes", group, id)
	delete(attributes, "updated_at")

	return attributes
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

func (s *PrintFieldsSuite) TestShape() {
	const ruleItem = `{"active":true,"order":true,"stop_processing":true,"type":true,"value":true}`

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
			want: `{"actions":[` + ruleItem + `],"active":true,"description":true,"order":true,"rule_group_id":true,` +
				`"stop_processing":true,"strict":true,"title":true,"trigger":true,"triggers":[` + ruleItem + `]}`,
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
				"or arguments, see 'firefly help "+command+"'")
		})
	}

	s.Run(printFields+" after an argument is an unexpected argument without a hint", func() {
		s.requireUsage(s.run(shared, "accounts", "update", unknownID, printFields),
			`error: usage error: accounts update: unexpected argument "--print-fields", `+
				`see 'firefly help accounts update'`)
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

// TestRewrite runs the pipelines of section 7 of docs/architecture.md. Each one changes one value and must leave
// everything else as it was.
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

			s.rewrite("accounts", id, `if .virtual_balance == "0" then del(.virtual_balance) else . end | .name = "`+
				name+`"`)

			want["name"] = name
			s.Equal(want, s.attributes("accounts", id))
		})
	}

	s.Run("get | jq | update changes one split of a transaction and keeps the others", func() {
		account := s.storeAccount(shared)
		splits := make([]any, 0, 3)
		for i := range 3 {
			splits = append(splits, map[string]any{
				"type": "withdrawal", "date": "2026-05-04", "amount": strconv.Itoa(i + 1), "source_id": account,
				"description": fmt.Sprintf("e2e split %d", i+1), "destination_name": "e2e shop " + randomSuffix(),
				"notes": "e2e notes", "tags": []string{"e2e " + randomSuffix()},
			})
		}
		id, _ := s.storeTransaction(shared, map[string]any{"group_title": "e2e splits", "transactions": splits})
		before := s.attributes("transactions", id)
		want := s.byKey(s.items(before, "transactions"), "transaction_journal_id")
		s.Require().Len(want, 3)
		var journal string
		for key, split := range want {
			if s.str(split, "description") == "e2e split 2" {
				journal = key
			}
		}
		s.Require().NotEmpty(journal, "no split 2 in %v", want)

		s.rewrite("transactions", id, `.transactions |= map(if .transaction_journal_id == "`+journal+
			`" then .description = "Rent" else . end)`)

		changed, ok := want[journal].(map[string]any)
		s.Require().True(ok)
		changed["description"] = "Rent"
		after := s.attributes("transactions", id)
		s.Equal("e2e splits", s.str(after, "group_title"))
		s.Equal(want, s.byKey(s.items(after, "transactions"), "transaction_journal_id"))
	})

	s.Run("get | jq | update adds a trigger to a rule and keeps the others", func() {
		marker := randomSuffix()
		id := s.storeRule(shared, s.storeRuleGroup(shared), marker, "e2e notes")
		before := s.attributes("rules", id)

		s.rewrite("rules", id, `.triggers += [{"type":"amount_more","value":"1"}]`)

		after := s.attributes("rules", id)
		triggers := map[string]string{}
		for _, trigger := range s.items(after, "triggers") {
			triggers[s.str(trigger, "type")] = s.str(trigger, "value")
		}
		s.Equal(map[string]string{"description_contains": marker, "amount_more": "1"}, triggers)
		// The update replaces triggers and actions, so they have new ids.
		actions := s.items(after, "actions")
		s.Require().Len(actions, 1)
		s.Equal("set_notes", s.str(actions[0], "type"))
		s.Equal("e2e notes", s.str(actions[0], "value"))
		for _, attributes := range []map[string]any{before, after} {
			delete(attributes, "triggers")
			delete(attributes, "actions")
		}
		s.Equal(before, after)
	})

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

		s.rewrite("recurrences", id, `.transactions[0].amount = "4"`)

		transactions := s.items(want, "transactions")
		s.Require().Len(transactions, 1)
		changed, ok := transactions[0].(map[string]any)
		s.Require().True(ok)
		changed["amount"] = "4.000000000000"
		// The server changes nothing else, apart from the time of the change, which attributes leaves out.
		s.Equal(want, s.attributes("recurrences", id))
	})
}
