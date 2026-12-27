//go:build e2e

package e2e_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	printFields = "--print-fields"

	// jqKeep defines the functions of the jq programs of [PrintFieldsSuite.rewrite]: keep drops every field that the
	// shape $s lacks, at every level, and clean drops nulls and empty strings. 6.7.23 returns both, but rejects them in
	// several fields of an update, for example an empty description of a recurrence; for null see [withoutNullValues].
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

// The recipes of docs/scripting.md that change entries, character by character. [PrintFieldsSuite.follow] puts in the
// ids and values of a test.
const (
	// recipeField is from "Change entries".
	recipeField = `echo '{"notes": "shared with Alex"}' | ff3 accounts update 1`
	// recipeSearch is from "Set a category on search results".
	recipeSearch = `ff3 search transactions --limit 1000 \
  --query 'has_no_category:true type:withdrawal description_starts:"RAILWAY"' > found.json
jq -c '.data[].attributes.transactions[] | {date, amount, description}' found.json
`
	// recipeCategory is from the same section and reads the file of recipeSearch.
	recipeCategory = `jq -c '.data[] | {path: {id}}' found.json \
  | ff3 transactions get --batch \
  | jq -c '.body.data // error(.error)
      | select(.attributes.transactions | length == 1)
      | {path: {id}, body: {transactions: [{category_name: "Transport"}]}}' \
  | ff3 transactions update --batch \
  | jq -r '"\(.result) \(.error // .body.data.attributes.transactions[0].description)"'
`
	// recipeList is from "Change a list inside an entry".
	recipeList = `ff3 rules get 1 \
  | jq '.data.attributes.triggers | map(del(.id, .created_at, .updated_at))
      | {triggers: (. + [{type: "amount_more", value: "10"}])}' \
  | ff3 rules update 1
`
	// recipeSplit is from "Split transactions".
	recipeSplit = `ff3 transactions get 8 \
  | jq '.data.attributes | {group_title, transactions: (.transactions | map({transaction_journal_id}
      + if .transaction_journal_id == "8" then {description: "Rye bread"} else {} end))}' \
  | ff3 transactions update 8
`
	// recipeUser is from "Users".
	recipeUser = `ff3 users get 2 \
  | jq '.data.attributes | {role, blocked, email: "new@example.com"}' \
  | ff3 users update 2
`
)

// PrintFieldsSuite covers `--print-fields`, the flag of every operation with a JSON body, and pipelines
// `get | jq | update`: those that use its output, and the recipes of docs/scripting.md that change entries. It needs jq
// on the machine that runs the tests and fails without it: the pipelines are the promise to the users, and only the
// real jq shows that they work. Every test works on objects it created itself.
type PrintFieldsSuite struct {
	groupSuite
}

// shape returns the output of `ff3 <group> <verb> --print-fields`. The CLI gets neither URL nor token.
func (s *PrintFieldsSuite) shape(group, verb string) string {
	s.T().Helper()

	res := runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{}, group, verb, printFields)
	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)

	return res.stdout
}

// shapeValues returns the texts of the decoded shape by their path, for example "transactions[].amount". path is the
// path of the shape itself.
func (s *PrintFieldsSuite) shapeValues(path string, shape any) map[string]string {
	s.T().Helper()

	values := map[string]string{}
	switch shape := shape.(type) {
	case map[string]any:
		for key, value := range shape {
			maps.Copy(values, s.shapeValues(strings.TrimPrefix(path+"."+key, "."), value))
		}
	case []any:
		s.Require().Len(shape, 1, "%s must have the shape of one item", path)
		maps.Copy(values, s.shapeValues(path+"[]", shape[0]))
	case string:
		values[path] = shape
	default:
		s.Require().Fail("not a shape", "%s: %v", path, shape)
	}

	return values
}

