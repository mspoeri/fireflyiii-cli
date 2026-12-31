//go:build e2e

package e2e_test

import (
	"slices"
	"strings"
)

// accountUpdateFields returns the body fields of `accounts update`, the properties of AccountUpdate in the spec plus
// liability_direction and the object group, which the overlay adds (docs/firefly-iii-api.md, "Body fields"). A get
// response holds more fields, so a read-modify-write pipe strips it to these.
func accountUpdateFields() []string {
	return []string{
		"account_number", "account_role", "active", "bic", "credit_card_type", "currency_code", "currency_id", "iban",
		"include_net_worth", "interest", "interest_period", "latitude", "liability_direction", "liability_type",
		"longitude", "monthly_payment_date", "name", "notes", "object_group_id", "object_group_title", "opening_balance",
		"opening_balance_date", "order", "virtual_balance", "zoom_level",
	}
}

// AccountsSuite covers the accounts group. Accounts belong to the owner, whom all suites share, so every test works
// on asset accounts it created itself with a unique name, and lists are only searched for those.
type AccountsSuite struct {
	groupSuite
}

// account returns the attributes of the account id on f, read through the API, or nil if it does not exist.
func (s *AccountsSuite) account(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/accounts/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// storeLiability creates a loan with a unique name that somebody owes the owner (liability direction credit) on f
// through the API, not the CLI, and returns its id.
func (s *AccountsSuite) storeLiability(f *firefly) string {
	s.T().Helper()

	body := s.jsonBody(map[string]string{
		"name":                newAccountName(),
		"type":                "liability",
		"liability_type":      "loan",
		"liability_direction": "credit",
		"interest":            "0",
		"interest_period":     "monthly",
		"currency_code":       seededPrimaryCurrency,
	})

	return s.str(s.apiStore(f, "/v1/accounts", body), "id")
}

func (s *AccountsSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		name := newAccountName()

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: assetAccount(name)}, "accounts", "store"))

		s.Equal("accounts", s.str(stored, "data", "type"))
		s.Equal(name, s.str(stored, "data", "attributes", "name"))
		s.Equal("asset", s.str(stored, "data", "attributes", "type"))
		s.Equal(name, s.str(s.account(shared, s.str(stored, "data", "id")), "name"), "the account must exist")
	})

	s.Run("a taken name is rejected with the field message", func() {
		name := newAccountName()
		s.apiStore(shared, "/v1/accounts", assetAccount(name))

		res := s.runWith(shared, cliInput{stdin: assetAccount(name)}, "accounts", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This account name is already in use\.\n`+
			`  name: This account name is already in use\.$`)
	})
}

func (s *AccountsSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the account by id", func() {
		id := s.storeAccount(shared)

		account := s.requireJSON(s.run(shared, "accounts", "get", id))

		s.Equal("accounts", s.str(account, "data", "type"))
		s.Equal(id, s.str(account, "data", "id"))
		s.Equal(s.str(s.account(shared, id), "name"), s.str(account, "data", "attributes", "name"))
	})

	s.Run("get --date prints the balance of that day, --start and --end the difference in the range", func() {
		id := s.storeAccount(shared)
		s.storeTransaction(shared, withdrawal(id, "e2e balance "+randomSuffix(), "2026-01-10", "5"))
		s.storeTransaction(shared, withdrawal(id, "e2e balance "+randomSuffix(), "2026-02-10", "2"))

		for date, want := range map[string]string{"2026-01-09": "0", "2026-01-31": "-5", "2026-02-28": "-7"} {
			account := s.requireJSON(s.run(shared, "accounts", "get", "--date", date, id))
			s.equalDecimal(want, s.str(account, "data", "attributes", "current_balance"), "balance on %s", date)
		}
		for start, want := range map[string]string{"2026-01-01": "-7", "2026-02-01": "-2"} {
			account := s.requireJSON(s.run(shared, "accounts", "get", "--start", start, "--end", "2026-02-28", id))
			s.equalDecimal(want, s.str(account, "data", "attributes", "balance_difference"), "difference from %s", start)
		}
	})
}

func (s *AccountsSuite) TestList() {
	shared := s.env.shared
	id := s.storeAccount(shared)

	s.Run("list --type asset contains the own account", func() {
		s.Contains(s.ids(s.allPages(shared, "accounts", "list", "--type", "asset")), id)
	})

	s.Run("list --type expense does not contain the own asset account", func() {
		s.NotContains(s.ids(s.allPages(shared, "accounts", "list", "--type", "expense")), id)
	})

	s.Run("list --active leaves out an inactive account, --active=false the active ones", func() {
		body := strings.Replace(assetAccount(newAccountName()), "{", `{"active":false,`, 1)
		inactive := s.str(s.apiStore(shared, "/v1/accounts", body), "id")

		s.Contains(s.ids(s.allPages(shared, "accounts", "list", "--type", "asset")), inactive)
		active := s.ids(s.allPages(shared, "accounts", "list", "--type", "asset", "--active"))
		s.Contains(active, id)
		s.NotContains(active, inactive)
		others := s.ids(s.allPages(shared, "accounts", "list", "--type", "asset", "--active=false"))
		s.Contains(others, inactive)
		s.NotContains(others, id, "--active=false must be sent, not left out")
	})

	s.Run("list --date prints the balance of that day, --start and --end the difference in the range", func() {
		account := s.storeAccount(shared)
		s.storeTransaction(shared, withdrawal(account, "e2e balance "+randomSuffix(), "2026-01-10", "5"))
		s.storeTransaction(shared, withdrawal(account, "e2e balance "+randomSuffix(), "2026-02-10", "2"))
		// attribute returns the attribute name of the own account in the list with flags.
		attribute := func(name string, flags ...string) string {
			items := s.allPages(shared, "accounts", "list", append(flags, "--type", "asset")...)
			i := slices.Index(s.ids(items), account)
			s.Require().GreaterOrEqual(i, 0, "account %s not in the list", account)

			return s.str(items[i], "attributes", name)
		}

		s.equalDecimal("0", attribute("current_balance", "--date", "2026-01-09"))
		s.equalDecimal("-5", attribute("current_balance", "--date", "2026-01-31"))
		s.equalDecimal("-5", attribute("balance_difference", "--start", "2026-01-01", "--end", "2026-01-31"))
		s.equalDecimal("-2", attribute("balance_difference", "--start", "2026-02-01", "--end", "2026-02-28"))
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.storeAccount(shared)
		}

		s.requireSecondPage(shared, "accounts")
	})
}

func (s *AccountsSuite) TestListTransaction() {
	shared := s.env.shared
	id := s.storeAccount(shared)
	group, journal := s.storeTransaction(shared, withdrawal(id, "e2e withdrawal "+randomSuffix(), "2026-05-03",
		"12.34"))

	s.Run("list-transaction contains the transaction of the own account", func() {
		transactions := s.allPages(shared, "accounts", "list-transaction", id)

		s.Require().Equal([]string{group}, s.ids(transactions))
		splits := s.items(transactions[0], "attributes", "transactions")
		s.Require().Len(splits, 1)
		s.Equal(journal, s.str(splits[0], "transaction_journal_id"))
	})

	s.Run("list-transaction filters by date range", func() {
		in := s.allPages(shared, "accounts", "list-transaction", "--start", "2026-05-01", "--end", "2026-05-31", id)
		s.Contains(s.ids(in), group)

		out := s.allPages(shared, "accounts", "list-transaction", "--start", "2026-06-01", "--end", "2026-06-30", id)
		s.NotContains(s.ids(out), group)
	})

	// If this succeeds, correct docs/known-limits.md, "Unexpected values".
	s.Run("list-transaction of a single day is rejected with the field messages", func() {
		res := s.run(shared, "accounts", "list-transaction", "--start", "2026-05-01", "--end", "2026-05-01", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The start .*\n`+
			`  end: The end must be a date after start\.\n  start: The start must be a date before end\.$`)
	})

	// The spec calls the parameter type, which 6.7.25 ignores silently; the overlay renames it to types
	// (docs/firefly-iii-api.md, "Query parameters"). The account has a transaction of both types, so each list proves
	// the filter.
	s.Run("list-transaction --types lists only the transactions of the type", func() {
		deposit, _ := s.storeTransaction(shared, map[string]any{"transactions": []any{map[string]any{
			"type": "deposit", "description": "e2e deposit " + randomSuffix(), "date": "2026-05-04", "amount": "1",
			"source_name": "e2e employer " + randomSuffix(), "destination_id": id,
		}}})

		s.ElementsMatch([]string{group, deposit}, s.ids(s.allPages(shared, "accounts", "list-transaction", id)))
		s.Equal([]string{group},
			s.ids(s.allPages(shared, "accounts", "list-transaction", "--types", "withdrawal", id)))
		s.Equal([]string{deposit},
			s.ids(s.allPages(shared, "accounts", "list-transaction", "--types", "deposit", id)))
	})
}

