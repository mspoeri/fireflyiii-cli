//go:build e2e

package e2e_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// RefusedSuite shows why ff3 refuses some inputs: Firefly III 6.7.25 reads them as something else, mostly with a
// success. ff3 never sends them, so these tests go through the API. When one fails, a new version of the server may
// treat the input right, and ff3 may no longer need the check that the table names.
//
// The unit tests cover the checks themselves. Everything but TestFresh works on own objects of the shared instance.
type RefusedSuite struct {
	groupSuite
}

// everything is the ID filter of a table for an input that the server drops, so that it does not filter at all.
const everything = "everything"

// TestPathIDs backs invalidPathID: the server reads the number at the start of the text.
func (s *RefusedSuite) TestPathIDs() {
	shared := s.env.shared

	for _, format := range []string{"%sx", "%s x", "%se0", "%s.9"} {
		s.Run("the server reads "+fmt.Sprintf(format, "12")+" as 12", func() {
			id := s.storeCategory(shared)
			path := "/v1/categories/" + url.PathEscape(fmt.Sprintf(format, id))

			found := s.apiData(shared, path)
			s.Require().NotNil(found, "nothing found")
			s.Equal(id, s.str(found, "id"))

			status, res := s.api(shared, http.MethodDelete, path, "")
			s.Equal(http.StatusNoContent, status, "%v", res)
			s.Nil(s.apiData(shared, "/v1/categories/"+id), "the category must be deleted")
		})
	}

	// This backs the check for an empty argument in bindPath.
	s.Run("the server takes an empty tag as the list of tags", func() {
		tag := newTagName()
		id := s.str(s.apiStore(shared, "/v1/tags", s.jsonBody(map[string]string{"tag": tag})), "id")

		s.Contains(s.ids(s.apiAll(shared, "/v1/tags/", nil)), id)
	})
}

// TestQueryIDs backs invalidQueryID: the server reads the number at the start of the text, and drops what is none.
func (s *RefusedSuite) TestQueryIDs() {
	shared, currency := s.env.shared, s.storeOwnCurrency(s.env.shared)
	account, _ := s.storeCurrencyAccount(shared, currency)
	other, _ := s.storeCurrencyAccount(shared, currency)
	shop := s.storeExpenseAccount(shared)
	own, others := "e2e refused "+randomSuffix(), "e2e refused "+randomSuffix()
	s.book(shared,
		booking{"withdrawal", account, shop, "2042-03-05", "1", map[string]any{"description": own}},
		booking{"withdrawal", other, shop, "2042-03-05", "2", map[string]any{"description": others}},
	)
	const period = "?start=2042-03-01&end=2042-03-31&"

	for _, tc := range []struct{ value, readAs string }{
		{account, account}, // the control: a right ID filters
		{account + "x", account},
		{account + "e0", account},
		{"abc", everything},
		{"0", everything},
	} {
		name := strings.Replace(tc.value, account, "12", 1) + " as " + strings.Replace(tc.readAs, account, "12", 1)

		s.Run("insight reads accounts[] "+name, func() {
			status, rows := s.api(shared, http.MethodGet,
				"/v1/insight/expense/total"+period+url.Values{"accounts[]": {tc.value}}.Encode(), "")

			s.Require().Equal(http.StatusOK, status, "%v", rows)
			sums := s.inCurrency(s.items(rows), currency)
			s.Require().Len(sums, 1)
			want := "-1"
			if tc.readAs == everything {
				want = "-3"
			}
			s.equalDecimal(want, s.str(sums[0], "difference"))
		})

		s.Run("data export reads accounts "+name, func() {
			status, csv := s.raw(shared, http.MethodGet,
				"/v1/data/export/transactions"+period+url.Values{"accounts": {tc.value}}.Encode(), nil)

			s.Require().Equal(http.StatusOK, status, "%s", csv)
			s.Contains(string(csv), own)
			s.Equal(tc.readAs == everything, strings.Contains(string(csv), others), "the other account")
		})
	}
}

