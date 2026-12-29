//go:build e2e

package e2e_test

import (
	"maps"
	"net/http"
	"strings"
)

// RecurrencesSuite covers the recurrences group. Recurrences belong to the owner, whom all suites share, so every test
// works on recurrences it created itself with a unique title, between asset and expense accounts it created itself.
// The recurrences of [recurrence] occur on the first day of every month of 2030; `recurrences trigger` creates the
// transaction of such an occurrence now, dated today, on the test's own accounts, so it runs on the shared instance.
type RecurrencesSuite struct {
	groupSuite
}

// newRecurrenceTitle returns a unique recurrence title.
func newRecurrenceTitle() string {
	return "e2e recurrence " + randomSuffix()
}

// cliRecurrence returns the body of [recurrence] titled title between new own accounts on f, for the CLI.
func (s *RecurrencesSuite) cliRecurrence(f *firefly, title string) map[string]any {
	s.T().Helper()

	return recurrence(title, s.storeAccount(f), s.storeExpenseAccount(f))
}

// first returns the first transaction of the body, a body built by [recurrence], to change its fields.
func (s *RecurrencesSuite) first(body map[string]any) map[string]any {
	s.T().Helper()

	items, ok := body["transactions"].([]any)
	s.Require().True(ok, "no transactions in %v", body)
	item, ok := items[0].(map[string]any)
	s.Require().True(ok, "transactions[0] is not an object: %v", items[0])

	return item
}

