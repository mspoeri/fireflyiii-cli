//go:build e2e

package e2e_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
)

// TransactionsSuite covers the transactions group. Transactions belong to the owner, whom all suites share, so every
// test books on asset accounts it created itself, with a unique description, and lists are only searched for the own
// transaction groups.
type TransactionsSuite struct {
	groupSuite
}

// transaction returns the attributes of the transaction group id on f, read through the API, or nil if it does not
// exist.
func (s *groupSuite) transaction(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/transactions/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// accountDescriptions returns the descriptions of all splits booked on the account id on f, read through the API.
func (s *groupSuite) accountDescriptions(f *firefly, id string) []string {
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
func (s *groupSuite) firstSplit(doc any) any {
	s.T().Helper()

	splits := s.items(doc, "data", "attributes", "transactions")
	s.Require().NotEmpty(splits, "no split in %v", doc)

	return splits[0]
}

// bodySplit returns the first split of the transaction body, a request body built by [withdrawal], for changing it.
func (s *groupSuite) bodySplit(body map[string]any) map[string]any {
	s.T().Helper()

	splits, ok := body["transactions"].([]any)
	s.Require().True(ok, "no splits in %v", body)
	split, ok := splits[0].(map[string]any)
	s.Require().True(ok, "split is not an object: %v", splits[0])

	return split
}

func (s *TransactionsSuite) TestStore() {
	shared := s.env.shared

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
}

func (s *TransactionsSuite) TestList() {
	shared := s.env.shared
	group, _ := s.storeTransaction(shared,
		withdrawal(s.storeAccount(shared), "e2e list "+randomSuffix(), "2026-08-14", "1"))

	s.Run("list contains the own transaction", func() {
		s.Contains(s.ids(s.allPages(shared, "transactions", "list")), group)
	})

	s.Run("list filters by date range and type", func() {
		in := s.allPages(shared, "transactions", "list", "--start", "2026-08-13", "--end", "2026-08-14", "--type",
			"withdrawal")
		s.Contains(s.ids(in), group)

		out := s.allPages(shared, "transactions", "list", "--start", "2026-08-15", "--end", "2026-08-31")
		s.NotContains(s.ids(out), group)

		deposits := s.allPages(shared, "transactions", "list", "--start", "2026-08-13", "--end", "2026-08-14",
			"--type", "deposit")
		s.NotContains(s.ids(deposits), group)
	})

	// ff3 refuses such a period for every command (reversedPeriod), so the request goes through the API.
	s.Run("the API rejects a start later than the end", func() {
		status, res := s.api(shared, http.MethodGet, "/v1/transactions?start=2026-08-15&end=2026-08-14&type=withdrawal", "")

		s.Equal(http.StatusUnprocessableEntity, status, "%v", res)
		s.Equal([]any{"The start must be a date before end."}, s.field(res, "errors", "start"))
		s.Equal([]any{"The end must be a date after start."}, s.field(res, "errors", "end"))
	})

	// The server wants --start before --end, and both or none. If it accepts a single day, correct
	// docs/known-limits.md, "Unexpected values".
	for name, tc := range map[string]struct {
		flags  []string
		errors string
	}{
		"a single day": {
			[]string{"--start", "2026-08-14", "--end", "2026-08-14"},
			`  end: The end must be a date after start\.\n  start: The start must be a date before end\.`,
		},
		"--start alone": {
			[]string{"--start", "2026-08-14"},
			`  end: The end field is required when start is present\.\n  start: The start must be a date before end\.`,
		},
		"--end alone": {
			[]string{"--end", "2026-08-14"}, `  start: The start field is required when end is present\.`,
		},
	} {
		s.Run("list with "+name+" is rejected with the field messages", func() {
			res := s.run(shared, append([]string{"transactions", "list", "--type", "withdrawal"}, tc.flags...)...)

			s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The start .*\n`+tc.errors+`$`)
		})
	}

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.storeTransaction(shared, withdrawal(s.storeAccount(shared), "e2e page "+randomSuffix(), "2026-08-15", "1"))
		}

		s.requireSecondPage(shared, "transactions")
	})
}

// TestListTypes covers the type that ff3 sends if there is no --type, see queryDefault in internal/adapter/firefly.
func (s *TransactionsSuite) TestListTypes() {
	shared := s.env.shared
	account := s.str(s.apiStore(shared, "/v1/accounts", s.jsonBody(map[string]string{
		"name": newAccountName(), "type": "asset", "account_role": "defaultAsset",
		"opening_balance": "100", "opening_balance_date": "2026-08-20",
	})), "id")
	opening := s.ids(s.apiAll(shared, "/v1/accounts/"+account+"/transactions", url.Values{"types": {"opening_balance"}}))
	s.Require().Len(opening, 1)
	own := make([]string, 0, 3)
	for _, b := range []booking{
		{kind: "withdrawal", from: account, to: s.storeExpenseAccount(shared)},
		{kind: "deposit", from: s.storeRevenueAccount(shared), to: account},
		{kind: "transfer", from: account, to: s.storeAccount(shared)},
	} {
		group, _ := s.storeTransaction(shared, map[string]any{"transactions": []any{map[string]any{
			"type": b.kind, "description": "e2e type " + randomSuffix(), "date": "2026-08-21", "amount": "1",
			"source_id": b.from, "destination_id": b.to,
		}}})
		own = append(own, group)
	}

	s.Run("list without --type has withdrawals, deposits and transfers, but no opening balance", func() {
		listed := s.ids(s.allPages(shared, "transactions", "list"))

		s.Subset(listed, own)
		s.NotContains(listed, opening[0])
	})

	s.Run("list --type all has the opening balance too", func() {
		s.Subset(s.ids(s.allPages(shared, "transactions", "list", "--type", "all")), append(opening, own...))
	})

	// If this fails, the server is fixed (issue 13595 of Firefly III). Without a type it then returns opening balances
	// too, so check what ff3 should send before you remove its default.
	s.Run("the API lists nothing without type on 6.7.25", func() {
		s.Empty(s.apiAll(shared, "/v1/transactions", nil))
	})
}

// TestMissingDaysInBody covers the limits of a check of ff3: it refuses a day that does not exist in a body, because
// the server would book the transaction on another day. Other notations of a date and such a day in a text must pass.
func (s *TransactionsSuite) TestMissingDaysInBody() {
	shared := s.env.shared
	account := s.storeAccount(shared)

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

// locations returns the locations of the splits of the transaction id on f, read through the API, by description, with
// the numbers as the server writes them.
func (s *TransactionsSuite) locations(f *firefly, id string) map[string]map[string]any {
	s.T().Helper()

	got := map[string]map[string]any{}
	for _, split := range s.items(s.transaction(f, id), "transactions") {
		got[s.str(split, "description")] = location(s.field(split, "latitude"), s.field(split, "longitude"),
			s.field(split, "zoom_level"))
	}

	return got
}

// requireLocations requires that the transaction id on f has the locations want, see [TransactionsSuite.locations].
func (s *TransactionsSuite) requireLocations(f *firefly, id string, want map[string]map[string]any) {
	s.T().Helper()

	s.Require().Equal(want, s.locations(f, id), "locations of transaction %s", id)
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

	// This backs partOfNewLocation in ff3, which refuses such a split, so the bodies go through the API.
	s.Run("the API stores no location if a part is missing or null on 6.7.25", func() {
		for name, part := range map[string]map[string]any{
			"without zoom_level":   {"latitude": 52.5, "longitude": 13.25},
			"without latitude":     {"longitude": 13.25, "zoom_level": 10},
			"only latitude":        {"latitude": 52.5},
			"with a null zoom":     location(52.5, 13.25, nil),
			"with a null latitude": location(nil, 13.25, 10),
		} {
			id, _ := s.storeLocated(shared, part)

			s.Equal(none, s.locations(shared, id)["split 1"], name)
		}
	})

	// Without a value there is nothing to lose, so ff3 lets these pass.
	s.Run("store takes null values without the others", func() {
		body := s.jsonBody(s.located(shared, none, map[string]any{"latitude": nil}))

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "store"))

		s.requireLocations(shared, s.str(stored, "data", "id"),
			map[string]map[string]any{"split 1": none, "split 2": none})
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
		// The server reads this null as 0, so ff3 lets it pass.
		"without a zoom level sets it": {
			stored: second, fields: location(json.Number("10.5"), json.Number("20.5"), nil),
			want: location(json.Number("10.5"), json.Number("20.5"), json.Number("0")),
		},
		"without the fields keeps it": {stored: second, fields: nil, want: second},
		"does not check the range on 6.7.25": {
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

	// This backs partOfChangedLocation in ff3, which refuses such a split, so the bodies go through the API.
	s.Run("the API fails on a part of the location on 6.7.25 and keeps it", func() {
		const missing, noNumber = "Undefined array key", "SQLSTATE"
		for name, tc := range map[string]struct {
			part    map[string]any
			message string
		}{
			"only latitude":        {map[string]any{"latitude": 9}, missing},
			"only a null latitude": {map[string]any{"latitude": nil}, missing},
			"only zoom_level":      {map[string]any{"zoom_level": 9}, missing},
			"without zoom_level":   {map[string]any{"latitude": 9, "longitude": 9}, missing},
			"with a null latitude": {location(nil, 9, 9), noNumber},
			"with only a zoom":     {location(nil, nil, 9), noNumber},
		} {
			id, journals := s.storeLocated(shared, first)
			split := map[string]any{"transaction_journal_id": journals["split 1"]}
			maps.Copy(split, tc.part)

			status, res := s.api(shared, http.MethodPut, "/v1/transactions/"+id,
				s.jsonBody(map[string]any{"transactions": []any{split}}))

			s.Equal(http.StatusInternalServerError, status, "%s: %v", name, res)
			s.Contains(s.str(res, "message"), tc.message, name)
			s.requireLocations(shared, id, map[string]map[string]any{"split 1": first})
		}
	})

	// updateWithNew returns the body of an update that adds "split 2" with the fields part to the only split of the
	// transaction id. All splits need the same source account.
	updateWithNew := func(id string, part map[string]any) string {
		stored := s.items(s.transaction(shared, id), "transactions")[0]
		added := s.bodySplit(s.withSplit(withdrawal(s.str(stored, "source_id"), "split 2", "2026-05-03", "1"), part))

		return s.jsonBody(map[string]any{"group_title": "e2e location", "transactions": []any{
			map[string]any{"transaction_journal_id": s.str(stored, "transaction_journal_id")}, added,
		}})
	}

	// This backs partOfUpdatedLocation in ff3, which checks a new split of an update like one of a new transaction.
	s.Run("the API adds a split to a transaction without its location if a part is missing or null on 6.7.25", func() {
		for name, part := range map[string]map[string]any{
			"without zoom_level": {"latitude": 9, "longitude": 9}, "with a null zoom": location(9, 9, nil),
			"with the ID 0": {"transaction_journal_id": "0", "latitude": 9, "longitude": 9, "zoom_level": nil},
		} {
			id, _ := s.storeLocated(shared, first)

			status, res := s.api(shared, http.MethodPut, "/v1/transactions/"+id, updateWithNew(id, part))

			s.Equal(http.StatusOK, status, "%s: %v", name, res)
			s.requireLocations(shared, id, map[string]map[string]any{"split 1": first, "split 2": none})
		}
	})

	s.Run("update adds a split with a null value without the others", func() {
		id, _ := s.storeLocated(shared, first)
		body := updateWithNew(id, map[string]any{"latitude": nil})

		s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "update", id))

		s.requireLocations(shared, id, map[string]map[string]any{"split 1": first, "split 2": none})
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
func (s *groupSuite) storeSplits(f *firefly) (string, []string) {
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

		stored := s.requireJSONStream(s.runWith(shared, in, "transactions", "store", s.inputPath("transfer.json"),
			s.inputPath("budgeted.json")))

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

	s.Run("update that leaves out a split or has a wrong ID is refused and changes nothing", func() {
		group, journals := s.storeSplits(shared)
		before := s.transaction(shared, group)

		for id, message := range map[string]string{
			journals[0]: `\b` + journals[1] + `\b.*ff3 transaction-journals delete`,
			unknownID:   `\b` + unknownID + `\b.*not in this`,
		} {
			res := s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]any{"transactions": []any{
				map[string]any{"transaction_journal_id": id, "description": "e2e lost"},
			}})}, "transactions", "update", group)

			s.requireFailure(res, 1, `(?m)^error: invalid request: transactions update: .*`+message)
			s.Equal(before, s.transaction(shared, group))
		}
	})

	s.Run("transaction-journals delete deletes a single split", func() {
		group, journals := s.storeSplits(shared)

		s.Require().Zero(s.run(shared, "transaction-journals", "delete", journals[0]).exitCode)

		s.Equal(journals[1:], s.journalIDs(group))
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
}
