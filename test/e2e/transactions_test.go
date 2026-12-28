//go:build e2e

package e2e_test

import (
	"encoding/json"
	"maps"
	"regexp"
	"strconv"
	"strings"
)

// TransactionsSuite covers the transactions group. Transactions belong to the owner, whom all suites share, so every
// test books on asset accounts it created itself, with a unique description, and lists are only searched for the own
// transaction groups.
type TransactionsSuite struct {
	groupSuite
}

// transaction returns the attributes of the transaction group id on f, read through the API, or nil if it does not
// exist.
func (s *TransactionsSuite) transaction(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/transactions/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// accountDescriptions returns the descriptions of all splits booked on the account id on f, read through the API.
func (s *TransactionsSuite) accountDescriptions(f *firefly, id string) []string {
	s.T().Helper()

	var descriptions []string
	for _, group := range s.apiAll(f, "/v1/accounts/"+id+"/transactions", nil) {
		for _, split := range s.items(group, "attributes", "transactions") {
			descriptions = append(descriptions, s.str(split, "description"))
		}
	}

	return descriptions
}

// firstSplit returns the first split of the transaction group document doc, a CLI or API answer.
func (s *TransactionsSuite) firstSplit(doc any) any {
	s.T().Helper()

	splits := s.items(doc, "data", "attributes", "transactions")
	s.Require().NotEmpty(splits, "no split in %v", doc)

	return splits[0]
}

// bodySplit returns the first split of the transaction body, a request body built by [withdrawal], for changing it.
func (s *TransactionsSuite) bodySplit(body map[string]any) map[string]any {
	s.T().Helper()

	splits, ok := body["transactions"].([]any)
	s.Require().True(ok, "no splits in %v", body)
	split, ok := splits[0].(map[string]any)
	s.Require().True(ok, "split is not an object: %v", splits[0])

	return split
}

func (s *TransactionsSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		account := s.storeAccount(shared)
		description := "e2e store " + randomSuffix()
		body := s.jsonBody(withdrawal(account, description, "2026-05-03", "12.34"))

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "store"))

		s.Equal("transactions", s.str(stored, "data", "type"))
		split := s.firstSplit(stored)
		s.Equal(description, s.str(split, "description"))
		s.Equal("withdrawal", s.str(split, "type"))
		s.Equal(account, s.str(split, "source_id"))
		s.equalDecimal("12.34", s.str(split, "amount"))
		s.NotNil(s.transaction(shared, s.str(stored, "data", "id")), "the transaction must exist")
	})

	s.Run("store sends one request per input in order, files and - for stdin", func() {
		account := s.storeAccount(shared)
		descriptions := []string{"e2e first " + randomSuffix(), "e2e piped " + randomSuffix(), "e2e last " + randomSuffix()}
		in := cliInput{
			stdin: s.jsonBody(withdrawal(account, descriptions[1], "2026-05-03", "2")),
			files: map[string]string{
				"first.json": s.jsonBody(withdrawal(account, descriptions[0], "2026-05-03", "1")),
				"last.json":  s.jsonBody(withdrawal(account, descriptions[2], "2026-05-03", "3")),
			},
		}

		res := s.runWith(shared, in, "transactions", "store", inputPath("first.json"), "-", inputPath("last.json"))

		stored := s.requireJSONStream(res)
		s.Require().Len(stored, 3, res.stdout)
		for i, description := range descriptions {
			s.Equal(description, s.str(s.firstSplit(stored[i]), "description"))
		}
	})

	s.Run("store rejects unknown fields at every level with exit code 2 and sends nothing", func() {
		account := s.storeAccount(shared)
		description := "e2e unknown " + randomSuffix()
		body := withdrawal(account, description, "2026-05-03", "1")
		body["bogus"] = 1
		s.bodySplit(body)["foo"] = "bar"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "transactions", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: bogus, transactions[0].foo")
		s.NotContains(s.accountDescriptions(shared, account), description, "the transaction must not exist")
	})

	// Duplicates are reported before unknown fields, so the doubled unknown one is a duplicate.
	s.Run("store rejects duplicate fields at every level with exit code 2 and sends nothing", func() {
		account := s.storeAccount(shared)
		description := "e2e duplicate " + randomSuffix()
		body := withdrawal(account, description, "2026-05-03", "1")
		body["group_title"] = description
		stdin := strings.Replace(s.jsonBody(body), "{", `{"bogus":1,"bogus":2,"group_title":"e2e other",`, 1)
		stdin = strings.Replace(stdin, `"amount":"1"`, `"amount":"1","amount":"2"`, 1)

		res := s.runWith(shared, cliInput{stdin: stdin}, "transactions", "store")

		s.requireUsage(res,
			"error: usage error: -: invalid request: duplicate fields: bogus, group_title, transactions[0].amount")
		s.NotContains(s.accountDescriptions(shared, account), description, "the transaction must not exist")
	})

	s.Run("store leaves out the description of a split, which the spec requires, if another split has one", func() {
		account := s.storeAccount(shared)
		description := "e2e described " + randomSuffix()
		body := withdrawal(account, description, "2026-05-03", "1")
		body["group_title"] = "e2e splits " + randomSuffix()
		second := maps.Clone(s.bodySplit(body))
		second["amount"] = "2"
		delete(second, "description")
		body["transactions"] = append(s.items(body, "transactions"), second)

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "transactions", "store"))

		descriptions := map[string]string{}
		for _, split := range s.items(s.transaction(shared, s.str(stored, "data", "id")), "transactions") {
			descriptions[s.decimal(s.str(split, "amount"))] = s.str(split, "description")
		}
		s.Equal(map[string]string{s.decimal("1"): description, s.decimal("2"): "(empty description)"}, descriptions)
	})

	s.Run("a split without description is rejected with the field message", func() {
		account := s.storeAccount(shared)
		body := withdrawal(account, "e2e rejected "+randomSuffix(), "2026-05-03", "1")
		delete(s.bodySplit(body), "description")

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "transactions", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The description field is required\.\n`+
			`  transactions\.0\.description: The description field is required\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		account := s.storeAccount(shared)
		descriptions := []string{"e2e batch " + randomSuffix(), "e2e batch " + randomSuffix(), "e2e batch " + randomSuffix()}
		var stdin strings.Builder
		for i, description := range descriptions {
			body := withdrawal(account, description, "2026-05-03", strconv.Itoa(i+1))
			if i == 1 {
				s.bodySplit(body)["bogus"] = true
			}
			stdin.WriteString(s.jsonBody(map[string]any{"body": body}) + "\n")
		}

		res := s.runWith(shared, cliInput{stdin: stdin.String()}, "transactions", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(descriptions[i], s.str(s.firstSplit(s.decodeJSON(lines[i].Body)), "description"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: transactions[0].bogus", lines[1].Error)
		booked := s.accountDescriptions(shared, account)
		s.Contains(booked, descriptions[0])
		s.NotContains(booked, descriptions[1], "the transaction of the invalid line must not exist")
		s.Contains(booked, descriptions[2])
	})
}

func (s *TransactionsSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the transaction group by id", func() {
		description := "e2e get " + randomSuffix()
		group, journal := s.storeTransaction(shared, withdrawal(s.storeAccount(shared), description, "2026-05-03", "4.5"))

		got := s.requireJSON(s.run(shared, "transactions", "get", group))

		s.Equal("transactions", s.str(got, "data", "type"))
		s.Equal(group, s.str(got, "data", "id"))
		split := s.firstSplit(got)
		s.Equal(journal, s.str(split, "transaction_journal_id"))
		s.Equal(description, s.str(split, "description"))
		s.equalDecimal("4.5", s.str(split, "amount"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "transactions", "get", unknownID), 1, `(?m)^error: firefly api: not found: `)
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "transactions", "get"),
			"error: usage error: transactions get: missing argument <id>, see 'ff3 help transactions get'")
	})
}