// TestBodyIDs backs invalidBodyID and invalidBodyNull.
func (s *RefusedSuite) TestBodyIDs() {
	shared := s.env.shared

	s.Run("the server books source_id 12e0 on the account 12", func() {
		account := s.storeAccount(shared)

		stored := s.apiStore(shared, "/v1/transactions",
			s.jsonBody(withdrawal(account+"e0", "e2e refused "+randomSuffix(), "2026-05-03", "1")))

		s.Equal(account, s.str(s.items(stored, "attributes", "transactions")[0], "source_id"))
	})

	s.Run("the server removes the budget of a split for budget_id abc", func() {
		body := s.withSplit(withdrawal(s.storeAccount(shared), "e2e refused "+randomSuffix(), "2026-05-03", "1"),
			map[string]any{"budget_id": s.storeBudget(shared)})
		group, journal := s.storeTransaction(shared, body)
		s.Require().NotNil(s.field(s.items(s.transaction(shared, group), "transactions")[0], "budget_id"))

		s.requirePut("/v1/transactions/"+group, s.jsonBody(map[string]any{"transactions": []any{
			map[string]any{"transaction_journal_id": journal, "budget_id": "abc"},
		}}))

		s.Nil(s.field(s.items(s.transaction(shared, group), "transactions")[0], "budget_id"))
	})

	s.Run("the server removes the group of a bill for object_group_id abc", func() {
		body := bill(newBillName(), "2026-01-31")
		body["object_group_title"] = "e2e group " + randomSuffix()
		stored := s.apiStore(shared, "/v1/bills", s.jsonBody(body))
		s.Require().NotNil(s.field(stored, "attributes", "object_group_id"))
		path := "/v1/bills/" + s.str(stored, "id")

		s.requirePut(path, `{"object_group_id":"abc"}`)

		s.Nil(s.field(s.apiData(shared, path), "attributes", "object_group_id"))
	})
}

// TestRecurrenceIDs backs the stricter rule of invalidBodyID and invalidBodyNull for the field id. The body has one
// entry for the first of two transactions: with its ID, the server keeps it. With another value, the server deletes it
// and stores the entry as a new one.
func (s *RefusedSuite) TestRecurrenceIDs() {
	shared := s.env.shared

	for name, tc := range map[string]struct {
		value func(id string) any
		kept  bool
	}{
		"the ID":       {func(id string) any { return id }, true}, // the control
		"the ID and x": {func(id string) any { return id + "x" }, true},
		"abc":          {func(string) any { return "abc" }, false},
		"an empty ID":  {func(string) any { return "" }, false},
		"null":         {func(string) any { return nil }, false},
	} {
		s.Run(fmt.Sprintf("recurrences update with %s keeps the transaction: %t", name, tc.kept), func() {
			body := recurrence("e2e refused "+randomSuffix(), s.storeAccount(shared), s.storeExpenseAccount(shared))
			entry, ok := s.items(body, "transactions")[0].(map[string]any)
			s.Require().True(ok)
			body["transactions"] = []any{entry, entry}
			stored := s.apiStore(shared, "/v1/recurrences", s.jsonBody(body))
			path := "/v1/recurrences/" + s.str(stored, "id")
			first := s.ids(s.items(stored, "attributes", "transactions"))[0]

			entry["id"] = tc.value(first)
			s.requirePut(path, s.jsonBody(map[string]any{"transactions": []any{entry}}))

			left := s.ids(s.items(s.apiData(shared, path), "attributes", "transactions"))
			s.Require().Len(left, 1)
			s.Equal(tc.kept, left[0] == first, "the transactions are now %v, the first one was %s", left, first)
		})
	}
}

// journalIDs returns the journal ids of the splits of the transaction id on the shared instance, or nil if the server
// has none.
func (s *groupSuite) journalIDs(id string) []string {
	s.T().Helper()

	data := s.apiData(s.env.shared, "/v1/transactions/"+id)
	if data == nil {
		return nil
	}
	var ids []string
	for _, split := range s.items(data, "attributes", "transactions") {
		ids = append(ids, s.str(split, "transaction_journal_id"))
	}

	return ids
}