// recurrenceAttributes returns the attributes of the recurrence id on f, read through the API, or nil if it does not
// exist.
func (s *RecurrencesSuite) recurrenceAttributes(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/recurrences/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// recurrenceTitles returns the titles of all recurrences on f, read through the API.
func (s *RecurrencesSuite) recurrenceTitles(f *firefly) []string {
	s.T().Helper()

	recurrences := s.apiAll(f, "/v1/recurrences", nil)
	titles := make([]string, 0, len(recurrences))
	for _, item := range recurrences {
		titles = append(titles, s.str(item, "attributes", "title"))
	}

	return titles
}

// recurrenceTransactionID returns the id of the first transaction of the recurrence id on f, read through the API; an
// update names the transactions it keeps by these ids.
func (s *RecurrencesSuite) recurrenceTransactionID(f *firefly, id string) string {
	s.T().Helper()

	transactions := s.items(s.recurrenceAttributes(f, id), "transactions")
	s.Require().NotEmpty(transactions, "recurrence %s has no transaction", id)

	return s.str(transactions[0], "id")
}

// trigger creates the transaction of the occurrence date (YYYY-MM-DD) of the recurrence id on f through the API, not
// the CLI, and returns the ids of the transaction groups the server created.
func (s *RecurrencesSuite) trigger(f *firefly, id, date string) []string {
	s.T().Helper()

	// The body is only there for the Content-Type header, without which the server answers 415.
	status, res := s.api(f, http.MethodPost, "/v1/recurrences/"+id+"/trigger?date="+date, "{}")
	s.Require().Equal(http.StatusOK, status, "trigger recurrence %s on %s: %v", id, date, res)

	return s.ids(s.items(res, "data"))
}

// storeWithout runs `recurrences store` with the body, which leaves out a field that the spec requires, and returns the
// attributes of the stored recurrence, read through the API.
func (s *RecurrencesSuite) storeWithout(f *firefly, body map[string]any) any {
	s.T().Helper()

	stored := s.requireJSON(s.runWith(f, cliInput{stdin: s.jsonBody(body)}, "recurrences", "store"))
	attributes := s.recurrenceAttributes(f, s.str(stored, "data", "id"))
	s.Require().Equal(body["title"], s.str(attributes, "title"), "the recurrence must exist")

	return attributes
}

// TestStoreWithout covers the fields that the spec requires and the server does not.
func (s *RecurrencesSuite) TestStoreWithout() {
	shared := s.env.shared

	s.Run("store leaves out the moment of a daily repetition", func() {
		body := s.cliRecurrence(shared, newRecurrenceTitle())
		body["repetitions"] = []any{map[string]any{"type": "daily"}}

		repetitions := s.items(s.storeWithout(shared, body), "repetitions")

		s.Require().Len(repetitions, 1)
		s.Equal("daily", s.str(repetitions[0], "type"))
		s.Empty(s.str(repetitions[0], "moment"))
	})

	s.Run("store leaves out the source_id of a deposit", func() {
		body := s.cliRecurrence(shared, newRecurrenceTitle())
		body["type"] = "deposit"
		transaction := s.first(body)
		transaction["destination_id"] = transaction["source_id"]
		delete(transaction, "source_id")

		transactions := s.items(s.storeWithout(shared, body), "transactions")

		s.Require().Len(transactions, 1)
		s.Equal(transaction["destination_id"], s.str(transactions[0], "destination_id"))
		s.Equal("Cash account", s.str(transactions[0], "source_type"))
	})

	s.Run("store leaves out the destination_id of a withdrawal", func() {
		body := s.cliRecurrence(shared, newRecurrenceTitle())
		transaction := s.first(body)
		delete(transaction, "destination_id")

		transactions := s.items(s.storeWithout(shared, body), "transactions")

		s.Require().Len(transactions, 1)
		s.Equal(transaction["source_id"], s.str(transactions[0], "source_id"))
		s.Equal("Cash account", s.str(transactions[0], "destination_type"))
	})
}

func (s *RecurrencesSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		title := newRecurrenceTitle()
		body := s.cliRecurrence(shared, title)

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "recurrences", "store"))

		s.Equal("recurrences", s.str(stored, "data", "type"))
		s.Equal(title, s.str(stored, "data", "attributes", "title"))
		s.Equal("withdrawal", s.str(stored, "data", "attributes", "type"))
		transactions := s.items(stored, "data", "attributes", "transactions")
		s.Require().NotEmpty(transactions)
		s.Equal(s.first(body)["destination_id"], s.str(transactions[0], "destination_id"))
		s.Equal(title, s.str(s.recurrenceAttributes(shared, s.str(stored, "data", "id")), "title"),
			"the recurrence must exist")
	})

	s.Run("a recurrence without repetitions is rejected with the field message", func() {
		body := s.cliRecurrence(shared, newRecurrenceTitle())
		delete(body, "repetitions")

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "recurrences", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: Need at least one repetition\.\n`+
			`  repetitions: Need at least one repetition\.$`)
	})

	s.Run("a taken title is rejected with the field message", func() {
		_, taken := s.storeRecurrence(shared)

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(s.cliRecurrence(shared, taken))}, "recurrences", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This name is already in use\.\n`+
			`  title: This name is already in use\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		titles := []string{newRecurrenceTitle(), newRecurrenceTitle(), newRecurrenceTitle()}
		var stdin strings.Builder
		for i, title := range titles {
			body := s.cliRecurrence(shared, title)
			if i == 1 {
				body["bogus"] = 1
			}
			stdin.WriteString(`{"body":` + s.jsonBody(body) + "}\n")
		}

		res := s.runWith(shared, cliInput{stdin: stdin.String()}, "recurrences", "store", "--batch")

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
		stored := s.recurrenceTitles(shared)
		s.Contains(stored, titles[0])
		s.NotContains(stored, titles[1], "the recurrence of the invalid line must not exist")
		s.Contains(stored, titles[2])
	})
}

func (s *RecurrencesSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the recurrence by id", func() {
		id, title := s.storeRecurrence(shared)

		got := s.requireJSON(s.run(shared, "recurrences", "get", id))

		s.Equal("recurrences", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(title, s.str(got, "data", "attributes", "title"))
		repetitions := s.items(got, "data", "attributes", "repetitions")
		s.Require().NotEmpty(repetitions)
		s.Equal("monthly", s.str(repetitions[0], "type"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "recurrences", "get", unknownID))
	})
}

func (s *RecurrencesSuite) TestList() {
	shared := s.env.shared
	id, _ := s.storeRecurrence(shared)

	s.Run("list contains the own recurrence", func() {
		s.Contains(s.ids(s.allPages(shared, "recurrences", "list")), id)
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.storeRecurrence(shared)
		}

		s.requireSecondPage(shared, "recurrences")
	})
}

// TestListTransaction expects an error of the server: 6.7.23 filters this list by the recurrence only if the recurrence
// has transactions. Without any, it returns all transactions of the user.
func (s *RecurrencesSuite) TestListTransaction() {
	shared := s.env.shared
	id, _ := s.storeRecurrence(shared)
	created := s.trigger(shared, id, "2030-02-01")
	s.Require().NotEmpty(created, "the trigger of recurrence %s created no transaction", id)

	s.Run("list-transaction lists exactly the transactions that the own recurrence created", func() {
		s.ElementsMatch(created, s.ids(s.allPages(shared, "recurrences", "list-transaction", id)))
	})

	s.Run("list-transaction of a recurrence without transactions lists all transactions", func() {
		unused, _ := s.storeRecurrence(shared)

		all := s.ids(s.allPages(shared, "transactions", "list"))

		s.Contains(all, created[0])
		s.ElementsMatch(all, s.ids(s.allPages(shared, "recurrences", "list-transaction", unused)))
	})

	s.Run("list-transaction filters by date range and type", func() {
		out := s.allPages(shared, "recurrences", "list-transaction", "--start", "2000-01-01", "--end", "2000-01-31", id)
		s.NotContains(s.ids(out), created[0])

		deposits := s.allPages(shared, "recurrences", "list-transaction", "--type", "deposit", id)
		s.NotContains(s.ids(deposits), created[0])

		withdrawals := s.allPages(shared, "recurrences", "list-transaction", "--type", "withdrawal", id)
		s.ElementsMatch(created, s.ids(withdrawals))
	})

	s.Run("list-transaction of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "recurrences", "list-transaction", unknownID))
	})
}

func (s *RecurrencesSuite) TestTrigger() {
	shared := s.env.shared

	s.Run("trigger --date creates the transaction of the occurrence on that date", func() {
		id, title := s.storeRecurrence(shared)

		created := s.items(s.requireJSON(s.run(shared, "recurrences", "trigger", "--date", "2030-03-01", id)), "data")

		s.Require().NotEmpty(created, "trigger must create the transaction of the occurrence")
		for _, group := range created {
			s.Equal("transactions", s.str(group, "type"))
			splits := s.items(group, "attributes", "transactions")
			s.Require().NotEmpty(splits)
			s.Equal(title+" transaction", s.str(splits[0], "description"))
		}
		s.NotNil(s.apiData(shared, "/v1/transactions/"+s.str(created[0], "id")), "the transaction must exist")
	})

	s.Run("a second trigger of the same occurrence creates nothing", func() {
		id, _ := s.storeRecurrence(shared)
		s.trigger(shared, id, "2030-04-01")

		again := s.requireJSON(s.run(shared, "recurrences", "trigger", "--date", "2030-04-01", id))

		s.Empty(s.items(again, "data"), "the occurrence was already created")
	})

	s.Run("trigger of a date that is no occurrence creates nothing", func() {
		id, _ := s.storeRecurrence(shared)

		res := s.requireJSON(s.run(shared, "recurrences", "trigger", "--date", "2030-04-15", id))

		s.Empty(s.items(res, "data"))
	})

	s.Run("a date that is too early is rejected by the server", func() {
		id, _ := s.storeRecurrence(shared)

		res := s.run(shared, "recurrences", "trigger", "--date", "1970-01-01", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The date must be a date after 1970-01-02\.\n`+
			`  date: The date must be a date after 1970-01-02\.$`)
	})

	s.Run("trigger of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "recurrences", "trigger", "--date", "2030-02-01", unknownID))
	})
}

