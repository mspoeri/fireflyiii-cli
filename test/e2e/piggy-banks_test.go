//go:build e2e

package e2e_test

import (
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// piggyBankUpdateFields returns the body fields of `piggy-banks update`, the properties of PiggyBankUpdate in the spec.
func piggyBankUpdateFields() []string {
	return []string{
		"accounts", "name", "notes", "object_group_id", "object_group_title", "order", "start_date", "target_amount",
		"target_date", "transaction_currency_id",
	}
}

// piggyBankAccountUpdateFields returns the fields of an item of accounts in the body of `piggy-banks update`, the
// properties of PiggyBankAccountUpdate in the spec.
func piggyBankAccountUpdateFields() []string {
	return []string{"account_id", "current_amount"}
}

// PiggyBanksSuite covers the piggy-banks group. Piggy banks belong to the owner, whom all suites share, so every test
// works on piggy banks it created itself with a unique name, on asset accounts it created itself. The bodies of store
// are written the way the server needs them (docs/firefly-iii-api.md, "Body fields"): account_id in the items of
// accounts and a transaction currency.
type PiggyBanksSuite struct {
	groupSuite
}

// newPiggyBankName returns a unique piggy bank name.
func newPiggyBankName() string {
	return "e2e piggy bank " + randomSuffix()
}

// piggyBank returns the body of `piggy-banks store` for a piggy bank named name with a target of 100 in the primary
// currency on the asset account accountID, with nothing saved yet.
func piggyBank(name, accountID string) map[string]any {
	return map[string]any{
		"name":                    name,
		"accounts":                []any{map[string]any{"account_id": accountID, "current_amount": "0"}},
		"target_amount":           "100",
		"start_date":              "2030-01-01",
		"transaction_currency_id": seededPrimaryCurrencyID,
	}
}

// fundedAccount creates an asset account with a unique name and an opening balance of 500 on f through the API, not
// the CLI, and returns its id. Money can be put into a piggy bank only from a balance.
func (s *PiggyBanksSuite) fundedAccount(f *firefly) string {
	s.T().Helper()

	body := s.jsonBody(map[string]string{
		"name":                 newAccountName(),
		"type":                 "asset",
		"account_role":         "defaultAsset",
		"opening_balance":      "500",
		"opening_balance_date": "2026-01-01",
	})

	return s.str(s.apiStore(f, "/v1/accounts", body), "id")
}

// piggy returns the attributes of the piggy bank id on f, read through the API, or nil if it does not exist.
func (s *PiggyBanksSuite) piggy(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/piggy-banks/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// piggyBankNames returns the names of all piggy banks on f, read through the API.
func (s *PiggyBanksSuite) piggyBankNames(f *firefly) []string {
	s.T().Helper()

	piggyBanks := s.apiAll(f, "/v1/piggy-banks", nil)
	names := make([]string, 0, len(piggyBanks))
	for _, piggyBank := range piggyBanks {
		names = append(names, s.str(piggyBank, "attributes", "name"))
	}

	return names
}

// eventAmounts returns the amounts of the events of the piggy bank id on f, read through the API.
func (s *PiggyBanksSuite) eventAmounts(f *firefly, id string) []string {
	s.T().Helper()

	events := s.apiAll(f, "/v1/piggy-banks/"+id+"/events", nil)
	amounts := make([]string, 0, len(events))
	for _, event := range events {
		amounts = append(amounts, s.str(event, "attributes", "amount"))
	}

	return amounts
}

func (s *PiggyBanksSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		account := s.storeAccount(shared)
		name := newPiggyBankName()
		groupTitle := "e2e object group " + randomSuffix()
		body := piggyBank(name, account)
		body["notes"] = "e2e"
		body["object_group_title"] = groupTitle

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "piggy-banks", "store"))

		s.Equal("piggy_banks", s.str(stored, "data", "type"))
		s.Equal(name, s.str(stored, "data", "attributes", "name"))
		s.Equal("e2e", s.str(stored, "data", "attributes", "notes"))
		s.Equal(groupTitle, s.str(stored, "data", "attributes", "object_group_title"))
		s.Equal(seededPrimaryCurrency, s.str(stored, "data", "attributes", "currency_code"))
		s.equalDecimal("100", s.str(stored, "data", "attributes", "target_amount"))
		accounts := s.items(stored, "data", "attributes", "accounts")
		s.Require().Len(accounts, 1, "accounts: %v", accounts)
		s.Equal(account, s.str(accounts[0], "account_id"))
		s.Equal(name, s.str(s.piggy(shared, s.str(stored, "data", "id")), "name"), "the piggy bank must exist")
	})

	// The account has the same currency, because the server refuses another one.
	s.Run("store takes the currency as transaction_currency_id", func() {
		usd := s.str(s.apiData(shared, "/v1/currencies/USD"), "id")
		account := s.str(s.apiStore(shared, "/v1/accounts", s.jsonBody(map[string]any{
			"name": newAccountName(), "type": "asset", "account_role": "defaultAsset", "currency_id": usd,
		})), "id")
		body := piggyBank(newPiggyBankName(), account)
		body["transaction_currency_id"] = usd

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "piggy-banks", "store"))

		s.Equal("USD", s.str(s.piggy(shared, s.str(stored, "data", "id")), "currency_code"))
	})

	s.Run("store rejects an unknown body field with exit code 2 and sends nothing", func() {
		name := newPiggyBankName()
		body := piggyBank(name, s.storeAccount(shared))
		body["left_to_save"] = "100"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "piggy-banks", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: left_to_save")
		s.NotContains(s.piggyBankNames(shared), name, "the piggy bank must not exist")
	})

	s.Run("store rejects an unknown field of an account item with its path", func() {
		name := newPiggyBankName()
		body := piggyBank(name, s.storeAccount(shared))
		body["accounts"] = []any{map[string]any{
			"account_id": s.storeAccount(shared), "current_amount": "0", "pc_current_amount": "0",
		}}

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "piggy-banks", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: accounts[0].pc_current_amount")
		s.NotContains(s.piggyBankNames(shared), name, "the piggy bank must not exist")
	})

	s.Run("store rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		name := newPiggyBankName()
		body := piggyBank(name, s.storeAccount(shared))
		body["target_amount"] = 100

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "piggy-banks", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: target_amount: expected string, got number")
		s.NotContains(s.piggyBankNames(shared), name, "the piggy bank must not exist")
	})

	s.Run("a piggy bank without currency is rejected with one line per field and message", func() {
		body := piggyBank(newPiggyBankName(), s.storeAccount(shared))
		delete(body, "transaction_currency_id")

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "piggy-banks", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The transaction currency id field is required when `+
			`transaction currency code is not present\. \(and 2 more errors\)\n  transaction_currency_code: `)
		for _, line := range []string{
			"  transaction_currency_code: The transaction currency code field is required when transaction currency " +
				"id is not present.",
			"  transaction_currency_id: The transaction currency id field is required when transaction currency " +
				"code is not present.",
			`  transaction_currency_id: Please set either "transaction_currency_id" or "transaction_currency_code".`,
		} {
			s.Contains(strings.Split(res.stderr, "\n"), line)
		}
	})

	s.Run("a taken name is rejected with the field message", func() {
		account := s.storeAccount(shared)
		name := newPiggyBankName()
		s.apiStore(shared, "/v1/piggy-banks", s.jsonBody(piggyBank(name, account)))

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(piggyBank(name, account))}, "piggy-banks", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The name of the piggy bank must be unique\.\n`+
			`  name: The name of the piggy bank must be unique\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		account := s.storeAccount(shared)
		names := []string{newPiggyBankName(), newPiggyBankName(), newPiggyBankName()}
		invalid := piggyBank(names[1], account)
		invalid["bogus"] = 1
		stdin := `{"body":` + s.jsonBody(piggyBank(names[0], account)) + "}\n" +
			`{"body":` + s.jsonBody(invalid) + "}\n" +
			`{"body":` + s.jsonBody(piggyBank(names[2], account)) + "}\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "piggy-banks", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(names[i], s.str(s.decodeJSON(lines[i].Body), "data", "attributes", "name"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		stored := s.piggyBankNames(shared)
		s.Contains(stored, names[0])
		s.NotContains(stored, names[1], "the piggy bank of the invalid line must not exist")
		s.Contains(stored, names[2])
	})
}

func (s *PiggyBanksSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the piggy bank by id", func() {
		id := s.storePiggyBank(shared, s.storeAccount(shared))

		got := s.requireJSON(s.run(shared, "piggy-banks", "get", id))

		// 6.7.23 answers a store with the type piggy_banks, and a get with piggy-banks.
		s.Equal("piggy-banks", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(s.str(s.piggy(shared, id), "name"), s.str(got, "data", "attributes", "name"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "piggy-banks", "get", unknownID))
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "piggy-banks", "get"),
			"error: usage error: piggy-banks get: missing argument <id>, see 'ff3 help piggy-banks get'")
	})
}

func (s *PiggyBanksSuite) TestList() {
	shared := s.env.shared
	id := s.storePiggyBank(shared, s.storeAccount(shared))

	s.Run("list contains the own piggy bank", func() {
		s.Contains(s.ids(s.allPages(shared, "piggy-banks", "list")), id)
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.storePiggyBank(shared, s.storeAccount(shared))
		}

		s.requireSecondPage(shared, "piggy-banks")
	})

	s.Run("a date flag is an unknown flag of the operation", func() {
		s.requireUsage(s.run(shared, "piggy-banks", "list", "--start", "2030-01-01"),
			"error: invalid flag: flag provided but not defined: -start")
	})
}

func (s *PiggyBanksSuite) TestListAccount() {
	shared := s.env.shared

	s.Run("list-account contains the own account of the own piggy bank", func() {
		account := s.storeAccount(shared)
		id := s.storePiggyBank(shared, account)

		accounts := s.allPages(shared, "piggy-banks", "list-account", id)

		s.Equal([]string{account}, s.ids(accounts))
		s.Equal("accounts", s.str(accounts[0], "type"))
	})

	s.Run("list-account of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "piggy-banks", "list-account", unknownID))
	})
}

func (s *PiggyBanksSuite) TestListAttachment() {
	shared := s.env.shared

	s.Run("list-attachment contains the attachment of the own piggy bank", func() {
		id := s.storePiggyBank(shared, s.storeAccount(shared))
		attachment := s.storeAttachment(shared, "PiggyBank", id)

		s.Contains(s.ids(s.allPages(shared, "piggy-banks", "list-attachment", id)), attachment)
	})

	s.Run("list-attachment of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "piggy-banks", "list-attachment", unknownID))
	})
}

func (s *PiggyBanksSuite) TestListEvent() {
	shared := s.env.shared

	// The event comes from changing current_amount through `piggy-banks update` (docs/development.md, "Writing
	// end-to-end tests"), here sent through the API.
	s.Run("list-event contains the event of the change of the saved amount", func() {
		account := s.fundedAccount(shared)
		id := s.storePiggyBank(shared, account)
		status, res := s.api(shared, http.MethodPut, "/v1/piggy-banks/"+id,
			`{"accounts":[{"account_id":"`+account+`","current_amount":"25"}]}`)
		s.Require().Equal(http.StatusOK, status, "put 25 into piggy bank %s: %v", id, res)

		events := s.allPages(shared, "piggy-banks", "list-event", id)

		s.Require().Len(events, 1, "the own piggy bank has one event: %v", events)
		s.equalDecimal("25", s.str(events[0], "attributes", "amount"))
	})

	s.Run("list-event of a piggy bank without change prints an empty list", func() {
		id := s.storePiggyBank(shared, s.storeAccount(shared))

		s.Empty(s.allPages(shared, "piggy-banks", "list-event", id))
	})

	s.Run("list-event of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "piggy-banks", "list-event", unknownID))
	})
}

func (s *PiggyBanksSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		id := s.storePiggyBank(shared, s.storeAccount(shared))
		name := newPiggyBankName()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"name":"` + name + `","target_amount":"200"}`},
			"piggy-banks", "update", id))

		s.Equal(name, s.str(updated, "data", "attributes", "name"))
		s.Equal(name, s.str(s.piggy(shared, id), "name"))
		s.equalDecimal("200", s.str(s.piggy(shared, id), "target_amount"))
	})

	// The spec offers currency_id and currency_code, which the server ignores.
	s.Run("update changes the currency with transaction_currency_id", func() {
		id := s.storePiggyBank(shared, s.storeAccount(shared))
		usd := s.str(s.apiData(shared, "/v1/currencies/USD"), "id")

		s.requireJSON(s.runWith(shared, cliInput{stdin: `{"transaction_currency_id":"` + usd + `"}`}, "piggy-banks",
			"update", id))

		s.Equal("USD", s.str(s.piggy(shared, id), "currency_code"))
	})

	s.Run("update of the saved amount of an account creates an event", func() {
		account := s.fundedAccount(shared)
		id := s.storePiggyBank(shared, account)
		body := `{"accounts":[{"account_id":"` + account + `","current_amount":"30"}]}`

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "piggy-banks", "update", id))

		s.equalDecimal("30", s.str(updated, "data", "attributes", "current_amount"))
		s.equalDecimal("30", s.str(s.piggy(shared, id), "current_amount"))
		amounts := s.eventAmounts(shared, id)
		s.Require().Len(amounts, 1, "events: %v", amounts)
		s.equalDecimal("30", amounts[0])
	})

	s.Run("a saved amount above the balance is rejected with the field message", func() {
		account := s.storeAccount(shared)
		id := s.storePiggyBank(shared, account)
		body := `{"accounts":[{"account_id":"` + account + `","current_amount":"99999"}]}`

		res := s.runWith(shared, cliInput{stdin: body}, "piggy-banks", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This amount cannot be added to the piggy bank\.\n`+
			`  accounts\.0\.current_amount: This amount cannot be added to the piggy bank\.$`)
		s.Empty(s.eventAmounts(shared, id), "the piggy bank must have no event")
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		id := s.storePiggyBank(shared, s.storeAccount(shared))
		got := s.requireJSON(s.run(shared, "piggy-banks", "get", id))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		name := s.str(attributes, "name")
		attributes["name"] = newPiggyBankName()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "piggy-banks", "update", id)

		// The strict check reports the unknown fields of the items of accounts with their path, sorted with the
		// top-level ones.
		unknown := strings.Split(s.unknownFields(attributes, piggyBankUpdateFields()), ", ")
		for i, account := range s.items(attributes, "accounts") {
			for field := range strings.SplitSeq(s.unknownFields(account, piggyBankAccountUpdateFields()), ", ") {
				unknown = append(unknown, "accounts["+strconv.Itoa(i)+"]."+field)
			}
		}
		slices.Sort(unknown)
		s.Contains(unknown, "created_at")
		s.Contains(unknown, "accounts[0].pc_current_amount")
		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+strings.Join(unknown, ", "))
		s.Equal(name, s.str(s.piggy(shared, id), "name"), "the piggy bank must be unchanged")

		stripped := s.withoutNulls(attributes, []string{"name", "notes", "target_amount"})
		res = s.runWith(shared, cliInput{stdin: s.jsonBody(stripped)}, "piggy-banks", "update", id)

		s.Equal(attributes["name"], s.str(s.requireJSON(res), "data", "attributes", "name"))
		s.Equal(attributes["name"], s.str(s.piggy(shared, id), "name"))
	})

	s.Run("help lists the path argument, the flags and the body fields that update accepts", func() {
		s.requireOperationHelp(s.run(shared, "help", "piggy-banks", "update"), operationHelp{
			usage: "Usage: ff3 [global flags] piggy-banks update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body: []string{
				"accounts", "name", "notes", "object_group_id", "object_group_title", "order", "start_date",
				"target_amount", "target_date", "transaction_currency_id",
			},
		})
	})

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"name":"` + newPiggyBankName() + `"}`}, "piggy-banks", "update",
			unknownID)

		s.requireNotFound(res)
	})
}