// TestLostSplits backs the check that an update of a transaction names every stored split: the server deletes the
// others. All answers are a success.
func (s *RefusedSuite) TestLostSplits() {
	shared := s.env.shared
	split := func(fields map[string]any) any {
		return s.bodySplit(s.withSplit(withdrawal(s.storeAccount(shared), "e2e new", "2026-05-03", "1"), fields))
	}
	zero := map[string]any{"transaction_journal_id": "0"}
	incomplete := map[string]any{"description": "e2e new"}
	named := func(id string) any { return map[string]any{"transaction_journal_id": id} }

	for name, tc := range map[string]struct {
		sent func(ids []string) []any
		// left is the number of old splits that the update leaves, and splits the number of all.
		left, splits int
	}{
		"every split, the control":     {func(ids []string) []any { return []any{named(ids[0]), named(ids[1])} }, 2, 2},
		"only the ID of one split":     {func(ids []string) []any { return []any{named(ids[0])} }, 1, 1},
		"the ID of one split twice":    {func(ids []string) []any { return []any{named(ids[0]), named(ids[0])} }, 1, 1},
		"a complete split without ID":  {func([]string) []any { return []any{split(nil)} }, 0, 1},
		"two complete splits, no ID":   {func([]string) []any { return []any{split(nil), split(nil)} }, 0, 2},
		"no splits, only a new title":  {func([]string) []any { return []any{} }, 2, 2},
		"a complete split of ID 0":     {func([]string) []any { return []any{split(zero)} }, 0, 1},
		"an incomplete one without ID": {func([]string) []any { return []any{incomplete} }, 2, 2},
	} {
		s.Run("of two splits, the server keeps those that the update names: "+name, func() {
			id, before := s.storeSplits(shared)

			s.requirePut("/v1/transactions/"+id, s.jsonBody(map[string]any{
				"group_title": "e2e title", "transactions": tc.sent(before),
			}))

			after := s.journalIDs(id)
			s.Len(after, tc.splits)
			s.Len(slices.DeleteFunc(slices.Clone(after), func(id string) bool { return !slices.Contains(before, id) }), tc.left)
		})
	}

	s.Run("the server replaces the only split by two complete ones without ID", func() {
		id, journal := s.storeTransaction(shared, withdrawal(s.storeAccount(shared), "e2e old", "2026-05-03", "1"))

		s.requirePut("/v1/transactions/"+id, s.jsonBody(map[string]any{
			"group_title": "e2e title", "transactions": []any{split(nil), split(nil)},
		}))

		after := s.journalIDs(id)
		s.Len(after, 2)
		s.NotContains(after, journal)
	})
}

// storeRecurring stores a recurrence of n transactions on the shared instance through the API, not the CLI. It returns
// its path in the API and the ids of the transactions.
func (s *groupSuite) storeRecurring(n int) (string, []string) {
	s.T().Helper()

	body := recurrence("e2e recurring "+randomSuffix(), s.storeAccount(s.env.shared), s.storeExpenseAccount(s.env.shared))
	body["transactions"] = slices.Repeat(s.items(body, "transactions"), n)
	stored := s.apiStore(s.env.shared, "/v1/recurrences", s.jsonBody(body))

	return "/v1/recurrences/" + s.str(stored, "id"), s.ids(s.items(stored, "attributes", "transactions"))
}

// TestLostRecurring backs the check that an update of a recurrence names every stored transaction, with its two
// exceptions, see also [RecurrencesSuite.TestIDs].
func (s *RefusedSuite) TestLostRecurring() {
	shared := s.env.shared

	s.Run("the server deletes what the update leaves out and ignores the change in the other one", func() {
		path, ids := s.storeRecurring(2)

		s.requirePut(path, `{"transactions":[{"id":"`+ids[0]+`","amount":"7"}]}`)

		left := s.items(s.apiData(shared, path), "attributes", "transactions")
		s.Equal(ids[:1], s.ids(left))
		s.equalDecimal("1", s.str(left[0], "amount"))
	})

	s.Run("the server deletes what is left out next to the ID 0 and then fails", func() {
		path, ids := s.storeRecurring(3)

		status, res := s.api(shared, http.MethodPut, path, `{"transactions":[{"id":"`+ids[0]+`"},{"id":"0"}]}`)

		s.Equal(http.StatusInternalServerError, status, "%v", res)
		s.Equal(ids[:1], s.ids(s.items(s.apiData(shared, path), "attributes", "transactions")))
	})

	s.Run("the server deletes everything for an ID of another recurrence, and get fails then", func() {
		path, _ := s.storeRecurring(2)

		status, res := s.api(shared, http.MethodPut, path, `{"transactions":[{"id":"`+unknownID+`","amount":"7"}]}`)
		s.Equal(http.StatusInternalServerError, status, "%v", res)

		status, res = s.api(shared, http.MethodGet, path, "")
		s.Equal(http.StatusInternalServerError, status, "%v", res)
		// Such a recurrence would break the list of all recurrences.
		status, res = s.api(shared, http.MethodDelete, path, "")
		s.Equal(http.StatusNoContent, status, "%v", res)
	})
}