func (s *RecurrencesSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		id, _ := s.storeRecurrence(shared)
		title := newRecurrenceTitle()
		body := s.jsonBody(map[string]any{
			"title":        title,
			"transactions": []any{map[string]string{"id": s.recurrenceTransactionID(shared, id)}},
		})

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "recurrences", "update", id))

		s.Equal(title, s.str(updated, "data", "attributes", "title"))
		s.Equal(title, s.str(s.recurrenceAttributes(shared, id), "title"))
	})

	// The spec requires no field of RecurrenceUpdate, but 6.7.23 requires the transactions.
	s.Run("an update without transactions is rejected with the field message", func() {
		id, _ := s.storeRecurrence(shared)

		res := s.runWith(shared, cliInput{stdin: `{"title":"` + newRecurrenceTitle() + `"}`}, "recurrences", "update",
			id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: Need at least one transaction\.\n`+
			`  transactions: Need at least one transaction\.$`)
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		id, title := s.storeRecurrence(shared)
		got := s.requireJSON(s.run(shared, "recurrences", "get", id))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		attributes["title"] = newRecurrenceTitle()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "recurrences", "update", id)

		s.requireFailure(res, 2, `(?m)^error: usage error: -: invalid request: unknown fields: .*\bcreated_at\b`)
		s.Equal(title, s.str(s.recurrenceAttributes(shared, id), "title"), "the recurrence must be unchanged")

		// An update needs the transactions (docs/firefly-iii-api.md, "Required fields"):
		// jq '.data.attributes | {title, transactions: [.transactions[] | {id}]} | del(..|nulls)'
		stripped := s.withoutNulls(attributes, []string{"title"})
		transactions := s.items(attributes, "transactions")
		keep := make([]any, 0, len(transactions))
		for _, transaction := range transactions {
			keep = append(keep, map[string]any{"id": s.str(transaction, "id")})
		}
		stripped["transactions"] = keep
		res = s.runWith(shared, cliInput{stdin: s.jsonBody(stripped)}, "recurrences", "update", id)

		s.Equal(attributes["title"], s.str(s.requireJSON(res), "data", "attributes", "title"))
		s.Equal(attributes["title"], s.str(s.recurrenceAttributes(shared, id), "title"))
	})

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"title":"` + newRecurrenceTitle() + `"}`}, "recurrences", "update",
			unknownID)

		s.requireNotFound(res)
	})
}