func (s *TransactionsSuite) TestList() {
	shared := s.env.shared
	group, _ := s.storeTransaction(shared,
		withdrawal(s.storeAccount(shared), "e2e list "+randomSuffix(), "2026-08-14", "1"))

	s.Run("list contains the own transaction", func() {
		s.Contains(s.ids(s.allPages(shared, "transactions", "list")), group)
	})

	s.Run("list filters by date range and type", func() {
		in := s.allPages(shared, "transactions", "list", "--start", "2026-08-14", "--end", "2026-08-14", "--type",
			"withdrawal")
		s.Contains(s.ids(in), group)

		out := s.allPages(shared, "transactions", "list", "--start", "2026-08-15", "--end", "2026-08-31")
		s.NotContains(s.ids(out), group)

		deposits := s.allPages(shared, "transactions", "list", "--start", "2026-08-14", "--end", "2026-08-14",
			"--type", "deposit")
		s.NotContains(s.ids(deposits), group)
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.storeTransaction(shared, withdrawal(s.storeAccount(shared), "e2e page "+randomSuffix(), "2026-08-15", "1"))
		}

		s.requireSecondPage(shared, "transactions")
	})
}

// TestUnreadableDates covers the commands that ignore a date the server cannot read (docs/known-limits.md, "Ignored
// filters"). ff3 cannot refuse such a date: the server also reads "tomorrow", and only PHP knows what is a date.
func (s *TransactionsSuite) TestUnreadableDates() {
	shared := s.env.shared
	account := s.storeAccount(shared)
	group, _ := s.storeTransaction(shared, withdrawal(account, "e2e date "+randomSuffix(), "2026-08-14", "1"))

	s.Run("list ignores a start date that it cannot read on 6.7.23", func() {
		s.NotContains(s.ids(s.allPages(shared, "transactions", "list", "--start", "2030-01-01")), group)
		s.Contains(s.ids(s.allPages(shared, "transactions", "list", "--start", "nonsense")), group)
	})

	s.Run("list --batch ignores a start date that it cannot read on 6.7.23", func() {
		stdin := `{"query":{"start":"nonsense","end":"2026-08-14","limit":1000}}` + "\n"

		lines := s.batch(s.runWith(shared, cliInput{stdin: stdin}, "transactions", "list", "--batch"))

		s.Require().Len(lines, 1)
		s.Equal("ok", lines[0].Result)
		s.Contains(s.ids(s.items(s.decodeJSON(lines[0].Body), "data")), group)
	})

	s.Run("list reads dates in other notations", func() {
		for _, start := range []string{"1 January 2030", "2030-01-01T00:00:00+02:00", "tomorrow"} {
			s.NotContains(s.ids(s.allPages(shared, "transactions", "list", "--start", start)), group, start)
		}
	})

	budget := s.storeBudget(shared)
	category := s.str(s.apiStore(shared, "/v1/categories", `{"name":"e2e category `+randomSuffix()+`"}`), "id")
	tagName := "e2e tag " + randomSuffix()
	tag := s.str(s.apiStore(shared, "/v1/tags", `{"tag":"`+tagName+`"}`), "id")
	recurrence, _ := s.storeRecurrence(shared)
	s.storeBudgetLimit(shared, budget, "2026-08-01", "2026-08-31", "20")
	s.apiStore(shared, "/v1/transactions", s.jsonBody(map[string]any{"transactions": []any{map[string]any{
		"type": "withdrawal", "description": "e2e filed", "date": "2026-08-14", "amount": "1", "source_id": account,
		"destination_name": "e2e filed shop", "budget_id": budget, "category_id": category, "tags": []string{tagName},
	}}}))
	for _, args := range [][]string{
		{"budgets", "list"},
		{"budgets", "get", budget},
		{"budgets", "list-limit", budget},
		{"budgets", "list-transaction", budget},
		{"budgets", "list-transaction-without-budget"},
		{"categories", "get", category},
		{"categories", "list-transaction", category},
		{"currencies", "list-budget-limit", "EUR"},
		{"currencies", "list-transaction", "EUR"},
		{"link-types", "list-transaction", "1"},
		{"recurrences", "list-transaction", recurrence},
		{"tags", "list-transaction", tag},
	} {
		s.Run(args[0]+" "+args[1]+" ignores dates that it cannot read on 6.7.23", func() {
			dated := append([]string{args[0], args[1], "--start", "nonsense", "--end", "nonsense"}, args[2:]...)

			want := s.field(s.requireJSON(s.run(shared, args...)), "data")
			s.NotEmpty(want)
			s.Equal(want, s.field(s.requireJSON(s.run(shared, dated...)), "data"))
		})
	}

	s.Run("currencies list-account ignores a date that it cannot read on 6.7.23", func() {
		want := s.ids(s.allPages(shared, "currencies", "list-account", "EUR"))

		s.Equal(want, s.ids(s.allPages(shared, "currencies", "list-account", "--date", "nonsense", "EUR")))
	})

	s.Run("insight expense-total reports a date that it cannot read", func() {
		res := s.run(shared, "insight", "expense-total", "--start", "nonsense", "--end", "2030-12-31")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The start is not a valid date\.`)
	})
}

// TestMissingDays covers dates that start with YYYY-MM-DD and whose day does not exist. The server would ignore them or
// read them as another day.
func (s *TransactionsSuite) TestMissingDays() {
	shared := s.env.shared

	for _, in := range []struct {
		command     [2]string
		flag, value string
		others      []string
	}{
		{[2]string{"transactions", "list"}, "--start", "2026-02-30", nil},
		{[2]string{"transactions", "list"}, "--end", "2026-13-01", nil},
		{[2]string{"insight", "expense-total"}, "--start", "2026-04-31", []string{"--end", "2026-12-31"}},
		{[2]string{"currencies", "list-account"}, "--date", "2025-02-29", []string{"EUR"}},
		{[2]string{"autocomplete", "get-accounts"}, "--date", "2026-01-00", nil},
		{[2]string{"transactions", "list"}, "--start", "2026-02-30T10:00:00+01:00", nil},
		{[2]string{"transactions", "list"}, "--start", "2026-02-30Z", nil},
	} {
		command := strings.Join(in.command[:], " ")
		s.Run(command+" "+in.flag+" "+in.value+" is a usage error", func() {
			args := append([]string{in.command[0], in.command[1], in.flag, in.value}, in.others...)

			s.requireUsage(s.run(shared, args...), "error: usage error: "+command+": "+in.flag+`: invalid value "`+
				in.value+`", this day does not exist`)
		})
	}

	s.Run("list --batch reports a day that does not exist as invalid and sends the other lines", func() {
		stdin := `{"query":{"start":"2026-02-30"}}` + "\n" + `{"query":{"start":"2028-02-29"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "transactions", "list", "--batch")

		s.Require().Equal(1, res.exitCode, res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 2)
		s.Equal("invalid", lines[0].Result)
		s.Equal(`query start: invalid value "2026-02-30", this day does not exist`, lines[0].Error)
		s.Equal("ok", lines[1].Result)
	})
}

// TestMissingDaysInBody covers a date whose day does not exist in a body. The server would book the transaction on
// another day or today, and report success.
func (s *TransactionsSuite) TestMissingDaysInBody() {
	shared := s.env.shared
	account := s.storeAccount(shared)
	const reason = ", this day does not exist"

	s.Run("store exits 2 and sends nothing", func() {
		for _, date := range []string{"2026-02-30", "2026-13-01", " 2026-02-30", "2026-02-30T10:00:00+01:00", "2026-02-30Z"} {
			description := "e2e missing day " + randomSuffix()
			body := s.jsonBody(withdrawal(account, description, date, "1"))

			res := s.runWith(shared, cliInput{stdin: body}, "transactions", "store")

			s.requireUsage(res, `error: usage error: -: invalid request: transactions[0].date: invalid value "`+date+`"`+reason)
			s.NotContains(s.accountDescriptions(shared, account), description, "the transaction must not exist")
		}
	})

	s.Run("store finds the date in the second split", func() {
		description := "e2e missing day " + randomSuffix()
		body := withdrawal(account, description, "2026-05-03", "1")
		second := s.bodySplit(withdrawal(account, description, "2026-02-30", "2"))
		body["transactions"] = []any{s.bodySplit(body), second}
		body["group_title"] = description

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "transactions", "store")

		s.requireUsage(res, `error: usage error: -: invalid request: transactions[1].date: invalid value "2026-02-30"`+reason)
		s.NotContains(s.accountDescriptions(shared, account), description, "no split must exist")
	})

	s.Run("update exits 2 and leaves the transaction unchanged", func() {
		group, journal := s.storeTransaction(shared,
			withdrawal(account, "e2e missing day "+randomSuffix(), "2026-05-03", "1"))
		before := s.transaction(shared, group)
		body := s.jsonBody(map[string]any{"transactions": []any{
			map[string]any{"transaction_journal_id": journal, "description": "e2e changed"},
			map[string]any{"date": "2026-02-30"},
		}})

		res := s.runWith(shared, cliInput{stdin: body}, "transactions", "update", group)

		s.requireUsage(res, `error: usage error: -: invalid request: transactions[1].date: invalid value "2026-02-30"`+reason)
		s.Equal(before, s.transaction(shared, group))
	})

	s.Run("store --batch reports the line as invalid and sends the other one", func() {
		wrong, right := "e2e missing day "+randomSuffix(), "e2e right day "+randomSuffix()
		stdin := s.jsonBody(map[string]any{"body": withdrawal(account, wrong, "2026-02-30", "1")}) + "\n" +
			s.jsonBody(map[string]any{"body": withdrawal(account, right, "2026-05-03", "1")}) + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "transactions", "store", "--batch")

		s.Require().Equal(1, res.exitCode, res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 2)
		s.Equal("invalid", lines[0].Result)
		s.Equal(`transactions[0].date: invalid value "2026-02-30"`+reason, lines[0].Error)
		s.Equal("ok", lines[1].Result)
		descriptions := s.accountDescriptions(shared, account)
		s.NotContains(descriptions, wrong)
		s.Contains(descriptions, right)
	})

	s.Run("store takes existing days, other notations and any text", func() {
		for date, want := range map[string]string{
			"2028-02-29": "2028-02-29", "2026-06-01T10:00:00+02:00": "2026-06-01", "1 June 2026": "2026-06-01",
		} {
			body := withdrawal(account, "2026-02-30", date, "1")
			s.bodySplit(body)["notes"] = "2026-02-30"

			split := s.firstSplit(s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "transactions", "store")))

			s.Equal("2026-02-30", s.str(split, "description"))
			s.Equal("2026-02-30", s.str(split, "notes"))
			s.Equal(want, s.str(split, "date")[:len(want)])
		}
	})
}

func (s *TransactionsSuite) TestListAttachment() {
	shared := s.env.shared

	s.Run("list-attachment contains the attachment of the own transaction", func() {
		group, journal := s.storeTransaction(shared,
			withdrawal(s.storeAccount(shared), "e2e attachment "+randomSuffix(), "2026-05-03", "1"))
		attachment := s.storeAttachment(shared, "TransactionJournal", journal)

		s.Contains(s.ids(s.allPages(shared, "transactions", "list-attachment", group)), attachment)
	})

	s.Run("list-attachment of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "transactions", "list-attachment", unknownID), 1,
			`(?m)^error: firefly api: not found: `)
	})
}

func (s *TransactionsSuite) TestListEvent() {
	shared := s.env.shared

	s.Run("list-event contains the piggy bank event of a transfer into the own piggy bank", func() {
		saving, source := s.storeAccount(shared), s.storeAccount(shared)
		piggy, err := strconv.Atoi(s.storePiggyBank(shared, saving))
		s.Require().NoError(err)
		group, journal := s.storeTransaction(shared, map[string]any{"transactions": []any{map[string]any{
			"type":           "transfer",
			"description":    "e2e piggy bank " + randomSuffix(),
			"date":           "2026-05-03",
			"amount":         "3",
			"source_id":      source,
			"destination_id": saving,
			"piggy_bank_id":  piggy,
		}}})

		events := s.allPages(shared, "transactions", "list-event", group)

		journals := make([]string, 0, len(events))
		for _, event := range events {
			journals = append(journals, s.str(event, "attributes", "transaction_journal_id"))
		}
		s.Contains(journals, journal)
	})

	s.Run("list-event of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "transactions", "list-event", unknownID), 1,
			`(?m)^error: firefly api: not found: `)
	})
}

func (s *TransactionsSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		group, journal := s.storeTransaction(shared,
			withdrawal(s.storeAccount(shared), "e2e update "+randomSuffix(), "2026-05-03", "1"))
		description := "e2e updated " + randomSuffix()
		body := s.jsonBody(map[string]any{"transactions": []any{
			map[string]any{"transaction_journal_id": journal, "description": description},
		}})

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "update", group))

		s.Equal(description, s.str(s.firstSplit(updated), "description"))
		s.Equal(description, s.str(s.items(s.transaction(shared, group), "transactions")[0], "description"))
	})

	s.Run("update of the unstripped attributes of a get response exits 2 and sends nothing", func() {
		description := "e2e unstripped " + randomSuffix()
		group, _ := s.storeTransaction(shared, withdrawal(s.storeAccount(shared), description, "2026-05-03", "1"))
		got := s.requireJSON(s.run(shared, "transactions", "get", group))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		attributes["group_title"] = "e2e renamed " + randomSuffix()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "transactions", "update", group)

		s.requireFailure(res, 2, `(?m)^error: usage error: -: invalid request: unknown fields: `)
		for _, field := range []string{"created_at", "transactions[0].source_balance_after", "transactions[0].user", "user"} {
			s.Regexp(`(?m)^error: usage error: -: invalid request: unknown fields: (.*, )?`+regexp.QuoteMeta(field)+`(, |$)`,
				res.stderr)
		}
		s.Nil(s.field(s.transaction(shared, group), "group_title"), "the transaction must be unchanged")
	})

	s.Run("help lists the path argument, the flags and the body fields that update accepts", func() {
		s.requireOperationHelp(s.run(shared, "help", "transactions", "update"), operationHelp{
			usage: "Usage: ff3 [global flags] transactions update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body:  []string{"apply_rules", "fire_webhooks", "group_title", "transactions"},
		})
	})

	s.Run("update of an unknown id is not found", func() {
		body := `{"transactions":[{"description":"e2e ` + randomSuffix() + `"}]}`

		s.requireFailure(s.runWith(shared, cliInput{stdin: body}, "transactions", "update", unknownID), 1,
			`(?m)^error: firefly api: not found: `)
	})
}

// location returns the fields of a split that set its location; nil values remove it.
func location(latitude, longitude, zoomLevel any) map[string]any {
	return map[string]any{"latitude": latitude, "longitude": longitude, "zoom_level": zoomLevel}
}

// storeLocated creates a transaction with one withdrawal split per item of locations on f through the API, not the CLI.
// The splits have the descriptions "split 1", "split 2" and so on. It returns the id of the transaction and the journal
// ids of the splits by description.
func (s *TransactionsSuite) storeLocated(f *firefly, locations ...map[string]any) (string, map[string]string) {
	s.T().Helper()

	group := s.apiStore(f, "/v1/transactions", s.jsonBody(s.located(f, locations...)))
	journals := map[string]string{}
	for _, split := range s.items(group, "attributes", "transactions") {
		journals[s.str(split, "description")] = s.str(split, "transaction_journal_id")
	}

	return s.str(group, "id"), journals
}

// located returns the body of the transaction that [TransactionsSuite.storeLocated] creates.
func (s *TransactionsSuite) located(f *firefly, locations ...map[string]any) map[string]any {
	s.T().Helper()

	account := s.storeAccount(f)
	splits := make([]any, 0, len(locations))
	for i, fields := range locations {
		body := s.withSplit(withdrawal(account, "split "+strconv.Itoa(i+1), "2026-05-03", "1"), fields)
		splits = append(splits, s.bodySplit(body))
	}

	return map[string]any{"group_title": "e2e location " + randomSuffix(), "transactions": splits}
}

// requireLocations requires that the splits of the transaction id on f, read through the API, have the locations want
// by description, with the numbers as the server writes them.
func (s *TransactionsSuite) requireLocations(f *firefly, id string, want map[string]map[string]any) {
	s.T().Helper()

	got := map[string]map[string]any{}
	for _, split := range s.items(s.transaction(f, id), "transactions") {
		got[s.str(split, "description")] = location(s.field(split, "latitude"), s.field(split, "longitude"),
			s.field(split, "zoom_level"))
	}
	s.Require().Equal(want, got, "locations of transaction %s", id)
}

// TestStoreLocation covers the location of new splits. The spec has the fields only in the answer, the overlay adds
// them to the body.
func (s *TransactionsSuite) TestStoreLocation() {
	shared := s.env.shared
	none := location(nil, nil, nil)

	s.Run("store sets the location of each split", func() {
		body := s.jsonBody(s.located(shared, location(52.5, 13.25, 10), nil, location(-1.5, -2.5, 3)))

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "store"))

		s.requireLocations(shared, s.str(stored, "data", "id"), map[string]map[string]any{
			"split 1": location(json.Number("52.5"), json.Number("13.25"), json.Number("10")),
			"split 2": none,
			"split 3": location(json.Number("-1.5"), json.Number("-2.5"), json.Number("3")),
		})
	})

	s.Run("store rejects a latitude above 90 with the field message", func() {
		body := s.jsonBody(s.located(shared, location(91, 13.25, 10)))

		res := s.runWith(shared, cliInput{stdin: body}, "transactions", "store")

		s.requireFailure(res, 1,
			`(?m)^error: firefly api: rejected: The transactions\.0\.latitude may not be greater than 90\.\n`+
				`  transactions\.0\.latitude: The transactions\.0\.latitude may not be greater than 90\.$`)
	})

	s.Run("store refuses a latitude that is not a number with exit code 2", func() {
		body := s.jsonBody(s.located(shared, location("52.5", 13.25, 10)))

		s.requireUsage(s.runWith(shared, cliInput{stdin: body}, "transactions", "store"),
			"error: usage error: -: invalid request: transactions[0].latitude: expected number, got string")
	})

	s.Run("store ignores a location without zoom_level on 6.7.23", func() {
		body := s.jsonBody(s.located(shared, map[string]any{"latitude": 52.5, "longitude": 13.25}))

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "store"))

		s.requireLocations(shared, s.str(stored, "data", "id"), map[string]map[string]any{"split 1": none})
	})
}

// TestUpdateLocation covers the location of existing splits.
func (s *TransactionsSuite) TestUpdateLocation() {
	shared := s.env.shared
	none := location(nil, nil, nil)
	first := location(json.Number("1.5"), json.Number("2.5"), json.Number("3"))
	second := location(json.Number("4.5"), json.Number("5.5"), json.Number("6"))
	changed := location(json.Number("10.5"), json.Number("20.5"), json.Number("7"))

	for name, tc := range map[string]struct {
		// stored is the location of the second split before the update, fields is what the update sends for this split.
		stored, fields, want map[string]any
	}{
		"sets a location":             {stored: nil, fields: changed, want: changed},
		"changes a location":          {stored: second, fields: changed, want: changed},
		"with null values removes it": {stored: second, fields: none, want: none},
		"without the fields keeps it": {stored: second, fields: nil, want: second},
		"does not check the range on 6.7.23": {
			stored: second, fields: location(json.Number("91"), json.Number("181"), json.Number("7")),
			want: location(json.Number("91"), json.Number("181"), json.Number("7")),
		},
	} {
		s.Run("update of one split "+name+" and keeps the location of the other", func() {
			id, journals := s.storeLocated(shared, first, tc.stored)
			split := map[string]any{"transaction_journal_id": journals["split 2"], "notes": "e2e notes"}
			maps.Copy(split, tc.fields)
			body := s.jsonBody(map[string]any{
				"group_title":  "e2e location " + randomSuffix(),
				"transactions": []any{map[string]any{"transaction_journal_id": journals["split 1"]}, split},
			})

			s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "update", id))

			s.requireLocations(shared, id, map[string]map[string]any{"split 1": first, "split 2": tc.want})
		})
	}

	s.Run("update with a part of the location is a server error on 6.7.23 and keeps it", func() {
		for _, field := range []string{"latitude", "zoom_level"} {
			id, journals := s.storeLocated(shared, first)
			body := s.jsonBody(map[string]any{"transactions": []any{
				map[string]any{"transaction_journal_id": journals["split 1"], field: 9},
			}})

			s.requireFailure(s.runWith(shared, cliInput{stdin: body}, "transactions", "update", id), 1,
				`(?m)^error: firefly api: server error: Internal Firefly III Exception: Undefined array key "longitude"$`)
			s.requireLocations(shared, id, map[string]map[string]any{"split 1": first})
		}
	})
}

// linkedSplit stores a withdrawal with a budget, a category and a bill on f through the API, not the CLI, and returns
// the id of its transaction group.
func (s *TransactionsSuite) linkedSplit(f *firefly) string {
	s.T().Helper()

	billID, _ := s.storeBill(f, "bills", "2026-05-01")
	group, _ := s.storeTransaction(f, s.withSplit(
		withdrawal(s.storeAccount(f), "e2e linked "+randomSuffix(), "2026-05-03", "1"),
		map[string]any{"budget_id": s.storeBudget(f), "category_id": s.storeCategory(f), "bill_id": billID}))

	return group
}

// storeSplits stores a transaction group of two withdrawals on f through the API, not the CLI, and returns its id and
// the journal ids of its splits.
func (s *TransactionsSuite) storeSplits(f *firefly) (string, []string) {
	s.T().Helper()

	body := withdrawal(s.storeAccount(f), "e2e split "+randomSuffix(), "2026-05-03", "1")
	body["group_title"] = "e2e splits " + randomSuffix()
	second := maps.Clone(s.bodySplit(body))
	second["budget_id"], second["category_id"] = s.storeBudget(f), s.storeCategory(f)
	body["transactions"] = append(s.items(body, "transactions"), second)
	group, _ := s.storeTransaction(f, body)
	splits := s.items(s.transaction(f, group), "transactions")
	s.Require().Len(splits, 2)

	return group, []string{s.str(splits[0], "transaction_journal_id"), s.str(splits[1], "transaction_journal_id")}
}

// TestStoreInvalidIDs covers IDs that are no whole number. Firefly III cuts them to a number, so it would book most of
// them on the object with this number.
func (s *TransactionsSuite) TestStoreInvalidIDs() {
	shared := s.env.shared
	account := s.storeAccount(shared)
	billID, _ := s.storeBill(shared, "bills", "2026-05-01")

	for _, test := range []struct{ name, field, value string }{
		{"a source account with an exponent", "source_id", account + "e0"},
		{"a source account with text behind the number", "source_id", account + "abc"},
		{"a source account beyond 64 bits", "source_id", "9223372036854775808"},
		{"a destination account with decimals", "destination_id", s.storeExpenseAccount(shared) + ".5"},
		{"a budget with a sign", "budget_id", "+" + s.storeBudget(shared)},
		{"a budget that is text", "budget_id", "abc"},
		{"a category with a space", "category_id", " " + s.storeCategory(shared)},
		{"a bill below 1", "bill_id", "0.9"},
		{"a negative bill", "bill_id", "-" + billID},
	} {
		s.Run("store refuses "+test.name+" and sends nothing", func() {
			description := "e2e invalid id " + randomSuffix()
			body := s.withSplit(withdrawal(account, description, "2026-05-03", "1"), map[string]any{test.field: test.value})

			res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "transactions", "store")

			s.requireInvalidID(res, "transactions[0]."+test.field, test.value)
			s.NotContains(s.accountDescriptions(shared, account), description, "the transaction must not exist")
		})
	}

	s.Run("store --dry-run refuses an invalid ID like store", func() {
		value := account + "e0"
		body := withdrawal(value, "e2e invalid id "+randomSuffix(), "2026-05-03", "1")

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "transactions", "store", "--dry-run")

		s.requireInvalidID(res, "transactions[0].source_id", value)
	})

	s.Run("store --batch sends the valid lines and reports the one with an invalid ID", func() {
		sources := []string{account, account + "e0", "0" + account}
		descriptions := make([]string, len(sources))
		var stdin strings.Builder
		for i, source := range sources {
			descriptions[i] = "e2e batch id " + randomSuffix()
			body := withdrawal(source, descriptions[i], "2026-05-03", "1")
			stdin.WriteString(s.jsonBody(map[string]any{"body": body}) + "\n")
		}

		res := s.runWith(shared, cliInput{stdin: stdin.String()}, "transactions", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		s.Equal("ok", lines[0].Result)
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Contains(lines[1].Error, `transactions[0].source_id: invalid value "`+sources[1]+`", expected `)
		s.Equal("ok", lines[2].Result)
		booked := s.accountDescriptions(shared, account)
		s.Contains(booked, descriptions[0])
		s.NotContains(booked, descriptions[1], "the transaction of the invalid line must not exist")
		s.Contains(booked, descriptions[2])
	})
}

// TestStoreIDs covers what the check of IDs must let through.
func (s *TransactionsSuite) TestStoreIDs() {
	shared := s.env.shared

	s.Run("store takes free text in the fields that hold no ID of Firefly III", func() {
		texts := map[string]any{"external_id": "invoice 12/a", "sepa_ct_id": "SCT-1 b", "sepa_batch_id": "batch +1"}
		body := s.withSplit(withdrawal(s.storeAccount(shared), "e2e texts "+randomSuffix(), "2026-05-03", "1"), texts)

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "transactions", "store"))

		split := s.items(s.transaction(shared, s.str(stored, "data", "id")), "transactions")[0]
		for field, text := range texts {
			s.Equal(text, s.field(split, field), field)
		}
	})

	s.Run("store takes IDs with leading zeros, and the ID of a piggy bank as a JSON number", func() {
		source, saving, budget := s.storeAccount(shared), s.storeAccount(shared), s.storeBudget(shared)
		piggy := s.storePiggyBank(shared, saving)
		body := s.withSplit(withdrawal("00"+source, "e2e ids "+randomSuffix(), "2026-05-03", "3"), map[string]any{
			"type": "transfer", "destination_id": "0" + saving, "piggy_bank_id": json.Number(piggy),
		})
		budgeted := s.withSplit(withdrawal(source, "e2e ids "+randomSuffix(), "2026-05-03", "3"),
			map[string]any{"budget_id": "0" + budget})
		delete(s.bodySplit(body), "destination_name")
		in := cliInput{files: map[string]string{
			"transfer.json": s.jsonBody(body), "budgeted.json": s.jsonBody(budgeted),
		}}

		stored := s.requireJSONStream(s.runWith(shared, in, "transactions", "store", inputPath("transfer.json"),
			inputPath("budgeted.json")))

		s.Require().Len(stored, 2)
		s.Equal(source, s.str(s.firstSplit(stored[0]), "source_id"))
		s.Equal(saving, s.str(s.firstSplit(stored[0]), "destination_id"))
		s.equalDecimal("3", s.str(s.apiData(shared, "/v1/piggy-banks/"+piggy), "attributes", "current_amount"))
		s.Equal(budget, s.str(s.firstSplit(stored[1]), "budget_id"))
	})

	for _, test := range splitRemovals() {
		s.Run("store without a link: "+test.name(), func() {
			body := s.withSplit(withdrawal(s.storeAccount(shared), "e2e unlinked "+randomSuffix(), "2026-05-03", "1"),
				map[string]any{test.field: test.value})

			stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "transactions", "store"))

			s.Nil(s.field(s.firstSplit(stored), test.field))
		})
	}
}

// TestUpdateInvalidIDs covers IDs that are no whole number, with which Firefly III would change another split, set
// another object or remove the current one.
func (s *TransactionsSuite) TestUpdateInvalidIDs() {
	shared := s.env.shared

	s.Run("update refuses an invalid ID of a split and changes no split", func() {
		group, journals := s.storeSplits(shared)
		before := s.transaction(shared, group)
		value := journals[0] + ".9"
		body := s.jsonBody(map[string]any{
			"group_title": "e2e changed",
			"transactions": []any{
				map[string]any{"transaction_journal_id": journals[1], "description": "e2e changed"},
				map[string]any{"transaction_journal_id": value, "description": "e2e changed"},
			},
		})

		res := s.runWith(shared, cliInput{stdin: body}, "transactions", "update", group)

		s.requireInvalidID(res, "transactions[1].transaction_journal_id", value)
		s.Equal(before, s.transaction(shared, group), "the transaction must be unchanged")
	})

	otherBill, _ := s.storeBill(shared, "bills", "2026-05-01")
	for _, test := range []struct{ name, field, value string }{
		{"a budget that is text", "budget_id", "abc"},
		{"a budget with a sign", "budget_id", "+" + s.storeBudget(shared)},
		{"a category with a space", "category_id", " " + s.storeCategory(shared)},
		{"a bill below 1", "bill_id", "0.9"},
		{"a bill with a sign", "bill_id", "+" + otherBill},
		{"a source account with an exponent", "source_id", s.storeAccount(shared) + "e0"},
	} {
		s.Run("update refuses "+test.name+" and changes nothing", func() {
			group := s.linkedSplit(shared)
			before := s.transaction(shared, group)
			body := s.jsonBody(map[string]any{"transactions": []any{map[string]any{test.field: test.value}}})

			res := s.runWith(shared, cliInput{stdin: body}, "transactions", "update", group)

			s.requireInvalidID(res, "transactions[0]."+test.field, test.value)
			s.Equal(before, s.transaction(shared, group), "the transaction must be unchanged")
		})
	}
}

// TestUpdateIDs covers what the check of IDs must let through.
func (s *TransactionsSuite) TestUpdateIDs() {
	shared := s.env.shared

	for _, test := range splitRemovals() {
		s.Run("update removes a link: "+test.name(), func() {
			group := s.linkedSplit(shared)
			before := s.items(s.transaction(shared, group), "transactions")[0]
			s.Require().NotNil(s.field(before, test.field))
			body := s.jsonBody(map[string]any{"transactions": []any{map[string]any{test.field: test.value}}})

			s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "update", group))

			after := s.items(s.transaction(shared, group), "transactions")[0]
			for _, field := range []string{"budget_id", "category_id", "bill_id"} {
				if field == test.field {
					s.Nil(s.field(after, field), field)
				} else {
					s.Equal(s.field(before, field), s.field(after, field), field)
				}
			}
		})
	}

	s.Run("the category 0 is left to the server, which refuses it", func() {
		group := s.linkedSplit(shared)
		before := s.transaction(shared, group)

		res := s.runWith(shared, cliInput{stdin: `{"transactions":[{"category_id":"0"}]}`}, "transactions", "update",
			group)

		s.requireFailure(res, 1, `(?m)^  transactions\.0\.category_id: This value is linked to an object that does not `+
			`seem to exist\.$`)
		s.Equal(before, s.transaction(shared, group), "the transaction must be unchanged")
	})

	s.Run("update adds a split with the ID 0", func() {
		group, journals := s.storeSplits(shared)
		description := "e2e added " + randomSuffix()
		added := s.bodySplit(withdrawal(s.storeAccount(shared), description, "2026-05-03", "2"))
		added["transaction_journal_id"] = "0"
		body := s.jsonBody(map[string]any{
			"group_title": "e2e splits",
			"transactions": []any{
				map[string]any{"transaction_journal_id": journals[0]},
				map[string]any{"transaction_journal_id": journals[1]},
				added,
			},
		})

		s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "update", group))

		splits := s.items(s.transaction(shared, group), "transactions")
		ids, descriptions := make([]string, 0, len(splits)), make([]string, 0, len(splits))
		for _, split := range splits {
			ids = append(ids, s.str(split, "transaction_journal_id"))
			descriptions = append(descriptions, s.str(split, "description"))
		}
		s.Len(ids, 3)
		s.Subset(ids, journals, "the old splits must still be there")
		s.Contains(descriptions, description)
	})

	// The flow of docs/scripting.md, get | jq | update, with every ID as get returns it, also null.
	s.Run("update takes the IDs of a get response", func() {
		group, _ := s.storeSplits(shared)
		before := s.items(s.requireJSON(s.run(shared, "transactions", "get", group)), "data", "attributes", "transactions")
		fields := []string{
			"transaction_journal_id", "source_id", "destination_id", "currency_id", "foreign_currency_id", "budget_id",
			"category_id", "bill_id",
		}
		splits := make([]any, 0, len(before))
		for _, split := range before {
			ids := map[string]any{"description": "e2e changed"}
			for _, field := range fields {
				ids[field] = s.field(split, field)
			}
			splits = append(splits, ids)
		}
		body := s.jsonBody(map[string]any{"group_title": "e2e changed", "transactions": splits})

		s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "update", group))

		after := s.items(s.transaction(shared, group), "transactions")
		s.Require().Len(after, len(before))
		for i, split := range after {
			s.Equal("e2e changed", s.str(split, "description"))
			for _, field := range fields {
				s.Equal(s.field(before[i], field), s.field(split, field), field)
			}
		}
	})
}

func (s *TransactionsSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own transaction and prints nothing", func() {
		group, _ := s.storeTransaction(shared,
			withdrawal(s.storeAccount(shared), "e2e delete "+randomSuffix(), "2026-05-03", "1"))

		res := s.run(shared, "transactions", "delete", group)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.transaction(shared, group), "the transaction must be deleted")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "transactions", "delete", unknownID), 1, `(?m)^error: firefly api: not found: `)
	})
}

func (s *TransactionsSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help transactions lists the verbs of the group", func() {
		res := s.run(shared, "help", "transactions")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{"delete", "get", "list", "list-attachment", "list-event", "store", "update"} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "transactions", "frob"),
			`error: usage error: unknown command "transactions frob", see 'ff3 help transactions'`)
	})
}