// TestLostTagLocation backs the check that an update of a tag keeps its location.
func (s *RefusedSuite) TestLostTagLocation() {
	shared := s.env.shared

	for body, latitude := range map[string]any{
		`{"description":"e2e"}`: nil,
		`{"latitude":51.5,"longitude":5.25,"zoom_level":6,"description":"e2e"}`: json.Number("51.5"),
	} {
		s.Run("the server sets the latitude of the tag to "+fmt.Sprint(latitude)+" with "+body, func() {
			id := s.storeLocatedTag(shared, newTagName())

			s.requirePut("/v1/tags/"+id, body)

			s.Equal(latitude, s.field(s.tag(shared, id), "latitude"))
		})
	}
}

// TestNames backs the lookup of a tag or preference whose argument starts with a digit: if the server finds no such
// name, it takes the number at the start for an ID.
func (s *RefusedSuite) TestNames() {
	shared := s.env.shared
	name := newTagName()
	id := s.storeTag(shared, name)
	preference := newPreferenceName()
	s.requirePreference(preference)
	preferenceID := s.preferenceID(preference)

	for _, format := range []string{"%s weeks", "+%s", "\t%s", "0%s", "00000000000000000000%s"} {
		s.Run(fmt.Sprintf("the server takes the tag %q for the one with the ID 12", fmt.Sprintf(format, "12")), func() {
			found := s.apiData(shared, "/v1/tags/"+url.PathEscape(fmt.Sprintf(format, id)))

			s.Equal(name, s.str(found, "attributes", "tag"))
		})
	}

	for _, format := range []string{"%s weeks", "#%s", "+%s", "00000000000000000000%s"} {
		s.Run(fmt.Sprintf("the server takes the preference %q for that of ID 12", fmt.Sprintf(format, "12")), func() {
			found := s.apiData(shared, "/v1/preferences/"+url.PathEscape(fmt.Sprintf(format, preferenceID)))

			s.Equal(preference, s.str(found, "attributes", "name"))
		})
	}

	s.Run("the server prefers a tag with that name, and zeros in front lead to the ID", func() {
		named := s.storeTag(shared, id)

		s.Equal(named, s.str(s.apiData(shared, "/v1/tags/"+id), "id"))
		s.Equal(id, s.str(s.apiData(shared, "/v1/tags/00000000000000000000"+id), "id"))
	})
}

// requirePreference stores a preference on the shared instance through the API, not the CLI.
func (s *groupSuite) requirePreference(name string) {
	s.T().Helper()

	status, body := s.api(s.env.shared, http.MethodPost, "/v1/preferences", `{"name":"`+name+`","data":"e2e"}`)
	s.Require().Equal(http.StatusOK, status, "store preference: %v", body)
}

// preferenceID returns the ID of the preference on the shared instance, which only the list shows.
func (s *groupSuite) preferenceID(name string) string {
	s.T().Helper()

	for _, preference := range s.apiAll(s.env.shared, "/v1/preferences", nil) {
		if s.str(preference, "attributes", "name") == name {
			return s.str(preference, "id")
		}
	}
	s.Require().Fail("no preference " + name)

	return ""
}

// TestUnfilteredLists backs emptyList: the server drops the filter if it finds nothing to filter by.
func (s *RefusedSuite) TestUnfilteredLists() {
	shared := s.env.shared
	group, _ := s.storeTransaction(shared, withdrawal(s.storeAccount(shared), "e2e refused", "2026-05-03", "1"))
	recurrence, _ := s.storeRecurrence(shared)

	for name, path := range map[string]string{
		"recurrence without transactions": "/v1/recurrences/" + recurrence,
		"link type without links":         "/v1/link-types/" + s.storeLinkType(shared),
	} {
		s.Run("the server lists all transactions for a "+name, func() {
			s.Contains(s.ids(s.apiAll(shared, path+"/transactions", nil)), group)
		})
	}
}