func (s *AccountsSuite) TestListPiggyBank() {
	shared := s.env.shared

	s.Run("list-piggy-bank contains the piggy bank of the own account", func() {
		id := s.storeAccount(shared)
		piggy := s.storePiggyBank(shared, id)

		s.Contains(s.ids(s.allPages(shared, "accounts", "list-piggy-bank", id)), piggy)
	})
}

func (s *AccountsSuite) TestListAttachment() {
	shared := s.env.shared

	s.Run("list-attachment contains the attachment of the own account", func() {
		id := s.storeAccount(shared)
		attachment := s.storeAttachment(shared, "Account", id)

		s.Contains(s.ids(s.allPages(shared, "accounts", "list-attachment", id)), attachment)
	})
}

func (s *AccountsSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		id := s.storeAccount(shared)
		name := newAccountName()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"name":"` + name + `"}`}, "accounts", "update", id))

		s.Equal(name, s.str(updated, "data", "attributes", "name"))
		s.Equal(name, s.str(s.account(shared, id), "name"))
	})

	// Unknown fields are refused (docs/architecture.md, "Request validation"):
	// `accounts get 42 | jq '.data.attributes' | accounts update 42` exits 2 and sends nothing.
	s.Run("update of the unstripped attributes of a get response exits 2, names every unknown field, sends nothing",
		func() {
			id := s.storeAccount(shared)
			before := s.account(shared, id)
			attributes := s.field(s.requireJSON(s.run(shared, "accounts", "get", id)), "data", "attributes")

			res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "accounts", "update", id)

			unknown := s.unknownFields(attributes, accountUpdateFields())
			s.Contains(unknown, "created_at")
			s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+unknown)
			after := s.account(shared, id)
			s.Equal(s.str(before, "updated_at"), s.str(after, "updated_at"), "the account must be unchanged")
		})

	s.Run("update changes the liability direction of the own liability", func() {
		id := s.storeLiability(shared)

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"liability_direction":"debit"}`},
			"accounts", "update", id))

		s.Equal("debit", s.str(updated, "data", "attributes", "liability_direction"))
		s.Equal("debit", s.str(s.account(shared, id), "liability_direction"))
	})

	s.Run("update to a taken name is rejected with the field message", func() {
		taken := newAccountName()
		s.apiStore(shared, "/v1/accounts", assetAccount(taken))
		id := s.storeAccount(shared)

		res := s.runWith(shared, cliInput{stdin: `{"name":"` + taken + `"}`}, "accounts", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: .*\n  name: `)
	})
}

// storeLocatedAccount creates an asset account with a location on f through the API, not the CLI, and returns its id.
func (s *groupSuite) storeLocatedAccount(f *firefly) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/accounts", s.jsonBody(map[string]any{
		"name": newAccountName(), "type": "asset", "account_role": "defaultAsset",
		"latitude": 51.5, "longitude": 5.25, "zoom_level": 6,
	})), "id")
}

// storeGroupedAccount creates an asset account in the object group title, which the server creates if there is none of
// that title, on f through the API, not the CLI. It returns the ids of the account and of the group.
func (s *AccountsSuite) storeGroupedAccount(f *firefly, title string) (string, string) {
	s.T().Helper()

	body := s.jsonBody(map[string]string{
		"name": newAccountName(), "type": "asset", "account_role": "defaultAsset", "object_group_title": title,
	})
	account := s.apiStore(f, "/v1/accounts", body)

	return s.str(account, "id"), s.str(account, "attributes", "object_group_id")
}

// requireGroup requires that the account id on f, read through the API, is in the object group with groupID and title.
func (s *AccountsSuite) requireGroup(f *firefly, id, groupID, title string) {
	s.T().Helper()

	account := s.account(f, id)
	s.Require().Equal(groupID, s.field(account, "object_group_id"), "object group of account %s", id)
	s.Require().Equal(title, s.field(account, "object_group_title"), "object group of account %s", id)
}

// TestStoreObjectGroup covers the object group of a new account. The spec has the fields only in the answer, the
// overlay adds them to the body.
func (s *AccountsSuite) TestStoreObjectGroup() {
	shared := s.env.shared

	// grouped returns the body of an asset account with one more field.
	grouped := func(field, value string) string {
		return s.jsonBody(map[string]string{
			"name": newAccountName(), "type": "asset", "account_role": "defaultAsset", field: value,
		})
	}

	s.Run("store with a new title creates the object group", func() {
		title := newObjectGroupTitle()

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: grouped("object_group_title", title)}, "accounts",
			"store"))

		s.Equal(title, s.str(stored, "data", "attributes", "object_group_title"))
		s.requireGroup(shared, s.str(stored, "data", "id"), s.str(stored, "data", "attributes", "object_group_id"), title)
	})

	s.Run("store with the title or the id of an object group puts the account into it", func() {
		title := newObjectGroupTitle()
		_, group := s.storeGroupedAccount(shared, title)

		for field, value := range map[string]string{"object_group_title": title, "object_group_id": group} {
			stored := s.requireJSON(s.runWith(shared, cliInput{stdin: grouped(field, value)}, "accounts", "store"))

			s.requireGroup(shared, s.str(stored, "data", "id"), group, title)
		}
	})

	s.Run("store with the id of an object group that does not exist is rejected with the field message", func() {
		res := s.runWith(shared, cliInput{stdin: grouped("object_group_id", unknownID)}, "accounts", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The value of object group id is unknown\.\n`+
			`  object_group_id: The value of object group id is unknown\.$`)
	})
}