// storeGrouped creates a piggy bank on the account accountID in a new object group on f through the API, not the CLI,
// and returns the id of the piggy bank and the id of the object group.
func (s *PiggyBanksSuite) storeGrouped(f *firefly, accountID string) (string, string) {
	s.T().Helper()

	body := piggyBank(newPiggyBankName(), accountID)
	body["object_group_title"] = "e2e object group " + randomSuffix()
	id := s.str(s.apiStore(f, "/v1/piggy-banks", s.jsonBody(body)), "id")

	return id, s.str(s.piggy(f, id), "object_group_id")
}

func (s *PiggyBanksSuite) TestIDs() {
	shared := s.env.shared

	s.Run("store refuses invalid IDs and sends nothing", func() {
		account := s.storeAccount(shared)
		_, group := s.storeGrouped(shared, account)
		for path, fields := range map[string]map[string]any{
			"accounts[0].account_id": {"accounts": []any{map[string]any{"account_id": "+" + account, "current_amount": "0"}}},
			"object_group_id":        {"object_group_id": "+" + group},
		} {
			name := newPiggyBankName()
			body := piggyBank(name, account)
			maps.Copy(body, fields)
			value := "+" + account
			if path == "object_group_id" {
				value = "+" + group
			}

			res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "piggy-banks", "store")

			s.requireInvalidID(res, path, value)
			s.NotContains(s.piggyBankNames(shared), name, "the piggy bank must not exist")
		}
	})

	for _, value := range []any{"", nil} {
		test := removal{"object_group_title", value}
		s.Run("update removes the object group: "+test.name(), func() {
			id, _ := s.storeGrouped(shared, s.storeAccount(shared))

			s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]any{test.field: value})}, "piggy-banks",
				"update", id))

			s.Nil(s.field(s.piggy(shared, id), "object_group_id"))
		})

		s.Run("update leaves an empty ID to the server, which refuses it: "+removal{"object_group_id", value}.name(), func() {
			id, group := s.storeGrouped(shared, s.storeAccount(shared))

			res := s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]any{"object_group_id": value})}, "piggy-banks",
				"update", id)

			s.requireFailure(res, 1, `(?m)^  object_group_id: The object group id must be a number\.$`)
			s.Equal(group, s.str(s.piggy(shared, id), "object_group_id"))
		})
	}

	// 6.7.23 removes a bill from its object group with 0, but not a piggy bank.
	s.Run("the object group 0 means none in store and changes nothing in update", func() {
		body := piggyBank(newPiggyBankName(), s.storeAccount(shared))
		body["object_group_id"] = "0"
		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "piggy-banks", "store"))
		s.Nil(s.field(s.piggy(shared, s.str(stored, "data", "id")), "object_group_id"))
		id, group := s.storeGrouped(shared, s.storeAccount(shared))

		s.requireJSON(s.runWith(shared, cliInput{stdin: `{"object_group_id":"0"}`}, "piggy-banks", "update", id))

		s.Equal(group, s.str(s.piggy(shared, id), "object_group_id"))
	})

	// The flow of docs/scripting.md, get | jq | update.
	s.Run("update takes the IDs of a get response", func() {
		id, group := s.storeGrouped(shared, s.fundedAccount(shared))
		got := s.field(s.requireJSON(s.run(shared, "piggy-banks", "get", id)), "data", "attributes")
		account := s.items(got, "accounts")[0]
		body := s.jsonBody(map[string]any{
			"object_group_id": s.field(got, "object_group_id"),
			"accounts":        []any{map[string]any{"account_id": s.field(account, "account_id"), "current_amount": "7"}},
		})

		s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "piggy-banks", "update", id))

		after := s.piggy(shared, id)
		s.equalDecimal("7", s.str(after, "current_amount"))
		s.Equal(group, s.str(after, "object_group_id"))
	})
}

func (s *PiggyBanksSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own piggy bank and prints nothing", func() {
		account := s.storeAccount(shared)
		id := s.storePiggyBank(shared, account)

		res := s.run(shared, "piggy-banks", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.piggy(shared, id), "the piggy bank must be deleted")
		s.NotNil(s.apiData(shared, "/v1/accounts/"+account), "the account must still exist")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "piggy-banks", "delete", unknownID))
	})
}

func (s *PiggyBanksSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help piggy-banks lists the verbs of the group", func() {
		res := s.run(shared, "help", "piggy-banks")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{
			"delete", "get", "list", "list-account", "list-attachment", "list-event", "store", "update",
		} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "piggy-banks", "frob"),
			`error: usage error: unknown command "piggy-banks frob", see 'ff3 help piggy-banks'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "piggy-banks"),
			"error: usage error: no command given, see 'ff3 help piggy-banks'")
	})
}