// TestSearchValues backs misreadOperator, with two transactions of an account. Only one of them has a tag, an external
// URL and an external ID.
func (s *RefusedSuite) TestSearchValues() {
	shared := s.env.shared
	account := s.storeAccount(shared)
	plain, _ := s.storeTransaction(shared, withdrawal(account, "e2e plain", "2026-05-03", "1"))
	fields := map[string]any{
		"tags": []string{newTagName()}, "external_url": "https://example.com/" + randomSuffix(), "external_id": "e2e 1",
	}
	full, _ := s.storeTransaction(shared, s.withSplit(withdrawal(account, "e2e full", "2026-05-03", "12.5"), fields))
	both := []string{plain, full}

	for query, want := range map[string][]string{
		// The controls: these work.
		"amount_more:12": {full}, `amount_more:"12,4"`: {full}, `amount_more:"+12."`: {full}, `amount_more:" 12 "`: {full},
		"amount_more:.5": both, "has_any_tag:true": {full}, "has_any_tag:false": {plain},
		"any_external_url:true": {full}, "no_external_url:false": {full}, "-no_external_url:true": {full},
		"any_external_id:true": {full}, "no_external_id:false": {full},
		// No number is 0.
		"amount_more:abc": both, "amount_more:1e1": both, `amount_more:"1,234.56"`: both, `amount_more:"12.5 EUR"`: both,
		"amount_less:abc": {}, `foreign_amount_less:"EUR 5"`: {},
		// Any value but false is true.
		"has_any_tag:no": {full}, "has_any_tag:False": {full}, "has_no_tag:0": {plain},
		// The search for a missing value finds the others too.
		"no_external_url:true": both, "any_external_url:false": both, "-any_external_url:true": both,
		"-(no_external_url:false)": both, "has_any_external_url:false": both, "no_external_id:true": both,
		"has_any_external_id:false": both,
	} {
		s.Run("the server finds for "+query, func() {
			found := s.ids(s.apiAll(shared, "/v1/search/transactions",
				url.Values{"query": {"account_id:" + account + " " + query}}))

			s.ElementsMatch(want, found)
		})
	}
}

// TestIgnoredFields backs the refusal of fields that the server ignores although it reports success.
func (s *RefusedSuite) TestIgnoredFields() {
	shared := s.env.shared

	for _, zoom := range []any{nil, 3} {
		s.Run(fmt.Sprintf("the server keeps the location of an account for null and the zoom level %v", zoom), func() {
			path := "/v1/accounts/" + s.storeLocatedAccount(shared)

			s.requirePut(path, s.jsonBody(location(nil, nil, zoom)))

			s.Equal(json.Number("51.5"), s.field(s.apiData(shared, path), "attributes", "latitude"))
		})
	}

	s.Run("the server uses the ID of an object group for an account and the title for a bill and a piggy bank", func() {
		first, second := newObjectGroupTitle(), newObjectGroupTitle()
		account := s.apiStore(shared, "/v1/accounts", s.jsonBody(map[string]string{
			"name": newAccountName(), "type": "asset", "account_role": "defaultAsset", "object_group_title": first,
		}))
		group := s.str(account, "attributes", "object_group_id")
		body := s.jsonBody(map[string]string{"object_group_id": group, "object_group_title": second})
		billID, _ := s.storeBill(shared, "bills", "2026-05-01")

		for path, want := range map[string]string{
			"/v1/accounts/" + s.storeAccount(shared):                              first,
			"/v1/bills/" + billID:                                                 second,
			"/v1/piggy-banks/" + s.storePiggyBank(shared, s.storeAccount(shared)): second,
		} {
			s.requirePut(path, body)

			s.Equal(want, s.str(s.apiData(shared, path), "attributes", "object_group_title"), path)
		}
	})

	s.Run("the server ignores the title of an object group next to the ID 0 only in an update of an account", func() {
		title := newObjectGroupTitle()
		body := map[string]string{
			"name": newAccountName(), "type": "asset", "account_role": "defaultAsset",
			"object_group_id": "0", "object_group_title": title,
		}
		stored := s.apiStore(shared, "/v1/accounts", s.jsonBody(body))
		s.Equal(title, s.str(stored, "attributes", "object_group_title"))

		path := "/v1/accounts/" + s.str(stored, "id")
		s.requirePut(path, s.jsonBody(body))

		s.Nil(s.field(s.apiData(shared, path), "attributes", "object_group_id"))
	})

	s.Run("the server keeps a piggy bank in its object group for the ID 0", func() {
		id, group := s.storeGroupedPiggyBank(shared, s.storeAccount(shared))

		s.requirePut("/v1/piggy-banks/"+id, `{"object_group_id":"0"}`)

		s.Equal(group, s.str(s.piggy(shared, id), "object_group_id"))
	})
}

// TestUselessCommands backs the two commands that ff3 always refuses.
func (s *RefusedSuite) TestUselessCommands() {
	shared := s.env.shared

	s.Run("the server calls every expression valid", func() {
		status, res := s.api(shared, http.MethodGet, "/v1/rules/validate-expression?"+
			url.Values{"expression": {"=(("}}.Encode(), "")

		s.Require().Equal(http.StatusOK, status, "%v", res)
		s.Equal(true, s.field(res, "valid"))
	})

	// The route names ListController@cer, but the controller has no such method.
	s.Run("the server has no code for the exchange rates of a currency", func() {
		status, res := s.api(shared, http.MethodGet, "/v1/currencies/EUR/cer", "")

		s.Equal(http.StatusInternalServerError, status, "%v", res)
		s.Contains(s.str(res, "message"), "cer does not exist")
	})
}

