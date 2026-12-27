//go:build e2e

package e2e_test

import (
	"net/http"
	"strings"
)

// recurrenceUpdateFields returns the body fields of `recurrences update`, the properties of RecurrenceUpdate in the
// spec, sorted by name as the operation help prints them.
func recurrenceUpdateFields() []string {
	return []string{
		"active", "apply_rules", "description", "first_date", "notes", "nr_of_repetitions", "repeat_until",
		"repetitions", "title", "transactions",
	}
}

// The values of the enums in the body of a recurrence, sorted by name as the CLI prints them.
const (
	recurrenceTypes = "deposit, transfer, withdrawal"
	repetitionTypes = "daily, monthly, ndom, weekly, yearly"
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

// first returns the first item of the array key of the body, a body built by [recurrence], to change its fields.
func (s *RecurrencesSuite) first(body map[string]any, key string) map[string]any {
	s.T().Helper()

	items, ok := body[key].([]any)
	s.Require().True(ok, "no %s in %v", key, body)
	item, ok := items[0].(map[string]any)
	s.Require().True(ok, "%s[0] is not an object: %v", key, items[0])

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
		transaction := s.first(body, "transactions")
		transaction["destination_id"] = transaction["source_id"]
		delete(transaction, "source_id")

		transactions := s.items(s.storeWithout(shared, body), "transactions")

		s.Require().Len(transactions, 1)
		s.Equal(transaction["destination_id"], s.str(transactions[0], "destination_id"))
		s.Equal("Cash account", s.str(transactions[0], "source_type"))
	})

	s.Run("store leaves out the destination_id of a withdrawal", func() {
		body := s.cliRecurrence(shared, newRecurrenceTitle())
		transaction := s.first(body, "transactions")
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
		s.Equal(s.first(body, "transactions")["destination_id"], s.str(transactions[0], "destination_id"))
		s.Equal(title, s.str(s.recurrenceAttributes(shared, s.str(stored, "data", "id")), "title"),
			"the recurrence must exist")
	})

	s.Run("store rejects an unknown nested body field with exit code 2 and sends nothing", func() {
		title := newRecurrenceTitle()
		body := s.cliRecurrence(shared, title)
		s.first(body, "transactions")["destination_name"] = "e2e shop"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "recurrences", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: transactions[0].destination_name")
		s.NotContains(s.recurrenceTitles(shared), title, "the recurrence must not exist")
	})

	s.Run("store rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		title := newRecurrenceTitle()
		body := s.cliRecurrence(shared, title)
		body["nr_of_repetitions"] = "3"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "recurrences", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: nr_of_repetitions: expected number, got string")
		s.NotContains(s.recurrenceTitles(shared), title, "the recurrence must not exist")
	})

	s.Run("store rejects a type outside the enum with exit code 2 and sends nothing", func() {
		title := newRecurrenceTitle()
		body := s.cliRecurrence(shared, title)
		body["type"] = "bogus"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "recurrences", "store")

		s.requireUsage(res, `error: usage error: -: invalid request: type: invalid value "bogus", expected one of `+
			recurrenceTypes)
		s.NotContains(s.recurrenceTitles(shared), title, "the recurrence must not exist")
	})

	s.Run("store rejects a nested repetition type outside the enum with exit code 2 and sends nothing", func() {
		title := newRecurrenceTitle()
		body := s.cliRecurrence(shared, title)
		s.first(body, "repetitions")["type"] = "fortnightly"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "recurrences", "store")

		s.requireUsage(res, `error: usage error: -: invalid request: repetitions[0].type: invalid value "fortnightly", `+
			"expected one of "+repetitionTypes)
		s.NotContains(s.recurrenceTitles(shared), title, "the recurrence must not exist")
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

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "recurrences", "get"),
			"error: usage error: recurrences get: missing argument <id>, see 'ff3 help recurrences get'")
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

	s.Run("a limit that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "recurrences", "list", "--limit", "many"),
			`error: usage error: recurrences list: --limit: invalid value "many", expected integer`)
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

	s.Run("a type outside the enum is a usage error that lists every value in spec order", func() {
		s.requireUsage(s.run(shared, "recurrences", "list-transaction", "--type", "bogus", id),
			`error: usage error: recurrences list-transaction: --type: invalid value "bogus", expected one of `+
				transactionTypeFilter)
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

	// Dates are not checked locally (docs/architecture.md, "Checks before sending"); the server rejects this one with
	// two messages on the same field, printed in the server's order.
	s.Run("a date that is not a date reaches the server, which rejects it", func() {
		id, _ := s.storeRecurrence(shared)

		res := s.run(shared, "recurrences", "trigger", "--date", "bogus", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The date is not a valid date\. `+
			`\(and 1 more error\)\n`+
			`  date: The date is not a valid date\.\n`+
			`  date: The date must be a date after 1970-01-02\.$`)
	})

	s.Run("trigger without --date is a usage error", func() {
		id, _ := s.storeRecurrence(shared)

		s.requireUsage(s.run(shared, "recurrences", "trigger", id),
			"error: usage error: recurrences trigger: missing flag --date, see 'ff3 help recurrences trigger'")
	})

	s.Run("trigger of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "recurrences", "trigger", "--date", "2030-02-01", unknownID))
	})

	s.Run("a flag after the id is an unexpected argument with a hint at the order", func() {
		id, _ := s.storeRecurrence(shared)

		s.requireUsage(s.run(shared, "recurrences", "trigger", id, "--date", "2030-02-01"),
			`error: usage error: recurrences trigger: unexpected argument "--date"; flags go before arguments, `+
				`see 'ff3 help recurrences trigger'`)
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

	s.Run("update rejects a nested field outside the enum with exit code 2 and sends nothing", func() {
		id, title := s.storeRecurrence(shared)
		body := `{"repetitions":[{"type":"fortnightly","moment":"1"}]}`

		res := s.runWith(shared, cliInput{stdin: body}, "recurrences", "update", id)

		s.requireUsage(res, `error: usage error: -: invalid request: repetitions[0].type: invalid value "fortnightly", `+
			"expected one of "+repetitionTypes)
		s.Equal(title, s.str(s.recurrenceAttributes(shared, id), "title"), "the recurrence must be unchanged")
	})

	// The server would repeat on March 2. It would also save 2027-13-01, and then fail to list any recurrence.
	s.Run("a yearly moment whose day does not exist exits 2 and sends nothing", func() {
		title := newRecurrenceTitle()
		body := s.cliRecurrence(shared, title)
		body["repetitions"] = []any{map[string]any{"type": "yearly", "moment": "2027-02-30"}}
		const line = `error: usage error: -: invalid request: repetitions[0].moment: invalid value "2027-02-30", ` +
			"this day does not exist"

		s.requireUsage(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "recurrences", "store"), line)
		s.NotContains(s.recurrenceTitles(shared), title, "the recurrence must not exist")

		id, _ := s.storeRecurrence(shared)
		before := s.recurrenceAttributes(shared, id)
		update := s.jsonBody(map[string]any{
			"repetitions":  body["repetitions"],
			"transactions": []any{map[string]any{"id": s.recurrenceTransactionID(shared, id)}},
		})

		s.requireUsage(s.runWith(shared, cliInput{stdin: update}, "recurrences", "update", id), line)
		s.Equal(before, s.recurrenceAttributes(shared, id), "the recurrence must be unchanged")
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

func (s *RecurrencesSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help recurrences lists the verbs of the group", func() {
		res := s.run(shared, "help", "recurrences")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{"delete", "get", "list", "list-transaction", "store", "trigger", "update"} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("help recurrences trigger lists the path argument and the required date flag", func() {
		s.requireOperationHelp(s.run(shared, "help", "recurrences", "trigger"), operationHelp{
			usage:   "Usage: ff3 [global flags] recurrences trigger [flags] <id>",
			args:    []string{"<id>"},
			flags:   []helpFlag{{entry: "--date string", required: true}, batchFlag()},
			changes: true,
		})
	})

	s.Run("help recurrences list-transaction lists the flags with the values of the type enum", func() {
		s.requireOperationHelp(s.run(shared, "help", "recurrences", "list-transaction"), operationHelp{
			usage: "Usage: ff3 [global flags] recurrences list-transaction [flags] <id>",
			args:  []string{"<id>"},
			flags: []helpFlag{
				{entry: "--limit integer"},
				{entry: "--page integer"},
				{entry: "--start string"},
				{entry: "--end string"},
				{entry: "--type string", oneOf: transactionTypeFilter},
				batchFlag(),
			},
		})
	})

	s.Run("help recurrences store lists the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "recurrences", "store"), operationHelp{
			usage: "Usage: ff3 [global flags] recurrences store [flags] [input...]",
			flags: []helpFlag{batchFlag()},
			body: []string{
				"active", "apply_rules", "description", "first_date", "notes", "nr_of_repetitions", "repeat_until",
				"repetitions", "title", "transactions", "type",
			},
		})
	})

	s.Run("help recurrences update lists the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "recurrences", "update"), operationHelp{
			usage: "Usage: ff3 [global flags] recurrences update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body:  recurrenceUpdateFields(),
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "recurrences", "frob"),
			`error: usage error: unknown command "recurrences frob", see 'ff3 help recurrences'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "recurrences"),
			"error: usage error: no command given, see 'ff3 help recurrences'")
	})
}