// storeLinked stores a recurrence of two transactions, each with a budget, a category, a bill and a piggy bank, on f
// through the API, not the CLI, and returns its id.
func (s *RecurrencesSuite) storeLinked(f *firefly) string {
	s.T().Helper()

	account := s.storeAccount(f)
	body := recurrence(newRecurrenceTitle(), account, s.storeExpenseAccount(f))
	first := s.first(body)
	first["budget_id"], first["category_id"] = s.storeBudget(f), s.storeCategory(f)
	first["bill_id"], _ = s.storeBill(f, "bills", "2026-05-01")
	first["piggy_bank_id"] = s.storePiggyBank(f, account)
	second := maps.Clone(first)
	second["amount"] = "2"
	body["transactions"] = []any{first, second}

	return s.str(s.apiStore(f, "/v1/recurrences", s.jsonBody(body)), "id")
}

// linkField returns the field of an answer that holds the ID of the body field.
func (s *RecurrencesSuite) linkField(field string) string {
	if field == "bill_id" {
		return "subscription_id"
	}

	return field
}

// recurrenceRemovals returns [splitRemovals] and those of the piggy bank.
func recurrenceRemovals() []removal {
	return append(splitRemovals(), removal{"piggy_bank_id", ""}, removal{"piggy_bank_id", nil})
}