// TestPathDates backs invalidDate for arguments.
func (s *RefusedSuite) TestPathDates() {
	shared := s.env.shared
	store := func(from, to, date string) string {
		return s.str(s.apiStore(shared, "/v1/exchange-rates",
			s.jsonBody(map[string]string{"from": from, "to": to, "date": date, "rate": "1.5"})), "id")
	}

	for value, readAs := range map[string]string{"2026-01-0x": "2025-12-31", "2026-02-30": "2026-03-02"} {
		s.Run("the server finds and deletes the rate of "+readAs+" for "+value, func() {
			from, to := s.currencyPair(shared)
			id, kept := store(from, to, readAs), store(from, to, "2026-01-01")
			path := "/v1/exchange-rates/" + from + "/" + to + "/" + value

			found := s.apiData(shared, path)
			s.Require().NotNil(found, "nothing found")
			s.Equal(id, s.str(found, "id"))

			status, res := s.api(shared, http.MethodDelete, path, "")
			s.Equal(http.StatusNoContent, status, "%v", res)
			s.Nil(s.apiData(shared, "/v1/exchange-rates/"+id), "the rate must be deleted")
			s.NotNil(s.apiData(shared, "/v1/exchange-rates/"+kept), "the other rate must stay")
		})
	}

	s.Run("the server reads the year 2020 as a time of today", func() {
		from, to := s.currencyPair(shared)

		stored := s.items(s.apiStore(shared, "/v1/exchange-rates/by-date/2020",
			s.jsonBody(map[string]any{"from": from, "rates": map[string]string{to: "1.5"}})))

		s.Require().Len(stored, 1)
		s.requireToday(stored[0], s.str(stored[0], "attributes", "date"))
	})
}

// TestQuery backs invalidDate, emptyValue and checkQueryNames, with the transactions of a budget.
func (s *RefusedSuite) TestQuery() {
	shared := s.env.shared
	account, budget := s.storeAccount(shared), s.storeBudget(shared)
	days := []string{"2020-06-01", "2025-12-30", "2025-12-31", "2042-03-01", "2042-03-02"}
	for _, day := range days {
		s.storeTransaction(shared, s.withSplit(withdrawal(account, "e2e refused "+randomSuffix(), day, "1"),
			map[string]any{"budget_id": budget}))
	}

	for _, tc := range []struct {
		name, param, value string
		found              []string
	}{
		{"a day that exists, the control", "start", "2042-03-02", days[4:]},
		{"2026-01-0x as 2025-12-31", "start", "2026-01-0x", days[2:]},
		{"2042-02-30 as 2042-03-02", "start", "2042-02-30", days[4:]},
		{"2020 as a time of today", "start", "2020", days[3:]},
		{"the month 13 as no filter", "start", "2042-13-01", days},
		{"an empty date as no filter", "start", "", days},
		{"spaces as no filter", "start", " ", days},
		{"a type without a match, the control", "type", "deposit", []string{}},
		{"an empty type as no filter", "type", "", days},
		{"an unknown name as no filter", "from", "2042-03-02", days},
	} {
		s.Run("the server reads "+tc.name, func() {
			found := make([]string, 0, len(days))
			for _, group := range s.apiAll(shared, "/v1/budgets/"+budget+"/transactions",
				url.Values{tc.param: {tc.value}}) {
				day, _, _ := strings.Cut(s.str(s.items(group, "attributes", "transactions")[0], "date"), "T")
				found = append(found, day)
			}

			s.ElementsMatch(tc.found, found)
		})
	}
}

