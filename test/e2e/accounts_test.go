//go:build e2e

package e2e_test

import (
	"net/url"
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

// accountTypeFilter is the value list of the query enum AccountTypeFilter, the --type flag of `accounts list`, in
// spec order.
const accountTypeFilter = "all, asset, cash, expense, revenue, special, hidden, liability, liabilities, " +
	"Default account, Cash account, Asset account, Expense account, Revenue account, Initial balance account, " +
	"Beneficiary account, Import account, Reconciliation account, Loan, Debt, Mortgage"

// The values of enums in the bodies of `accounts store` and `accounts update`, sorted by name as the CLI prints them,
// without the null that the spec lists for all but the account type.
const (
	accountTypes        = "asset, cash, expense, import, initial-balance, liabilities, liability, reconciliation, revenue"
	accountRoles        = "cashWalletAsset, ccAsset, defaultAsset, savingAsset, sharedAsset"
	liabilityDirections = "credit, debit"
)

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

// assetAccountNames returns the names of all asset accounts on f, read through the API.
func (s *AccountsSuite) assetAccountNames(f *firefly) []string {
	s.T().Helper()

	accounts := s.apiAll(f, "/v1/accounts", url.Values{"type": {"asset"}})
	names := make([]string, 0, len(accounts))
	for _, account := range accounts {
		names = append(names, s.str(account, "attributes", "name"))
	}

	return names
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

	s.Run("store sends one request per input in order, files and - for stdin", func() {
		names := []string{newAccountName(), newAccountName(), newAccountName()}
		in := cliInput{
			stdin: assetAccount(names[1]),
			files: map[string]string{"first.json": assetAccount(names[0]), "last.json": assetAccount(names[2])},
		}

		res := s.runWith(shared, in, "accounts", "store", inputPath("first.json"), "-", inputPath("last.json"))

		stored := s.requireJSONStream(res)
		s.Require().Len(stored, 3, res.stdout)
		for i, name := range names {
			s.Equal(name, s.str(stored[i], "data", "attributes", "name"))
		}
	})

	s.Run("store rejects an unknown body field with exit code 2 and sends nothing", func() {
		name := newAccountName()
		body := strings.Replace(assetAccount(name), "{", `{"bogus":1,`, 1)

		res := s.runWith(shared, cliInput{stdin: body}, "accounts", "store")

		s.requireFailure(res, 2, `(?m)^error: usage error: -: invalid request: unknown fields: bogus$`)
		s.NotContains(s.assetAccountNames(shared), name, "the account must not exist")
	})

	s.Run("store rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		name := newAccountName()
		body := strings.Replace(assetAccount(name), "{", `{"active":"yes",`, 1)

		res := s.runWith(shared, cliInput{stdin: body}, "accounts", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: active: expected boolean, got string")
		s.NotContains(s.assetAccountNames(shared), name, "the account must not exist")
	})

	s.Run("store checks all inputs before it sends the first one", func() {
		valid, invalid := newAccountName(), newAccountName()
		in := cliInput{files: map[string]string{
			"valid.json":   assetAccount(valid),
			"invalid.json": strings.Replace(assetAccount(invalid), "{", `{"title":"x",`, 1),
		}}

		res := s.runWith(shared, in, "accounts", "store", inputPath("valid.json"), inputPath("invalid.json"))

		s.requireFailure(res, 2, `(?m)^error: usage error: /in/invalid\.json: invalid request: unknown fields: title$`)
		names := s.assetAccountNames(shared)
		s.NotContains(names, valid, "the valid input must not be sent")
		s.NotContains(names, invalid)
	})

	// All inputs are read before any is checked, so an input that cannot be read wins over an earlier invalid one, with
	// exit code 1.
	for _, tc := range []struct {
		name, input, content, want string
	}{
		{name: "an input that cannot be opened", input: "missing.json", want: `(?m)^error: .*/in/missing\.json`},
		{
			name: "an input over 10 MiB", input: "large.json",
			content: assetAccount(newAccountName()) + strings.Repeat(" ", 10<<20),
			want:    `(?m)^error: .*/in/large\.json: input too large`,
		},
	} {
		s.Run("store with "+tc.name+" after an invalid one fails with exit code 1 and sends nothing", func() {
			valid := newAccountName()
			in := cliInput{files: map[string]string{"valid.json": assetAccount(valid), "invalid.json": `{"title":"x"}`}}
			if tc.content != "" {
				in.files[tc.input] = tc.content
			}

			res := s.runWith(shared, in, "accounts", "store", inputPath("valid.json"), inputPath("invalid.json"),
				inputPath(tc.input))

			s.requireFailure(res, 1, tc.want)
			s.NotContains(s.assetAccountNames(shared), valid, "the valid input must not be sent")
		})
	}

	s.Run("store rejects a type outside the enum with the allowed values and sends nothing", func() {
		name := newAccountName()
		body := strings.Replace(assetAccount(name), `"asset"`, `"bogus"`, 1)

		res := s.runWith(shared, cliInput{stdin: body}, "accounts", "store")

		s.requireUsage(res, `error: usage error: -: invalid request: type: invalid value "bogus", expected one of `+
			accountTypes)
		s.NotContains(s.assetAccountNames(shared), name, "the account must not exist")
	})

	s.Run("a taken name is rejected with the field message", func() {
		name := newAccountName()
		s.apiStore(shared, "/v1/accounts", assetAccount(name))

		res := s.runWith(shared, cliInput{stdin: assetAccount(name)}, "accounts", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This account name is already in use\.\n`+
			`  name: This account name is already in use\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		names := []string{newAccountName(), newAccountName(), newAccountName()}
		bodies := []string{
			assetAccount(names[0]),
			strings.Replace(assetAccount(names[1]), "{", `{"bogus":1,`, 1),
			assetAccount(names[2]),
		}
		stdin := `{"body":` + bodies[0] + "}\n" + `{"body":` + bodies[1] + "}\n" + `{"body":` + bodies[2] + "}\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "accounts", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			stored := s.decodeJSON(lines[i].Body)
			s.Equal(names[i], s.str(stored, "data", "attributes", "name"))
			s.NotNil(s.account(shared, s.str(stored, "data", "id")), "account of line %d", i+1)
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		s.NotContains(s.assetAccountNames(shared), names[1], "the account of the invalid line must not exist")
	})

	s.Run("store --batch reports a value outside the enum with the allowed values and sends the others", func() {
		first, invalid, last := newAccountName(), newAccountName(), newAccountName()
		stdin := `{"body":` + assetAccount(first) + "}\n" +
			`{"body":` + strings.Replace(assetAccount(invalid), "defaultAsset", "bogus", 1) + "}\n" +
			`{"body":` + assetAccount(last) + "}\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "accounts", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		s.Equal("ok", lines[0].Result)
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal(`account_role: invalid value "bogus", expected one of `+accountRoles, lines[1].Error)
		s.Equal("ok", lines[2].Result)
		names := s.assetAccountNames(shared)
		s.Subset(names, []string{first, last}, "the valid lines must be sent")
		s.NotContains(names, invalid, "the invalid line must not be sent")
	})

	s.Run("store --batch reports a body with a field given twice as an invalid line and sends the others", func() {
		first, dropped, applied, last := newAccountName(), newAccountName(), newAccountName(), newAccountName()
		twice := strings.Replace(assetAccount(applied), "{", `{"name":"`+dropped+`",`, 1)
		stdin := `{"body":` + assetAccount(first) + "}\n" + `{"body":` + twice + "}\n" +
			`{"body":` + assetAccount(last) + "}\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "accounts", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		s.Equal("ok", lines[0].Result)
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("duplicate fields: name", lines[1].Error)
		s.Equal("ok", lines[2].Result)
		names := s.assetAccountNames(shared)
		s.Subset(names, []string{first, last}, "the valid lines must be sent")
		s.NotContains(names, dropped, "the invalid line must not be sent")
		s.NotContains(names, applied, "the invalid line must not be sent")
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

	s.Run("get of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "accounts", "get", unknownID), 1, `(?m)^error: firefly api: not found: `)
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "accounts", "get"),
			"error: usage error: accounts get: missing argument <id>, see 'ff3 help accounts get'")
	})

	s.Run("get with a second positional argument is a usage error", func() {
		id := s.storeAccount(shared)

		s.requireUsage(s.run(shared, "accounts", "get", id, "extra"),
			`error: usage error: accounts get: unexpected argument "extra", see 'ff3 help accounts get'`)
	})

	s.Run("a flag after the id reaches the server", func() {
		id := s.storeAccount(shared)
		s.storeTransaction(shared, withdrawal(id, "e2e balance "+randomSuffix(), "2026-01-10", "5"))
		s.storeTransaction(shared, withdrawal(id, "e2e balance "+randomSuffix(), "2026-02-10", "2"))

		account := s.requireJSON(s.run(shared, "accounts", "get", id, "--date", "2026-01-31"))

		s.equalDecimal("-5", s.str(account, "data", "attributes", "current_balance"))
	})

	s.Run("a global flag after the id is an unexpected argument with a hint at its place", func() {
		id := s.storeAccount(shared)

		s.requireUsage(s.run(shared, "accounts", "get", id, "--timeout", "5s"),
			`error: usage error: accounts get: unexpected argument "--timeout"; global flags go before the command, `+
				`see 'ff3 help'`)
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

	s.Run("list with a flag for one value given twice is a usage error", func() {
		s.requireUsage(s.run(shared, "accounts", "list", "--type", "asset", "--type", "cash"),
			"error: usage error: accounts list: --type given more than once, see 'ff3 help accounts list'")
	})

	s.Run("list --batch reports an array for a parameter with one value as an invalid line", func() {
		res := s.runWith(shared, cliInput{stdin: `{"query":{"type":["asset","cash"]}}` + "\n"}, "accounts", "list",
			"--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 1, res.stdout)
		s.Equal("invalid", lines[0].Result)
		s.Equal("invalid-request", lines[0].Kind)
		s.Equal("query type: expected one value, got 2", lines[0].Error)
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

	// In batch mode the query of each envelope takes the place of the query flags.
	s.Run("list --batch with a query flag after the file is a usage error", func() {
		s.requireUsage(s.runWith(shared, cliInput{files: map[string]string{"in.ndjson": "{}\n"}},
			"accounts", "list", "--batch", inputPath("in.ndjson"), "--page", "2"),
			"error: usage error: accounts list: --page not supported with --batch, see 'ff3 help accounts list'")
	})

	s.Run("a page that is not a number is a usage error and nothing is sent", func() {
		s.requireUsage(s.run(shared, "accounts", "list", "--page", "abc"),
			`error: usage error: accounts list: --page: invalid value "abc", expected integer`)
	})

	s.Run("an empty value of an optional flag is a usage error", func() {
		s.requireUsage(s.run(shared, "accounts", "list", "--date", ""),
			"error: usage error: accounts list: --date: empty value; leave it out to send no filter")
	})

	s.Run("a type outside the enum is a usage error that lists every value in spec order", func() {
		s.requireUsage(s.run(shared, "accounts", "list", "--type", "bogus"),
			`error: usage error: accounts list: --type: invalid value "bogus", expected one of `+accountTypeFilter)
	})

	s.Run("an unknown operation flag is an invalid flag", func() {
		s.requireUsage(s.run(shared, "accounts", "list", "--bogus"),
			"error: invalid flag: flag provided but not defined: -bogus")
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

	// The spec calls the parameter type, which 6.7.23 ignores silently; the overlay renames it to types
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

	s.Run("list-transaction with a type outside the enum is a usage error", func() {
		s.requireFailure(s.run(shared, "accounts", "list-transaction", "--types", "bogus", id), 2,
			`(?m)^error: usage error: accounts list-transaction: --types: invalid value "bogus", expected one of all, `)
	})

	s.Run("list-transaction of an unknown account is not found", func() {
		s.requireFailure(s.run(shared, "accounts", "list-transaction", unknownID), 1,
			`(?m)^error: firefly api: not found: `)
	})
}

func (s *AccountsSuite) TestListPiggyBank() {
	shared := s.env.shared

	s.Run("list-piggy-bank contains the piggy bank of the own account", func() {
		id := s.storeAccount(shared)
		piggy := s.storePiggyBank(shared, id)

		s.Contains(s.ids(s.allPages(shared, "accounts", "list-piggy-bank", id)), piggy)
	})

	s.Run("list-piggy-bank of an unknown account is not found", func() {
		s.requireFailure(s.run(shared, "accounts", "list-piggy-bank", unknownID), 1,
			`(?m)^error: firefly api: not found: `)
	})
}

func (s *AccountsSuite) TestListAttachment() {
	shared := s.env.shared

	s.Run("list-attachment contains the attachment of the own account", func() {
		id := s.storeAccount(shared)
		attachment := s.storeAttachment(shared, "Account", id)

		s.Contains(s.ids(s.allPages(shared, "accounts", "list-attachment", id)), attachment)
	})

	s.Run("list-attachment of an unknown account is not found", func() {
		s.requireFailure(s.run(shared, "accounts", "list-attachment", unknownID), 1,
			`(?m)^error: firefly api: not found: `)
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

	s.Run("update with --batch after the id takes the id for a file, as with --batch before it", func() {
		in := cliInput{stdin: `{"name":"e2e"}`}
		line := `(?m)^error: open input: open ` + unknownID + `: no such file or directory$`

		s.requireFailure(s.runWith(shared, in, "accounts", "update", "--batch", unknownID), 1, line)
		s.requireFailure(s.runWith(shared, in, "accounts", "update", unknownID, "--batch"), 1, line)
	})

	// Without the check, the server would apply the last value.
	s.Run("update with a field given twice exits 2, names the field and sends nothing", func() {
		id := s.storeAccount(shared)
		before := s.str(s.account(shared, id), "name")
		body := `{"name":"` + newAccountName() + `","name":"` + newAccountName() + `"}`

		res := s.runWith(shared, cliInput{stdin: body}, "accounts", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: duplicate fields: name")
		s.Equal(before, s.str(s.account(shared, id), "name"), "the account must be unchanged")
	})

	// Unknown fields are refused (docs/architecture.md, "Checks before sending"):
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

	s.Run("update of the unstripped attributes with a changed name leaves the name unchanged", func() {
		id := s.storeAccount(shared)
		attributes, ok := s.field(s.requireJSON(s.run(shared, "accounts", "get", id)), "data", "attributes").(map[string]any)
		s.Require().True(ok)
		name := s.str(attributes, "name")
		attributes["name"] = newAccountName()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "accounts", "update", id)

		s.requireFailure(res, 2, `(?m)^error: usage error: -: invalid request: unknown fields: .*\bcreated_at\b`)
		s.Equal(name, s.str(s.account(shared, id), "name"), "the account must be unchanged")
	})

	// Required by the strict body decision: `accounts get 42 | jq '.data.attributes | {name, iban, notes, active} |
	// del(..|nulls)' | accounts update 42` exits 0, and the change is visible in a following get.
	s.Run("update of the attributes stripped to name, iban, notes and active without nulls succeeds", func() {
		id := s.storeAccount(shared)
		attributes := s.field(s.requireJSON(s.run(shared, "accounts", "get", id)), "data", "attributes")
		name := newAccountName()
		stripped := withoutNullValues(map[string]any{
			"name":   name,
			"iban":   s.field(attributes, "iban"),
			"notes":  s.field(attributes, "notes"),
			"active": s.field(attributes, "active"),
		})

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(stripped)}, "accounts", "update", id))

		s.Equal(name, s.str(updated, "data", "attributes", "name"))
		got := s.requireJSON(s.run(shared, "accounts", "get", id))
		s.Equal(name, s.str(got, "data", "attributes", "name"), "the change must be visible in a following get")
		s.Equal(true, s.field(got, "data", "attributes", "active"))
	})

	s.Run("update changes the liability direction of the own liability", func() {
		id := s.storeLiability(shared)

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"liability_direction":"debit"}`},
			"accounts", "update", id))

		s.Equal("debit", s.str(updated, "data", "attributes", "liability_direction"))
		s.Equal("debit", s.str(s.account(shared, id), "liability_direction"))
	})

	s.Run("update rejects a liability direction outside the enum with exit code 2 and sends nothing", func() {
		id := s.storeLiability(shared)

		res := s.runWith(shared, cliInput{stdin: `{"liability_direction":"sideways"}`}, "accounts", "update", id)

		s.requireUsage(res, `error: usage error: -: invalid request: liability_direction: invalid value "sideways", `+
			"expected one of "+liabilityDirections)
		s.Equal("credit", s.str(s.account(shared, id), "liability_direction"), "the liability must be unchanged")
	})

	s.Run("help lists the path argument, the flags and the body fields that update accepts", func() {
		s.requireOperationHelp(s.run(shared, "help", "accounts", "update"), operationHelp{
			usage: "Usage: ff3 [global flags] accounts update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body:  accountUpdateFields(),
		})
	})

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"name":"` + newAccountName() + `"}`}, "accounts", "update", unknownID)

		s.requireFailure(res, 1, `(?m)^error: firefly api: not found: `)
	})

	s.Run("update to a taken name is rejected with the field message", func() {
		taken := newAccountName()
		s.apiStore(shared, "/v1/accounts", assetAccount(taken))
		id := s.storeAccount(shared)

		res := s.runWith(shared, cliInput{stdin: `{"name":"` + taken + `"}`}, "accounts", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: .*\n  name: `)
	})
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

	s.Run("store with the id and the title of different object groups uses the id", func() {
		title, other := newObjectGroupTitle(), newObjectGroupTitle()
		_, group := s.storeGroupedAccount(shared, title)
		s.storeGroupedAccount(shared, other)

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]string{
			"name": newAccountName(), "type": "asset", "account_role": "defaultAsset",
			"object_group_id": group, "object_group_title": other,
		})}, "accounts", "store"))

		s.requireGroup(shared, s.str(stored, "data", "id"), group, title)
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

	// A get response holds both fields. The title is the one of the current group, so only the ID can move the account.
	s.Run("update with the id and the title of different object groups uses the id", func() {
		title, other := newObjectGroupTitle(), newObjectGroupTitle()
		id, _ := s.storeGroupedAccount(shared, title)
		_, otherGroup := s.storeGroupedAccount(shared, other)

		s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]string{
			"object_group_id": otherGroup, "object_group_title": title,
		})}, "accounts", "update", id))

		s.requireGroup(shared, id, otherGroup, other)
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

	s.Run("delete of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "accounts", "delete", unknownID), 1, `(?m)^error: firefly api: not found: `)
	})

	s.Run("delete --batch takes the ids from the path of each envelope and reports each result", func() {
		first, second := s.storeAccount(shared), s.storeAccount(shared)
		stdin := `{"path":{"id":"` + first + `"}}` + "\n" + `{"path":{"id":"` + unknownID + `"}}` + "\n" +
			`{"path":{"id":"` + second + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "accounts", "delete", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("empty", lines[i].Kind)
			s.Equal("null", string(lines[i].Body))
		}
		s.Equal("failed", lines[1].Result)
		s.Equal("not-found", lines[1].Kind)
		s.NotEmpty(lines[1].Error)
		s.Nil(s.account(shared, first), "the first account must be deleted")
		s.Nil(s.account(shared, second), "the second account must be deleted")
	})

	// Firefly III reads only the number at the start of an ID, so these would delete the account.
	s.Run("delete refuses an ID with more than a number and deletes nothing", func() {
		id := s.storeAccount(shared)

		s.requireUsage(s.run(shared, "accounts", "delete", id+" "+dryRun),
			`error: usage error: accounts delete: the flag --dry-run is part of another argument; give it separately, `+
				`or write "--" before the arguments, see 'ff3 help accounts delete'`)
		for _, value := range []string{id + dryRun, id + "x", id + " ", "+" + id, "0"} {
			s.requireUsage(s.run(shared, "accounts", "delete", "--", value),
				"error: usage error: accounts delete: <id>: "+notAnID)
		}

		s.NotNil(s.account(shared, id), "the account must still exist")
	})

	s.Run("delete --batch refuses a line with an ID that has more than a number and deletes nothing for it", func() {
		kept, deleted := s.storeAccount(shared), s.storeAccount(shared)
		stdin := `{"path":{"id":"` + kept + ` --dry-run"}}` + "\n" + `{"path":{"id":"` + kept + `--dry-run"}}` + "\n" +
			`{"path":{"id":` + deleted + `}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "accounts", "delete", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, line := range lines[:2] {
			s.Equal("invalid", line.Result)
			s.Equal("path id: "+notAnID, line.Error)
		}
		s.Equal("ok", lines[2].Result, "a JSON number is an ID too")
		s.NotNil(s.account(shared, kept), "the account must still exist")
		s.Nil(s.account(shared, deleted), "the account must be deleted")
	})

	s.Run("delete --batch sends nothing if one of the files does not exist", func() {
		id := s.storeAccount(shared)
		in := cliInput{files: map[string]string{"ids.ndjson": `{"path":{"id":"` + id + `"}}` + "\n"}}

		// The second name is a mistyped switch, with a dash that a word processor writes.
		res := s.runWith(shared, in, "accounts", "delete", "--batch", inputPath("ids.ndjson"), "\u2013dry-run")

		s.requireFailure(res, 1, `(?m)^error: open input: open \x{2013}dry-run: no such file or directory$`)
		s.NotNil(s.account(shared, id), "the account must still exist")
	})

	// With the last of two keys winning, these lines would delete an account.
	s.Run("delete --batch reports duplicate keys as invalid lines, deletes nothing for them and goes on", func() {
		first, kept, other, last := s.storeAccount(shared), s.storeAccount(shared), s.storeAccount(shared),
			s.storeAccount(shared)
		stdin := `{"path":{"id":"` + first + `"}}` + "\n" +
			`{"path":{"id":"` + kept + `","id":"` + other + `"}}` + "\n" +
			`{"path":{"id":"` + kept + `"},"path":{"id":"` + other + `"}}` + "\n" +
			`{"path":{"id":"` + last + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "accounts", "delete", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 4, res.stdout)
		for i, want := range map[int]string{1: "duplicate path parameter id", 2: "duplicate envelope key path"} {
			s.Equal("invalid", lines[i].Result)
			s.Equal("invalid-request", lines[i].Kind)
			s.Equal(want, lines[i].Error)
		}
		s.NotNil(s.account(shared, kept), "an invalid line must not be sent")
		s.NotNil(s.account(shared, other), "an invalid line must not be sent")
		for i, id := range map[int]string{0: first, 3: last} {
			s.Equal("ok", lines[i].Result)
			s.Nil(s.account(shared, id), "a valid line must be sent")
		}
	})
}

func (s *AccountsSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help accounts lists the verbs of the group", func() {
		res := s.run(shared, "help", "accounts")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{
			"delete", "get", "list", "list-attachment", "list-piggy-bank", "list-transaction", "store", "update",
		} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "accounts", "frob"),
			`error: usage error: unknown command "accounts frob", see 'ff3 help accounts'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "accounts"), "error: usage error: no command given, see 'ff3 help accounts'")
	})
}