// TestIDs covers what the check of IDs must let through.
func (s *RecurrencesSuite) TestIDs() {
	shared := s.env.shared

	for _, test := range recurrenceRemovals() {
		s.Run("update removes a link: "+test.name(), func() {
			id := s.storeLinked(shared)
			before := s.items(s.recurrenceAttributes(shared, id), "transactions")
			s.Require().NotNil(s.field(before[0], s.linkField(test.field)))
			body := s.jsonBody(map[string]any{"transactions": []any{
				map[string]any{"id": s.str(before[0], "id"), test.field: test.value},
				map[string]any{"id": s.str(before[1], "id")},
			}})

			s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "recurrences", "update", id))

			after := s.items(s.recurrenceAttributes(shared, id), "transactions")
			s.Require().Len(after, 2)
			for _, field := range []string{"budget_id", "category_id", "subscription_id", "piggy_bank_id"} {
				if field == s.linkField(test.field) {
					s.Nil(s.field(after[0], field), field)
				} else {
					s.Equal(s.field(before[0], field), s.field(after[0], field), field)
				}
				s.Equal(s.field(before[1], field), s.field(after[1], field), "%s of the other transaction", field)
			}
		})

		s.Run("store without a link: "+test.name(), func() {
			body := s.cliRecurrence(shared, newRecurrenceTitle())
			s.first(body)[test.field] = test.value

			stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "recurrences", "store"))

			transactions := s.items(s.recurrenceAttributes(shared, s.str(stored, "data", "id")), "transactions")
			s.Nil(s.field(transactions[0], s.linkField(test.field)))
		})
	}

	s.Run("update adds a transaction with the ID 0", func() {
		id := s.storeLinked(shared)
		old := s.items(s.recurrenceAttributes(shared, id), "transactions")
		body := s.jsonBody(map[string]any{"transactions": []any{
			map[string]any{"id": s.str(old[0], "id")},
			map[string]any{"id": s.str(old[1], "id")},
			map[string]any{
				"id": "0", "description": "e2e added", "amount": "3",
				"source_id": s.str(old[0], "source_id"), "destination_id": s.str(old[0], "destination_id"),
			},
		}})

		s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "recurrences", "update", id))

		transactions := s.items(s.recurrenceAttributes(shared, id), "transactions")
		s.Len(transactions, 3)
		s.Subset(s.ids(transactions), s.ids(old), "the old transactions must still be there")
	})

	s.Run("update with an entry without ID changes the one transaction that no other entry names", func() {
		id := s.storeLinked(shared)
		old := s.items(s.recurrenceAttributes(shared, id), "transactions")
		body := s.jsonBody(map[string]any{"transactions": []any{
			map[string]any{"id": s.str(old[0], "id"), "description": "e2e named"},
			map[string]any{"description": "e2e without ID"},
		}})

		s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "recurrences", "update", id))

		transactions := s.items(s.recurrenceAttributes(shared, id), "transactions")
		s.Equal(s.ids(old), s.ids(transactions))
		s.Equal("e2e named", s.str(transactions[0], "description"))
		s.Equal("e2e without ID", s.str(transactions[1], "description"))
	})

	s.Run("update with an entry without ID adds a transaction and ignores the other changes on 6.7.23", func() {
		id := s.storeLinked(shared)
		old := s.items(s.recurrenceAttributes(shared, id), "transactions")
		body := s.jsonBody(map[string]any{"transactions": []any{
			map[string]any{"id": s.str(old[0], "id"), "description": "e2e ignored"},
			map[string]any{"id": s.str(old[1], "id")},
			map[string]any{
				"description": "e2e added", "amount": "3",
				"source_id": s.str(old[0], "source_id"), "destination_id": s.str(old[0], "destination_id"),
			},
		}})

		s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "recurrences", "update", id))

		transactions := s.items(s.recurrenceAttributes(shared, id), "transactions")
		s.Require().Len(transactions, 3)
		s.Equal(old, transactions[:2], "the old transactions must be unchanged")
		s.Equal("e2e added", s.str(transactions[2], "description"))
	})

	s.Run("update with only an entry without ID is rejected if there are two transactions", func() {
		id := s.storeLinked(shared)
		before := s.recurrenceAttributes(shared, id)

		res := s.runWith(shared, cliInput{stdin: `{"transactions":[{"amount":"3"}]}`}, "recurrences", "update", id)

		s.requireFailure(res, 1, `(?m)^  transactions\.0\.id: You need to submit this entry with an ID `)
		s.Equal(before, s.recurrenceAttributes(shared, id), "the recurrence must be unchanged")
	})

	// The flow of docs/scripting.md, get | jq | update, with every ID as get returns it, also null.
	s.Run("update takes the IDs of a get response", func() {
		id := s.storeLinked(shared)
		before := s.items(s.requireJSON(s.run(shared, "recurrences", "get", id)), "data", "attributes", "transactions")
		fields := []string{
			"id", "source_id", "destination_id", "currency_id", "foreign_currency_id", "budget_id", "category_id",
			"piggy_bank_id",
		}
		transactions := make([]any, 0, len(before))
		for _, transaction := range before {
			ids := map[string]any{"bill_id": s.field(transaction, "subscription_id"), "description": "e2e changed"}
			for _, field := range fields {
				ids[field] = s.field(transaction, field)
			}
			transactions = append(transactions, ids)
		}

		s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]any{"transactions": transactions})},
			"recurrences", "update", id))

		after := s.items(s.recurrenceAttributes(shared, id), "transactions")
		s.Require().Len(after, len(before))
		for i, transaction := range after {
			s.Equal("e2e changed", s.str(transaction, "description"))
			for _, field := range append(fields, "subscription_id") {
				s.Equal(s.field(before[i], field), s.field(transaction, field), field)
			}
		}
	})
}

func (s *RecurrencesSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own recurrence and prints nothing", func() {
		id, _ := s.storeRecurrence(shared)

		res := s.run(shared, "recurrences", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.recurrenceAttributes(shared, id), "the recurrence must be deleted")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "recurrences", "delete", unknownID))
	})
}