// TestReversedPeriod backs reversedPeriod: some lists swap the two dates, others return nothing. ff3 cannot tell what
// was meant.
func (s *RefusedSuite) TestReversedPeriod() {
	shared := s.env.shared
	budget := s.storeBudget(shared)
	limit := s.storeBudgetLimit(shared, budget, "2032-04-01", "2032-04-30", "10")
	outside := s.storeBudgetLimit(shared, budget, "2032-06-01", "2032-06-30", "10")
	group, _ := s.storeTransaction(shared, s.withSplit(
		withdrawal(s.storeAccount(shared), "e2e refused "+randomSuffix(), "2032-04-05", "1"),
		map[string]any{"budget_id": budget}))
	period, reversed := url.Values{"start": {"2032-04-01"}, "end": {"2032-04-30"}},
		url.Values{"start": {"2032-04-30"}, "end": {"2032-04-01"}}

	s.Run("the server swaps the dates for the limits of a budget", func() {
		path := "/v1/budgets/" + budget + "/limits"
		s.ElementsMatch([]string{limit, outside}, s.ids(s.apiAll(shared, path, url.Values{})), "the control")

		s.Equal([]string{limit}, s.ids(s.apiAll(shared, path, period)))
		s.Equal([]string{limit}, s.ids(s.apiAll(shared, path, reversed)))
	})

	s.Run("the server returns no transactions of a budget", func() {
		path := "/v1/budgets/" + budget + "/transactions"
		s.Equal([]string{group}, s.ids(s.apiAll(shared, path, period)), "the control")

		s.Empty(s.ids(s.apiAll(shared, path, reversed)))
	})
}

// TestBodyDates backs missingDay.
func (s *RefusedSuite) TestBodyDates() {
	shared := s.env.shared
	account := s.storeAccount(shared)
	book := func(date string) any {
		return s.apiStore(shared, "/v1/transactions",
			s.jsonBody(withdrawal(account, "e2e refused "+randomSuffix(), date, "1")))
	}
	booked := func(group any) string { return s.str(s.items(group, "attributes", "transactions")[0], "date") }

	for value, readAs := range map[string]string{
		"2026-02-30":                "2026-03-02T00:00:00+00:00",
		"2026-02-30T10:00:00+00:00": "2026-03-02T10:00:00+00:00",
	} {
		s.Run("the server books a transaction of "+value+" on March 2", func() {
			s.Equal(readAs, booked(book(value)))
		})
	}

	s.Run("the server books a transaction of 2026-13-01 on today", func() {
		group := book("2026-13-01")

		s.requireToday(group, booked(group))
	})

	s.Run("the server ignores 2026-13-01 in the update of a transaction", func() {
		id, journal := s.storeTransaction(shared, withdrawal(account, "e2e refused "+randomSuffix(), "2026-05-03", "1"))

		s.requirePut("/v1/transactions/"+id, s.jsonBody(map[string]any{"transactions": []any{
			map[string]any{"transaction_journal_id": journal, "date": "2026-13-01"},
		}}))

		s.Equal("2026-05-03T00:00:00+00:00", booked(s.apiData(shared, "/v1/transactions/"+id)))
	})

	for value, readAs := range map[string]string{"2026-02-30": "2026-03-02", "2026-13-01": "2027-01-01"} {
		s.Run("the server stores an exchange rate with the key "+value+" for "+readAs, func() {
			from, to := s.currencyPair(shared)

			stored := s.items(s.apiStore(shared, "/v1/exchange-rates/by-currencies/"+from+"/"+to,
				s.jsonBody(map[string]string{value: "1.5"})))

			s.Require().Len(stored, 1)
			s.Contains(s.str(stored[0], "attributes", "date"), readAs)
		})
	}

	s.Run("the server repeats a recurrence of 2030-02-30 on March 2", func() {
		body := recurrence("e2e refused "+randomSuffix(), account, s.storeExpenseAccount(shared))
		body["repetitions"] = []any{map[string]any{"type": "yearly", "moment": "2030-02-30"}}

		stored := s.apiStore(shared, "/v1/recurrences", s.jsonBody(body))

		s.Equal([]any{"2030-03-02T00:00:00+00:00"},
			s.items(s.items(stored, "attributes", "repetitions")[0], "occurrences"))
	})
}

// TestBodyText backs checkJSONText, checkJSONValue and the refusal of unknown fields in checkBody, with bodies that
// give a budget a new name. All answers are a success.
func (s *RefusedSuite) TestBodyText() {
	shared := s.env.shared

	for _, tc := range []struct {
		name string
		// format is the body, with a verb for the new name.
		format  string
		renamed bool
	}{
		{"a right body, the control", `{"name":"%s"}`, true},
		{"a byte that is not UTF-8", "{\"name\":\"%s\",\"notes\":\"\xfc\"}", false},
		{"a byte order mark", "\ufeff" + `{"name":"%s"}`, false},
		{"an unpaired surrogate", `{"name":"%s","notes":"\ud800"}`, false},
		{"a second value", `{"name":"%s"} {}`, false},
		{"a missing bracket", `{"name":"%s"`, false},
		{"an unknown field", `{"title":"%s"}`, false},
		{"a duplicate field, of which it takes the last", `{"name":"e2e first","name":"%s"}`, true},
	} {
		s.Run(fmt.Sprintf("the server reports success for %s; new name: %t", tc.name, tc.renamed), func() {
			path, name := "/v1/budgets/"+s.storeBudget(shared), newBudgetName()
			before := s.str(s.apiData(shared, path), "attributes", "name")

			s.requirePut(path, fmt.Sprintf(tc.format, name))

			want := before
			if tc.renamed {
				want = name
			}
			s.Equal(want, s.str(s.apiData(shared, path), "attributes", "name"))
		})
	}
}

