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

// Recipes of docs/scripting.md that change entries, character by character. [PrintFieldsSuite.follow] puts in the
// ids and values of a test.
const (
	// recipeField is from "Change entries".
	recipeField = `echo '{"notes": "shared with Alex"}' | ff3 accounts update 1`
	// recipeList is from "Change a list inside an entry".
	recipeList = `ff3 rules get 1 \
  | jq '.data.attributes.triggers | map(del(.id, .order, .created_at, .updated_at))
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
// `get | jq | update`: those that use its output, and recipes of docs/scripting.md that change entries. It needs jq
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

// follow runs a recipe with [PrintFieldsSuite.runRecipe]. Every command of the recipe must succeed without a message on
// stderr.
func (s *PrintFieldsSuite) follow(recipe string, replace ...string) {
	s.T().Helper()

	res := s.runRecipe(recipe, replace...)
	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
	s.Empty(res.stderr)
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
		// --all reads as many pages: if this number counted transactions, it would end early.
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