// TestUpdateObjectGroup covers the object group of an existing account.
func (s *AccountsSuite) TestUpdateObjectGroup() {
	shared := s.env.shared

	s.Run("update puts an account without object group into one", func() {
		id, title := s.storeAccount(shared), newObjectGroupTitle()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]string{
			"object_group_title": title,
		})}, "accounts", "update", id))

		s.requireGroup(shared, id, s.str(updated, "data", "attributes", "object_group_id"), title)
	})

	s.Run("update moves the account to another object group by title and by id", func() {
		title := newObjectGroupTitle()
		_, group := s.storeGroupedAccount(shared, title)

		for field, value := range map[string]string{"object_group_title": title, "object_group_id": group} {
			id, _ := s.storeGroupedAccount(shared, newObjectGroupTitle())

			s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]string{field: value})}, "accounts",
				"update", id))

			s.requireGroup(shared, id, group, title)
		}
	})

	// A get response holds both fields.
	s.Run("update takes the id and the title of the same object group, and refuses those of different ones", func() {
		title := newObjectGroupTitle()
		id, group := s.storeGroupedAccount(shared, title)
		_, otherGroup := s.storeGroupedAccount(shared, newObjectGroupTitle())

		s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]string{
			"object_group_id": group, "object_group_title": title,
		})}, "accounts", "update", id))
		s.requireGroup(shared, id, group, title)

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]string{
			"object_group_id": otherGroup, "object_group_title": title,
		})}, "accounts", "update", id)
		s.requireFailure(res, 1, `(?m)^error: invalid request: accounts update: .*\bobject_group_title\b`)
		s.requireGroup(shared, id, group, title)
	})

	// A get response has null for an account without a location.
	s.Run("update with a null location is refused only for an account with a location", func() {
		body := cliInput{stdin: s.jsonBody(location(nil, nil, nil))}

		s.requireJSON(s.runWith(shared, body, "accounts", "update", s.storeAccount(shared)))

		res := s.runWith(shared, body, "accounts", "update", s.storeLocatedAccount(shared))
		s.requireFailure(res, 1, `(?m)^error: invalid request: accounts update: .*\blocation\b`)
	})

	s.Run("update with a valid id and an empty or null title takes the account out of its object group", func() {
		for _, title := range []any{"", nil} {
			id, group := s.storeGroupedAccount(shared, newObjectGroupTitle())

			s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]any{
				"object_group_id": group, "object_group_title": title,
			})}, "accounts", "update", id))

			s.Nil(s.field(s.account(shared, id), "object_group_id"), "title %v", title)
			s.Nil(s.field(s.account(shared, id), "object_group_title"), "title %v", title)
		}
	})

	for name, body := range map[string]string{
		"an empty title": `{"object_group_title":""}`,
		"a null title":   `{"object_group_title":null}`,
		"the id 0":       `{"object_group_id":"0"}`,
	} {
		s.Run("update with "+name+" takes the account out of its object group", func() {
			id, _ := s.storeGroupedAccount(shared, newObjectGroupTitle())

			s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "accounts", "update", id))

			s.Nil(s.field(s.account(shared, id), "object_group_id"))
			s.Nil(s.field(s.account(shared, id), "object_group_title"))
		})
	}

	for name, tc := range map[string]struct{ body, message string }{
		"a null id":   {`{"object_group_id":null}`, `The object group id must be a number\.`},
		"an empty id": {`{"object_group_id":""}`, `The object group id must be a number\.`},
		"an id that does not exist": {
			`{"object_group_id":"` + unknownID + `"}`, `The value of object group id is unknown\.`,
		},
	} {
		s.Run("update with "+name+" is rejected and keeps the object group", func() {
			title := newObjectGroupTitle()
			id, group := s.storeGroupedAccount(shared, title)

			res := s.runWith(shared, cliInput{stdin: tc.body}, "accounts", "update", id)

			s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: `+tc.message+`\n  object_group_id: `+tc.message+`$`)
			s.requireGroup(shared, id, group, title)
		})
	}

	s.Run("update without the fields keeps the object group", func() {
		title := newObjectGroupTitle()
		id, group := s.storeGroupedAccount(shared, title)

		s.requireJSON(s.runWith(shared, cliInput{stdin: `{"notes":"e2e notes"}`}, "accounts", "update", id))

		s.requireGroup(shared, id, group, title)
	})
}

func (s *AccountsSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own account and prints nothing", func() {
		id := s.storeAccount(shared)

		res := s.run(shared, "accounts", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.account(shared, id), "the account must be deleted")
	})
}