// TestErrors has values that the API description allows and the server does not take. The overlay corrects them.
func (s *RefusedSuite) TestErrors() {
	shared := s.env.shared

	for _, chart := range []string{"account/overview", "balance/balance"} {
		s.Run("chart/"+chart+" rejects preselected=empty", func() {
			status, res := s.api(shared, http.MethodGet,
				"/v1/chart/"+chart+"?start=2034-08-01&end=2034-08-31&preselected=empty", "")

			s.Equal(http.StatusUnprocessableEntity, status, "%v", res)
			s.Equal("The selected preselected is invalid.", s.str(res, "message"))
		})
	}

	// With a number, the same body works, see [BudgetsSuite.TestStoreLimit].
	s.Run("a budget limit with currency_id as text is a server error", func() {
		body := s.jsonBody(map[string]string{
			"start": "2027-04-01", "end": "2027-04-30", "amount": "100",
			"currency_id": s.str(s.apiData(shared, "/v1/currencies/USD"), "id"),
		})

		status, res := s.api(shared, http.MethodPost, "/v1/budgets/"+s.storeBudget(shared)+"/limits", body)

		s.Equal(http.StatusInternalServerError, status, "%v", res)
		s.Contains(s.str(res, "message"), "must be of type ?int, string given")
	})
}

// TestFresh needs an instance of its own: a recurrence with a wrong day breaks the list of all recurrences, and the
// highest ID can be given to one category only.
func (s *RefusedSuite) TestFresh() {
	fresh := s.env.fresh(s.T())

	// This backs maxPathID.
	s.Run("the server reads a larger ID in a path as 2147483646", func() {
		const highest = "2147483646"
		s.sql(fresh, "UPDATE categories SET id = "+highest+" WHERE id = "+s.storeCategory(fresh))

		for _, id := range []string{"2147483647", "99999999999999999999"} {
			found := s.apiData(fresh, "/v1/categories/"+id)
			s.Require().NotNil(found, "nothing found for %s", id)
			s.Equal(highest, s.str(found, "id"), id)
		}
	})

	// This backs missingDay.
	s.Run("the server stores a recurrence of the month 13 and then fails to list any", func() {
		s.storeRecurrence(fresh)
		s.Len(s.apiAll(fresh, "/v1/recurrences", nil), 1)
		body := recurrence("e2e refused "+randomSuffix(), s.storeAccount(fresh), s.storeExpenseAccount(fresh))
		body["repetitions"] = []any{map[string]any{"type": "yearly", "moment": "2030-13-01"}}

		status, res := s.api(fresh, http.MethodPost, "/v1/recurrences", s.jsonBody(body))
		s.Equal(http.StatusInternalServerError, status, "%v", res)

		status, res = s.api(fresh, http.MethodGet, "/v1/recurrences", "")
		s.Equal(http.StatusInternalServerError, status, "%v", res)
	})
}

// requirePut sends body to PUT /api+path on the shared instance and requires 200.
func (s *RefusedSuite) requirePut(path, body string) {
	s.T().Helper()

	status, res := s.api(s.env.shared, http.MethodPut, path, body)
	s.Require().Equal(http.StatusOK, status, "PUT %s %s: %v", path, body, res)
}

// requireToday requires that date, a date of the object that the server has just stored, is the day on which it did so.
// Midnight can lie between the two times, so the day before passes too.
func (s *RefusedSuite) requireToday(object any, date string) {
	s.T().Helper()

	created, err := time.Parse(time.RFC3339, s.str(object, "attributes", "created_at"))
	s.Require().NoError(err)
	day, _, _ := strings.Cut(date, "T")
	s.Contains([]string{created.Format(time.DateOnly), created.AddDate(0, 0, -1).Format(time.DateOnly)}, day)
}