// rewrite runs the pipeline `ff3 <group> get <id> | jq <program> | ff3 <group> update <id>` on the shared
// instance, with the shape of the update as $s and the functions of [jqKeep], and requires that the update succeeds.
func (s *PrintFieldsSuite) rewrite(group, id, program string) {
	s.T().Helper()

	got := s.run(s.env.shared, group, "get", id)
	s.Require().Zero(got.exitCode, "exit code of get; stderr:\n%s", got.stderr)
	body, err := execute(s.T().Context(), dockerTimeout, got.stdout, "jq", "--argjson", "s", s.shape(group, "update"),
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

// ruleAttributes returns the attributes of a rule like [PrintFieldsSuite.attributes], with the two lists of
// [PrintFieldsSuite.ruleList].
func (s *PrintFieldsSuite) ruleAttributes(id string) map[string]any {
	s.T().Helper()

	attributes := s.attributes("rules", id)
	for _, key := range []string{"triggers", "actions"} {
		attributes[key] = s.ruleList(attributes, key)
	}

	return attributes
}

// storeFullRule stores an inactive rule with two triggers and two actions on the shared instance and returns its id. It
// is inactive because a negated trigger matches almost every journal, also those of other tests.
//
// The fields of the first trigger and the first action differ from the defaults of the server, so that a field that
// gets lost shows. The second trigger is there because a rule needs an active one; it has no value, and the server
// returns "true" for it. The first action has no value either, and the server returns "". An update has to send that
// back: for an action without the key value, 6.7.23 answers 500.
func (s *PrintFieldsSuite) storeFullRule() string {
	s.T().Helper()

	body := rule(newRuleTitle(), s.storeRuleGroup(s.env.shared), "update-journal", randomSuffix(), "e2e notes")
	body["active"] = false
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

	return s.str(s.apiStore(s.env.shared, "/v1/rules", s.jsonBody(body)), "id")
}

// splits returns the splits of a transaction by their journal id, because the server returns them in another order than
// they were stored in.
func (s *PrintFieldsSuite) splits(id string) map[string]any {
	s.T().Helper()

	return s.byKey(s.items(s.attributes("transactions", id), "transactions"), "transaction_journal_id")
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

// storeSplits stores a transaction with three splits, each with a date and a category of its own, from a new own
// account on the shared instance. The dates are 2026-05-04 to 2026-05-06, in the order of the splits. It returns the id
// of the transaction, its splits by their journal id, and the journal id of the second split.
func (s *PrintFieldsSuite) storeSplits() (string, map[string]any, string) {
	s.T().Helper()

	account := s.storeAccount(s.env.shared)
	splits := make([]any, 0, 3)
	for i := range 3 {
		splits = append(splits, map[string]any{
			"type": "withdrawal", "date": fmt.Sprintf("2026-05-%02d", i+4), "amount": strconv.Itoa(i + 1),
			"source_id":   account,
			"description": fmt.Sprintf("e2e split %d", i+1), "destination_name": "e2e shop " + randomSuffix(),
			"category_name": "e2e category " + randomSuffix(), "notes": "e2e notes",
			"tags": []string{"e2e " + randomSuffix()},
		})
	}
	id, _ := s.storeTransaction(s.env.shared, map[string]any{"group_title": "e2e splits", "transactions": splits})
	stored := s.splits(id)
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

// storeFullRecurrence stores a recurrence on the shared instance and returns its id. The fields differ from the
// defaults of the server where they can, so that one that is set back shows. A field that gets lost in a pipe does not
// show, because 6.7.23 keeps what the update of a recurrence leaves out.
func (s *PrintFieldsSuite) storeFullRecurrence() string {
	s.T().Helper()

	shared := s.env.shared
	category := s.str(s.apiStore(shared, "/v1/categories", `{"name":"e2e category `+randomSuffix()+`"}`), "id")

	return s.str(s.apiStore(shared, "/v1/recurrences", s.jsonBody(map[string]any{
		"type": "withdrawal", "title": newRecurrenceTitle(), "description": "e2e recurrence description",
		"notes": "e2e notes", "active": false, "apply_rules": false,
		"first_date": "2030-01-01", "repeat_until": "2030-12-31",
		"repetitions": []any{map[string]any{"type": "monthly", "moment": "3", "skip": 1, "weekend": 2}},
		"transactions": []any{map[string]any{
			"description": "e2e recurrence transaction", "amount": "1", "source_id": s.storeAccount(shared),
			"destination_id": s.storeExpenseAccount(shared), "category_id": category,
			"budget_id": s.storeBudget(shared), "tags": []string{"e2e " + randomSuffix()},
		}},
	})), "id")
}

// storeAccountOf stores an account with the fields of body, a new name and notes on the shared instance and returns its
// id.
func (s *PrintFieldsSuite) storeAccountOf(body map[string]any) string {
	s.T().Helper()

	body = maps.Clone(body)
	body["name"], body["notes"] = newAccountName(), "e2e notes"

	return s.str(s.apiStore(s.env.shared, "/v1/accounts", s.jsonBody(body)), "id")
}

// accountKinds returns the fields that make an account of each kind.
func accountKinds() map[string]map[string]any {
	return map[string]map[string]any{
		"an asset account": {"type": "asset", "account_role": "defaultAsset"},
		"a liability": {
			"type": "liability", "liability_type": "loan", "liability_direction": "credit", "interest": "1",
			"interest_period": "monthly",
		},
	}
}

// TestShape compares the output with the request bodies of the spec and the overlay. A field is marked as required if
// the spec requires it, the operation is a POST, and the field is neither nullable, read-only nor write-only. An update
// sends only the fields that change, so the required lists of the spec do not hold for it. The fields under
// x-ff3-required in the overlay, which the CLI itself refuses to leave out, are marked in every operation.
//
// Some fields that the spec requires are not marked, because the server also accepts valid entries without them. The
// tests of their groups prove that for each of them: search for "leaves out".
func (s *PrintFieldsSuite) TestShape() {
	const (
		ruleAction = `{"active":"boolean","order":"integer","stop_processing":"boolean",` +
			`"type":"string, one of: ` + ruleActionTypes + `","value":"string"}`
		ruleTrigger = `{"active":"boolean","order":"integer","prohibited":"boolean","stop_processing":"boolean",` +
			`"type":"string, one of: ` + ruleTriggerTypes + `","value":"string"}`
		// accountUpdate has the properties of AccountUpdate in the spec plus liability_direction and the object
		// group, which the overlay adds. The spec also requires type, but does not define it.
		accountUpdate = `{"account_number":"string","account_role":"string, one of: ` + accountRoles + `",` +
			`"active":"boolean","bic":"string","credit_card_type":"string, one of: monthlyFull",` +
			`"currency_code":"string","currency_id":"string","iban":"string","include_net_worth":"boolean",` +
			`"interest":"string","interest_period":"string, one of: daily, half-year, monthly, quarterly, weekly, ` +
			`yearly","latitude":"number","liability_direction":"string, one of: ` + liabilityDirections + `",` +
			`"liability_type":"string, one of: debt, loan, mortgage","longitude":"number",` +
			`"monthly_payment_date":"string","name":"string","notes":"string",` +
			`"object_group_id":"string","object_group_title":"string",` +
			`"opening_balance":"string","opening_balance_date":"string","order":"integer",` +
			`"virtual_balance":"string","zoom_level":"integer"}`
	)

	for name, tc := range map[string]struct {
		group, verb string
		want        string
	}{
		"an object": {
			group: "categories", verb: "store",
			want: `{"color":"string","name":"string, required","notes":"string"}`,
		},
		// The spec requires name here too.
		"an update without required fields": {
			group: "categories", verb: "update",
			want: `{"color":"string","name":"string","notes":"string"}`,
		},
		"arrays of objects": {
			group: "rules", verb: "update",
			want: `{"actions":[` + ruleAction + `],"active":"boolean","description":"string","order":"integer",` +
				`"rule_group_id":"string","stop_processing":"boolean","strict":"boolean","title":"string",` +
				`"trigger":"string, one of: ` + ruleMoments + `","triggers":[` + ruleTrigger + `]}`,
		},
		"arrays of enum values": {
			group: "webhooks", verb: "store",
			want: `{"active":"boolean","deliveries":["string, one of: JSON"],` +
				`"responses":["string, one of: ACCOUNTS, BUDGET, NONE, RELEVANT, TRANSACTIONS"],` +
				`"title":"string, required","triggers":["string, one of: ` + webhookTriggers + `"],` +
				`"url":"string, required"}`,
		},
		"a required enum with values of the overlay": {
			group: "attachments", verb: "store",
			want: `{"attachable_id":"string, required","attachable_type":"string, required, one of: Account, Bill, ` +
				`Budget, Category, PiggyBank, Recurrence, Tag, Transaction, TransactionJournal",` +
				`"filename":"string, required","notes":"string","title":"string"}`,
		},
		"an enum of a boolean": {
			group: "currencies", verb: "update",
			want: `{"code":"string","decimal_places":"integer","enabled":"boolean","name":"string",` +
				`"primary":"boolean, one of: true","symbol":"string"}`,
		},
		// budget_id is read-only, and OpenAPI 3.0 applies required to a read-only field in responses only. The
		// overlay makes currency_id an integer.
		"a required field that is read-only": {
			group: "budgets", verb: "store-limit",
			want: `{"amount":"string, required","budget_id":"string","currency_code":"string",` +
				`"currency_id":"integer","end":"string, required","fire_webhooks":"boolean","notes":"string",` +
				`"period":"string","start":"string, required"}`,
		},
		"a union": {
			group: "preferences", verb: "store",
			want: `{"created_at":"string","data":"any, required","name":"string, required","updated_at":"string"}`,
		},
		// The overlay requires role and blocked, the spec nothing but email.
		"an update that the CLI refuses without some fields": {
			group: "users", verb: "update",
			want: `{"blocked":"boolean, required","blocked_code":"string, one of: email_changed",` +
				`"created_at":"string","email":"string","role":"string, required, one of: demo, owner",` +
				`"updated_at":"string"}`,
		},
		// The spec requires value here too.
		"a union in an update": {
			group: "configuration", verb: "set",
			want: `{"value":"any"}`,
		},
		"a field with free keys": {
			group: "exchange-rates", verb: "store-by-date",
			want: `{"from":"string, required","rates":"any, required"}`,
		},
		"a map with free keys": {
			group: "exchange-rates", verb: "store-by-pair",
			want: `"any"`,
		},
	} {
		s.Run(tc.group+" "+tc.verb+" prints the shape of "+name+" without URL and token", func() {
			s.Equal(tc.want+"\n", s.shape(tc.group, tc.verb))
		})
	}

	s.Run("accounts update prints the fields of its help, with those that the overlay adds", func() {
		out := s.shape("accounts", "update")

		s.JSONEq(accountUpdate, out)
		shape, ok := s.decodeJSON([]byte(out)).(map[string]any)
		s.Require().True(ok, "the shape must be an object")
		s.ElementsMatch(accountUpdateFields(), slices.Collect(maps.Keys(shape)))
	})

	s.Run("accounts store prints the fields of accounts update and type, and marks the required ones", func() {
		want := strings.NewReplacer(
			`"name":"string"`, `"name":"string, required"`,
			`"virtual_balance"`, `"type":"string, required, one of: `+accountTypes+`","virtual_balance"`,
		).Replace(accountUpdate)

		s.JSONEq(want, s.shape("accounts", "store"))
	})

	s.Run("recurrences store marks required fields of list items, but none that can be null", func() {
		shape := s.decodeJSON([]byte(s.shape("recurrences", "store")))

		s.Equal("string, required", s.str(shape, "first_date"))
		s.Equal("string", s.str(shape, "repeat_until"), "required and nullable in the spec")
		s.Equal([]any{map[string]any{
			"moment": "string", "skip": "integer", "type": "string, required, one of: " + repetitionTypes,
			"weekend": "integer",
		}}, s.items(shape, "repetitions"))
	})

	for group, tc := range map[string]struct {
		// marked are the paths of all fields marked as required.
		marked []string
		// unmarked are the paths of texts that the spec requires and the server does not.
		unmarked []string
	}{
		"recurrences": {
			marked: []string{
				"first_date", "repetitions[].type", "title", "transactions[].amount", "transactions[].description", "type",
			},
			unmarked: []string{"repetitions[].moment", "transactions[].destination_id", "transactions[].source_id"},
		},
		"rules": {
			marked:   []string{"actions[].type", "title", "trigger", "triggers[].type"},
			unmarked: []string{"rule_group_id", "triggers[].value"},
		},
		"transactions": {
			marked:   []string{"transactions[].amount", "transactions[].date", "transactions[].type"},
			unmarked: []string{"transactions[].description"},
		},
	} {
		s.Run(group+" store marks only the fields that the server always needs", func() {
			values := s.shapeValues("", s.decodeJSON([]byte(s.shape(group, "store"))))

			var marked []string
			for _, path := range slices.Sorted(maps.Keys(values)) {
				if strings.Contains(values[path], ", required") {
					marked = append(marked, path)
				}
			}
			s.Equal(tc.marked, marked)
			for _, path := range tc.unmarked {
				s.Equal("string", values[path], path)
			}
		})
	}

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

// TestRewrite sends the whole object back, stripped to the printed fields, with one value changed. That shows that an
// update takes every printed field that `get` returns, and that the lists it replaces lose nothing. It does not show
// that no other field is missing: an update keeps those that it does not get.
func (s *PrintFieldsSuite) TestRewrite() {
	for kind, body := range accountKinds() {
		s.Run("get | jq | update renames "+kind, func() {
			id, name := s.storeAccountOf(body), newAccountName()
			want := s.attributes("accounts", id)

			// 6.7.23 returns "0" for an asset account without a virtual balance, but rejects that value in an update.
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
		s.Equal(want, s.splits(id))
	})

	s.Run("get | jq | update adds a trigger to a rule and keeps a negated one and all actions", func() {
		id := s.storeFullRule()
		want := s.ruleAttributes(id)

		// The actions are not cleaned, because they need their empty values.
		s.rewrite("rules", id, `.data.attributes | keep($s) | (del(.actions) | clean) + {actions}
			| .triggers += [{"type":"amount_more","value":"1"}]`)

		want["triggers"] = append(s.items(want, "triggers"), map[string]any{
			"type": "amount_more", "value": "1", "prohibited": false, "active": true, "stop_processing": false,
		})
		s.Equal(want, s.ruleAttributes(id))
	})

	s.Run("get | jq | update changes the amount of a recurrence and keeps the rest", func() {
		id := s.storeFullRecurrence()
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

// follow runs a recipe with [PrintFieldsSuite.runRecipe] and returns its output. Every command of the recipe must
// succeed without a message on stderr.
func (s *PrintFieldsSuite) follow(recipe string, replace ...string) string {
	s.T().Helper()

	res := s.runRecipe(recipe, replace...)
	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
	s.Empty(res.stderr)

	return res.stdout
}

// runRecipe runs a recipe of docs/scripting.md in bash, with the CLI image as ff3 on the shared instance and in a new
// directory, and returns its result. The pairs of replace are texts of the recipe and what stands there instead. The
// exit code is not zero if any command of the recipe fails.
func (s *PrintFieldsSuite) runRecipe(recipe string, replace ...string) dockerResult {
	s.T().Helper()

	for i := 0; i < len(replace); i += 2 {
		s.Require().Contains(recipe, replace[i], "the recipe has no such text to replace")
	}
	script := `set -euo pipefail
cd "$1"
shift
docker_args=("$@")
ff3() { docker "${docker_args[@]}" "$@"; }
` + strings.NewReplacer(replace...).Replace(recipe)
	f := s.env.shared
	docker := containerArgs(image(s.T(), envCLIImage), containerOptions{network: s.env.network, env: f.cliEnv()}, nil)
	args := append([]string{"-c", script, "bash", s.T().TempDir()}, docker...)

	res, err := execute(s.T().Context(), dockerTimeout, "", "bash", args...)
	s.Require().NoError(err)

	return res
}

// TestRecipeField follows "Change entries": an update with one field keeps all others, lists included.
func (s *PrintFieldsSuite) TestRecipeField() {
	shared := s.env.shared

	for kind, body := range accountKinds() {
		s.Run("the notes of "+kind+" change and nothing else", func() {
			id := s.storeAccountOf(body)
			want := s.attributes("accounts", id)

			s.follow(recipeField, "accounts update 1", "accounts update "+id)

			want["notes"] = "shared with Alex"
			s.Equal(want, s.attributes("accounts", id))
		})
	}

	s.Run("the title of a rule changes and its triggers and actions stay", func() {
		id, title := s.storeFullRule(), newRuleTitle()
		want := s.ruleAttributes(id)

		s.follow(recipeField, `"notes": "shared with Alex"`, `"title": "`+title+`"`, "accounts update 1", "rules update "+id)

		want["title"] = title
		s.Equal(want, s.ruleAttributes(id))
	})

	s.Run("the name of a piggy bank changes and its accounts stay", func() {
		id, name := s.storePiggyBank(shared, s.storeAccount(shared)), newPiggyBankName()
		want := s.attributes("piggy-banks", id)

		s.follow(recipeField, `"notes": "shared with Alex"`, `"name": "`+name+`"`,
			"accounts update 1", "piggy-banks update "+id)

		want["name"] = name
		s.Equal(want, s.attributes("piggy-banks", id))
	})
}

// TestRecipeAlsoSend follows the table of "Change entries" for the commands that need further fields and have no recipe
// of their own.
func (s *PrintFieldsSuite) TestRecipeAlsoSend() {
	for group, fields := range map[string]string{
		"recurrences": "transactions: (.transactions | map({id}))",
		"webhooks":    "triggers, responses, deliveries",
	} {
		s.Run(group+" update changes the title and keeps the rest", func() {
			var id string
			if group == "webhooks" {
				id = s.str(s.apiStore(s.env.shared, "/v1/webhooks", s.jsonBody(webhook(newWebhookTitle()))), "id")
			} else {
				id = s.storeFullRecurrence()
			}
			want, title := s.attributes(group, id), "e2e renamed "+randomSuffix()

			s.follow("ff3 " + group + " get " + id + ` | jq '.data.attributes | {title: "` + title + `", ` + fields +
				`}' | ff3 ` + group + " update " + id)

			want["title"] = title
			s.Equal(want, s.attributes(group, id))
		})
	}
}

// storeWithdrawals stores one transaction on the shared instance, with a split for each description, and returns its
// id. All splits have the same new source account and the fields that fields adds, and each has its own budget and tag.
func (s *PrintFieldsSuite) storeWithdrawals(fields map[string]any, descriptions ...string) string {
	s.T().Helper()

	shared := s.env.shared
	source := s.storeAccount(shared)
	splits := make([]any, 0, len(descriptions))
	for _, description := range descriptions {
		split := map[string]any{
			"type": "withdrawal", "date": "2026-05-04", "amount": "1", "source_id": source,
			"destination_name": "e2e shop " + randomSuffix(), "description": description, "notes": "e2e notes",
			"tags": []string{"e2e " + randomSuffix()}, "budget_id": s.storeBudget(shared),
		}
		maps.Copy(split, fields)
		splits = append(splits, split)
	}
	body := map[string]any{"transactions": splits}
	if len(splits) > 1 {
		body["group_title"] = "e2e splits"
	}
	id, _ := s.storeTransaction(shared, body)

	return id
}

// requireCategorized requires that the splits of the transaction id are those of want, with the category named name.
func (s *PrintFieldsSuite) requireCategorized(want map[string]any, id, name string) {
	s.T().Helper()

	got := s.splits(id)
	for journal := range want {
		s.Require().Contains(got, journal)
		s.setCategory(want[journal], got[journal], name)
	}
	s.Require().Equal(want, got)
}

// TestRecipeCategory follows "Set a category on search results". The recipe changes transactions with one split only,
// also if the search finds just one split of several.
func (s *PrintFieldsSuite) TestRecipeCategory() {
	s.Run("transactions with one split get the category, and split transactions stay", func() {
		marker, category := "RAILWAY "+randomSuffix(), "e2e category "+randomSuffix()
		single := s.storeWithdrawals(nil, marker+" single")
		both := s.storeWithdrawals(nil, marker+" first", marker+" second")
		partial := s.storeWithdrawals(nil, marker+" match", "e2e other split "+marker)
		want := s.splits(single)
		wantBoth, wantPartial := s.attributes("transactions", both), s.attributes("transactions", partial)

		out := s.follow(recipeSearch+recipeCategory, "RAILWAY", marker, "Transport", category)

		for _, description := range []string{" single", " first", " second", " match"} {
			s.Contains(out, `"description":"`+marker+description+`"`, "the preview shows every split that matches")
		}
		s.NotContains(out, "e2e other split", "the search finds only one split of this transaction")
		s.Contains(out, "\nok "+marker+" single\n")
		s.Equal(1, strings.Count(out, "\nok "), "one transaction is changed:\n%s", out)
		s.requireCategorized(want, single, category)
		s.Equal(wantBoth, s.attributes("transactions", both), "both splits match")
		s.Equal(wantPartial, s.attributes("transactions", partial), "one split matches")
	})

	s.Run("a transaction that cannot be read is an error on stderr, and the others get the category", func() {
		marker, category := "RAILWAY "+randomSuffix(), "e2e category "+randomSuffix()
		// The search returns the newest first, so the one that is gone stands between the others.
		newest := s.storeWithdrawals(map[string]any{"date": "2026-05-06"}, marker+" newest")
		gone := s.storeWithdrawals(map[string]any{"date": "2026-05-05"}, marker+" gone")
		oldest := s.storeWithdrawals(map[string]any{"date": "2026-05-04"}, marker+" oldest")
		wantNewest, wantOldest := s.splits(newest), s.splits(oldest)

		res := s.runRecipe(recipeSearch+"ff3 transactions delete "+gone+"\n"+recipeCategory,
			"RAILWAY", marker, "Transport", category)

		s.NotZero(res.exitCode, "with pipefail, the read that failed is the result of the pipeline")
		s.Regexp(`(?m)^jq: error .*: Resource not found$`, res.stderr)
		s.Contains(res.stdout, "\nok "+marker+" newest\nok "+marker+" oldest\n")
		s.Equal(2, strings.Count(res.stdout, "\nok "), "two transactions are changed:\n%s", res.stdout)
		s.requireCategorized(wantNewest, newest, category)
		s.requireCategorized(wantOldest, oldest, category)
	})
}

// TestPartialSplits shows why the recipes read a transaction with `transactions get` before they change it: searches
// and lists return only the splits that match, a page can end inside a transaction, and an update deletes the splits
// it does not get. If a new version of the server behaves differently, docs/scripting.md and docs/known-limits.md need
// a change.
func (s *PrintFieldsSuite) TestPartialSplits() {
	shared := s.env.shared
	id, stored, journal := s.storeSplits()
	categoryID, category := s.str(stored[journal], "category_id"), s.str(stored[journal], "category_name")

	for name, args := range map[string][]string{
		"search transactions":         {"search", "transactions", "--query", `category_is:"` + category + `"`},
		"categories list-transaction": {"categories", "list-transaction", categoryID},
		"transactions list with --start and --end": {
			"transactions", "list", "--start", "2026-05-05", "--end", "2026-05-05", "--limit", "1000",
		},
	} {
		s.Run(name+" returns only the split that matches", func() {
			s.Equal([]string{"e2e split 2"}, s.listedSplits(id, args...))
		})
	}

	s.Run("a page that ends inside a transaction has some of its splits, and the next page has the others", func() {
		account := s.str(stored[journal], "source_id")
		page := func(number string) []string {
			return s.listedSplits(id, "accounts", "list-transaction", "--limit", "2", "--page", number, account)
		}

		s.Equal([]string{"e2e split 3", "e2e split 2"}, page("1"))
		s.Equal([]string{"e2e split 1"}, page("2"))
		// The page script of docs/scripting.md stops at this number: if it counted transactions, the script would end early.
		first := s.requireJSON(s.run(shared, "accounts", "list-transaction", "--limit", "2", account))
		s.Equal(json.Number("2"), s.field(first, "meta", "pagination", "total_pages"))
	})

	s.Run("transactions get returns all splits", func() {
		s.Len(s.items(s.requireJSON(s.run(shared, "transactions", "get", id)), "data", "attributes", "transactions"), 3)
	})

	s.Run("an update with the id of one split deletes the others", func() {
		id, _, journal := s.storeSplits()

		s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]any{
			"group_title": "e2e splits", "transactions": []any{map[string]any{"transaction_journal_id": journal}},
		})}, "transactions", "update", id))

		s.Equal([]string{journal}, slices.Collect(maps.Keys(s.splits(id))), "the splits that are left")
	})
}

// listedSplits runs the CLI with args, a search or list of transactions on the shared instance, and returns the
// descriptions of the splits that the output has for the transaction id, which must be there exactly once.
func (s *PrintFieldsSuite) listedSplits(id string, args ...string) []string {
	s.T().Helper()

	var descriptions []string
	entries := 0
	for _, transaction := range s.items(s.requireJSON(s.run(s.env.shared, args...)), "data") {
		if s.str(transaction, "id") != id {
			continue
		}
		entries++
		for _, split := range s.items(transaction, "attributes", "transactions") {
			descriptions = append(descriptions, s.str(split, "description"))
		}
	}
	s.Require().Equal(1, entries, "entries of transaction %s", id)

	return descriptions
}

// setCategory changes the category of the split want to one named name, with the id that the server gave it in got.
func (s *PrintFieldsSuite) setCategory(want, got any, name string) {
	s.T().Helper()

	split, ok := want.(map[string]any)
	s.Require().True(ok, "not an object: %v", want)
	s.NotEqual(split["category_id"], s.field(got, "category_id"))
	split["category_id"], split["category_name"] = s.field(got, "category_id"), name
}

// TestRecipeList follows "Change a list inside an entry" for the triggers of a rule, and in the same way for its
// actions.
func (s *PrintFieldsSuite) TestRecipeList() {
	for key, tc := range map[string]struct {
		replace []string
		added   map[string]any
	}{
		"triggers": {added: map[string]any{
			"type": "amount_more", "value": "10", "active": true, "stop_processing": false, "prohibited": false,
		}},
		"actions": {
			replace: []string{"triggers", "actions", "amount_more", "set_description"},
			added:   map[string]any{"type": "set_description", "value": "10", "active": true, "stop_processing": false},
		},
	} {
		s.Run("a rule gets one more of its "+key+" and keeps the rest", func() {
			id := s.storeFullRule()
			want := s.ruleAttributes(id)

			s.follow(recipeList, append(tc.replace, "rules get 1", "rules get "+id, "rules update 1", "rules update "+id)...)

			want[key] = append(s.items(want, key), tc.added)
			s.Equal(want, s.ruleAttributes(id))
		})
	}
}

// TestRecipeSplit follows "Split transactions".
func (s *PrintFieldsSuite) TestRecipeSplit() {
	shared := s.env.shared
	ids := func(id, journal string) []string {
		return []string{
			"transactions get 8", "transactions get " + id, "transactions update 8", "transactions update " + id,
			`== "8"`, `== "` + journal + `"`,
		}
	}

	s.Run("one split gets another description, and the other splits stay", func() {
		id, want, journal := s.storeSplits()

		s.follow(recipeSplit, ids(id, journal)...)

		changed, ok := want[journal].(map[string]any)
		s.Require().True(ok)
		changed["description"] = "Rye bread"
		s.Equal(want, s.splits(id))
		s.Equal("e2e splits", s.str(s.attributes("transactions", id), "group_title"))
	})

	s.Run("one split gets another category by name, and the other splits stay", func() {
		id, want, journal := s.storeSplits()
		name := "e2e groceries " + randomSuffix()

		s.follow(recipeSplit, append(ids(id, journal), `description: "Rye bread"`, `category_name: "`+name+`"`)...)

		got := s.splits(id)
		s.Require().Contains(got, journal)
		s.setCategory(want[journal], got[journal], name)
		s.Equal(want, got)
	})

	// The guide warns of this: the server does not say that it ignores the name.
	s.Run("a new category name next to the old id changes nothing", func() {
		id, _ := s.storeTransaction(shared, map[string]any{"transactions": []any{map[string]any{
			"type": "withdrawal", "date": "2026-05-04", "amount": "1", "source_id": s.storeAccount(shared),
			"destination_name": "e2e shop " + randomSuffix(), "description": "e2e split",
			"category_name": "e2e category " + randomSuffix(),
		}}})
		want := s.attributes("transactions", id)

		s.follow("ff3 transactions get " + id + ` | jq '.data.attributes | {transactions: (.transactions
			| map({category_id, category_name: "e2e ignored"}))}' | ff3 transactions update ` + id)

		s.Equal(want, s.attributes("transactions", id))
	})
}

// TestRecipeUser follows "Users" with a blocked user, who must stay blocked and keep the role, and with a user without
// a role, for whom the recipe sends null.
func (s *PrintFieldsSuite) TestRecipeUser() {
	for name, tc := range map[string]struct {
		role   any
		fields string
	}{
		"a blocked user with a role": {"demo", `,"role":"demo","blocked":true,"blocked_code":"email_changed"`},
		"a user without a role":      {nil, ""},
	} {
		s.Run("the email address of "+name+" changes and nothing else", func() {
			id := s.str(s.apiStore(s.env.shared, "/v1/users", `{"email":"`+newUserEmail()+`"`+tc.fields+`}`), "id")
			want, email := s.attributes("users", id), newUserEmail()
			s.Require().Equal(tc.role, s.field(want, "role"))

			s.follow(recipeUser, "users get 2", "users get "+id, "users update 2", "users update "+id,
				"new@example.com", email)

			want["email"] = email
			s.Equal(want, s.attributes("users", id))
		})
	}
}
