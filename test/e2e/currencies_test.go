//go:build e2e

package e2e_test

import (
	"encoding/json"
	"net/http"
	"strings"
)

const (
	// seededPrimaryCurrency is the primary currency of a new instance. No test changes it on the shared instance.
	seededPrimaryCurrency = "EUR"
	// seededPrimaryCurrencyID is its id, the first one that the installation of the server creates.
	seededPrimaryCurrencyID = "1"
)

// CurrenciesSuite covers the currencies group. Currencies are shared by all users of an instance, so every write
// on the shared instance (update, enable, disable, delete) works on a currency the test created with a random code;
// what changes the primary currency, `currencies set-primary` and the field default, runs on a fresh instance.
type CurrenciesSuite struct {
	groupSuite
}

// newCurrency returns the JSON body of a currency with a unique code, name and symbol, and the code.
func newCurrency() (string, string) {
	suffix := randomSuffix()
	code := "E2E" + strings.ToUpper(suffix)

	return `{"code":"` + code + `","name":"e2e ` + suffix + `","symbol":"s` + suffix + `","decimal_places":2}`, code
}

// storeCurrency creates a currency with a unique code on f through the API, not the CLI, and returns its code.
func (s *CurrenciesSuite) storeCurrency(f *firefly) string {
	s.T().Helper()

	body, code := newCurrency()
	status, res := s.api(f, http.MethodPost, "/v1/currencies", body)
	s.Require().Equal(http.StatusOK, status, "store currency: %v", res)

	return code
}

// currency returns the attributes of the currency code on f, read through the API, or nil if it does not exist.
func (s *CurrenciesSuite) currency(f *firefly, code string) any {
	s.T().Helper()

	status, res := s.api(f, http.MethodGet, "/v1/currencies/"+code, "")
	if status == http.StatusNotFound {
		return nil
	}
	s.Require().Equal(http.StatusOK, status, "get currency: %v", res)

	return s.field(res, "data", "attributes")
}

func (s *CurrenciesSuite) TestList() {
	s.Run("list contains the own currency", func() {
		code := s.storeCurrency(s.env.shared)

		currencies := s.allPages(s.env.shared, "currencies", "list")

		codes := make([]string, 0, len(currencies))
		for _, currency := range currencies {
			codes = append(codes, s.str(currency, "attributes", "code"))
		}
		s.Contains(codes, code)
	})
}

func (s *CurrenciesSuite) TestGet() {
	s.Run("get prints the currency by code", func() {
		code := s.storeCurrency(s.env.shared)

		currency := s.requireJSON(s.run(s.env.shared, "currencies", "get", code))

		s.Equal("currencies", s.str(currency, "data", "type"))
		s.Equal(code, s.str(currency, "data", "attributes", "code"))
	})

	s.Run("get of an unknown code is not found", func() {
		_, code := newCurrency()

		s.requireFailure(s.run(s.env.shared, "currencies", "get", code), 1, `(?m)^error: firefly api: not found: `)
	})
}

func (s *CurrenciesSuite) TestGetPrimary() {
	s.Run("get-primary prints the primary currency", func() {
		currency := s.requireJSON(s.run(s.env.shared, "currencies", "get-primary"))

		s.Equal(seededPrimaryCurrency, s.str(currency, "data", "attributes", "code"))
		s.Equal(true, s.field(currency, "data", "attributes", "primary"))
	})
}

func (s *CurrenciesSuite) TestGetDefault() {
	s.Run("get-default, deprecated upstream, prints the primary currency", func() {
		currency := s.requireJSON(s.run(s.env.shared, "currencies", "get-default"))

		s.Equal(seededPrimaryCurrency, s.str(currency, "data", "attributes", "code"))
	})
}

func (s *CurrenciesSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		body, code := newCurrency()

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "currencies", "store"))

		s.Equal(code, s.str(stored, "data", "attributes", "code"))
		s.Equal(true, s.field(stored, "data", "attributes", "enabled"))
		s.NotNil(s.currency(shared, code), "the currency must exist")
	})

	s.Run("store sends one request per input in order, files and - for stdin", func() {
		first, firstCode := newCurrency()
		piped, pipedCode := newCurrency()
		last, lastCode := newCurrency()
		in := cliInput{stdin: piped, files: map[string]string{"first.json": first, "last.json": last}}

		res := s.runWith(shared, in, "currencies", "store", inputPath("first.json"), "-", inputPath("last.json"))

		stored := s.requireJSONStream(res)
		s.Require().Len(stored, 3, res.stdout)
		for i, code := range []string{firstCode, pipedCode, lastCode} {
			s.Equal(code, s.str(stored[i], "data", "attributes", "code"))
		}
	})

	s.Run("store rejects an unknown body field with exit code 2 and sends nothing", func() {
		body, code := newCurrency()
		res := s.runWith(shared, cliInput{stdin: strings.Replace(body, "{", `{"bogus":1,`, 1)}, "currencies", "store")

		s.requireFailure(res, 2, `(?m)^error: usage error: -: invalid request: unknown fields: bogus$`)
		s.Nil(s.currency(shared, code), "the currency must not exist")
	})

	// The server ignores false, because there is always a primary currency.
	s.Run("store rejects default false with the allowed value and sends nothing", func() {
		body, code := newCurrency()

		res := s.runWith(shared, cliInput{stdin: strings.Replace(body, "{", `{"default":false,`, 1)}, "currencies", "store")

		s.requireUsage(res, `error: usage error: -: invalid request: default: invalid value "false", expected one of true`)
		s.Nil(s.currency(shared, code), "the currency must not exist")
	})

	s.Run("a taken code is rejected with one line per field, sorted by field", func() {
		body, code := newCurrency()
		status, created := s.api(shared, http.MethodPost, "/v1/currencies", body)
		s.Require().Equal(http.StatusOK, status, "store currency %s: %v", code, created)

		res := s.runWith(shared, cliInput{stdin: body}, "currencies", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: `)
		s.Regexp(`(?m)^  code: The code has already been taken\.\n  name: The name has already been taken\.\n`+
			`  symbol: The symbol has already been taken\.$`, res.stderr)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		bodies, codes := make([]string, 3), make([]string, 3)
		for i := range bodies {
			bodies[i], codes[i] = newCurrency()
		}
		bodies[1] = strings.Replace(bodies[1], "{", `{"bogus":1,`, 1)
		stdin := `{"body":` + bodies[0] + "}\n" + `{"body":` + bodies[1] + "}\n" + `{"body":` + bodies[2] + "}\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "currencies", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(codes[i], s.str(s.decodeJSON(lines[i].Body), "data", "attributes", "code"))
			s.NotNil(s.currency(shared, codes[i]), "currency of line %d", i+1)
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		s.Nil(s.currency(shared, codes[1]), "the currency of the invalid line must not exist")
	})
}

func (s *CurrenciesSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		code := s.storeCurrency(shared)

		res := s.runWith(shared, cliInput{stdin: `{"name":"renamed ` + code + `"}`}, "currencies", "update", code)

		s.Equal("renamed "+code, s.str(s.requireJSON(res), "data", "attributes", "name"))
		s.Equal("renamed "+code, s.str(s.currency(shared, code), "name"))
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		code := s.storeCurrency(shared)
		got := s.requireJSON(s.run(shared, "currencies", "get", code))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		name := s.str(attributes, "name")
		attributes["name"] = "renamed " + code
		full, err := json.Marshal(attributes)
		s.Require().NoError(err)

		res := s.runWith(shared, cliInput{stdin: string(full)}, "currencies", "update", code)

		s.requireFailure(res, 2,
			`(?m)^error: usage error: -: invalid request: unknown fields: created_at, native, primary, updated_at$`)
		s.Equal(name, s.str(s.currency(shared, code), "name"), "the currency must be unchanged")

		stripped, err := json.Marshal(map[string]any{
			"name":           attributes["name"],
			"symbol":         attributes["symbol"],
			"decimal_places": attributes["decimal_places"],
		})
		s.Require().NoError(err)
		res = s.runWith(shared, cliInput{stdin: string(stripped)}, "currencies", "update", code)

		s.Equal("renamed "+code, s.str(s.requireJSON(res), "data", "attributes", "name"))
	})

	// The server ignores false, because there is always a primary currency.
	s.Run("update rejects default false with the allowed value and sends nothing", func() {
		code := s.storeCurrency(shared)
		body := `{"default":false,"name":"renamed ` + code + `"}`

		res := s.runWith(shared, cliInput{stdin: body}, "currencies", "update", code)

		s.requireUsage(res, `error: usage error: -: invalid request: default: invalid value "false", expected one of true`)
		s.NotEqual("renamed "+code, s.str(s.currency(shared, code), "name"), "the currency must be unchanged")
	})

	s.Run("help lists the path argument, the flags and the body fields that update accepts", func() {
		s.requireOperationHelp(s.run(shared, "help", "currencies", "update"), operationHelp{
			usage: "Usage: ff3 [global flags] currencies update [flags] <code> [input...]",
			args:  []string{"<code>"},
			flags: []helpFlag{batchFlag()},
			body:  []string{"code", "decimal_places", "default", "enabled", "name", "symbol"},
		})
	})

	s.Run("update of an unknown code is not found", func() {
		_, code := newCurrency()
		res := s.runWith(shared, cliInput{stdin: `{"name":"x"}`}, "currencies", "update", code)

		s.requireFailure(res, 1, `(?m)^error: firefly api: not found: `)
	})
}

func (s *CurrenciesSuite) TestEnableDisable() {
	shared := s.env.shared

	s.Run("disable and enable switch the own currency", func() {
		code := s.storeCurrency(shared)

		disabled := s.requireJSON(s.run(shared, "currencies", "disable", code))

		s.Equal(false, s.field(disabled, "data", "attributes", "enabled"))
		s.Equal(false, s.field(s.currency(shared, code), "enabled"))

		enabled := s.requireJSON(s.run(shared, "currencies", "enable", code))

		s.Equal(true, s.field(enabled, "data", "attributes", "enabled"))
		s.Equal(true, s.field(s.currency(shared, code), "enabled"))
	})
}

func (s *CurrenciesSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own currency and prints nothing", func() {
		code := s.storeCurrency(shared)

		res := s.run(shared, "currencies", "delete", code)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.currency(shared, code), "the currency must be deleted")
	})

	s.Run("delete of an unknown code is not found", func() {
		_, code := newCurrency()

		s.requireFailure(s.run(shared, "currencies", "delete", code), 1, `(?m)^error: firefly api: not found: `)
	})
}

// storeObject sends POST /api+path with body as JSON to f through the API, not the CLI, and returns the id of the
// stored object.
func (s *CurrenciesSuite) storeObject(f *firefly, path string, body map[string]any) string {
	s.T().Helper()

	data, err := json.Marshal(body)
	s.Require().NoError(err)
	status, res := s.api(f, http.MethodPost, path, string(data))
	s.Require().Equal(http.StatusOK, status, "POST %s %s: %v", path, data, res)

	return s.str(res, "data", "id")
}

// listed runs `ff3 currencies verb flags... code` on f and returns the ids of the listed objects.
func (s *CurrenciesSuite) listed(f *firefly, code, verb string, flags ...string) []string {
	s.T().Helper()

	args := append([]string{"currencies", verb}, flags...)
	items := s.items(s.requireJSON(s.run(f, append(args, code)...)), "data")
	found := make([]string, 0, len(items))
	for _, item := range items {
		found = append(found, s.str(item, "id"))
	}

	return found
}

// TestListByCurrency covers the lists of objects in a currency. The own currency has only the own objects, so every
// list is asserted as a whole.
func (s *CurrenciesSuite) TestListByCurrency() {
	shared := s.env.shared
	code := s.storeCurrency(shared)
	_, res := s.api(shared, http.MethodGet, "/v1/currencies/"+code, "")
	currency, suffix := s.str(res, "data", "id"), randomSuffix()
	asset := s.storeObject(shared, "/v1/accounts", map[string]any{
		"name": "e2e currency asset " + suffix, "type": "asset", "account_role": "defaultAsset", "currency_id": currency,
	})
	transaction := func(kind, date, from, to string) string {
		return s.storeObject(shared, "/v1/transactions", map[string]any{"transactions": []any{map[string]any{
			"type": kind, "description": "e2e currency " + kind, "date": date, "amount": "4", from: asset,
			to: "e2e currency " + kind + " " + suffix,
		}}})
	}

	s.Run("list-account lists the own accounts, filtered by --type, with the balance on --date", func() {
		loan := s.storeObject(shared, "/v1/accounts", map[string]any{
			"name": "e2e currency loan " + suffix, "type": "liability", "liability_type": "loan",
			"liability_direction": "debit", "interest": "0", "interest_period": "monthly", "currency_id": currency,
		})
		transaction("withdrawal", "2025-01-10", "source_id", "destination_name")

		s.ElementsMatch([]string{asset, loan}, s.listed(shared, code, "list-account"))
		s.Equal([]string{asset}, s.listed(shared, code, "list-account", "--type", "asset"))
		for date, want := range map[string]string{"2025-01-09": `^0(\.0+)?$`, "2025-01-31": `^-4(\.0+)?$`} {
			list := s.requireJSON(s.run(shared, "currencies", "list-account", "--type", "asset", "--date", date, code))
			s.Regexp(want, s.str(s.items(list, "data")[0], "attributes", "current_balance"), "balance on %s", date)
		}
	})

	s.Run("list-transaction lists the own transactions, filtered by --type, --start and --end", func() {
		withdrawal := transaction("withdrawal", "2025-03-10", "source_id", "destination_name")
		deposit := transaction("deposit", "2025-03-11", "destination_id", "source_name")
		later := transaction("withdrawal", "2025-04-10", "source_id", "destination_name")

		s.Subset(s.listed(shared, code, "list-transaction"), []string{withdrawal, deposit, later})
		s.ElementsMatch([]string{withdrawal, deposit},
			s.listed(shared, code, "list-transaction", "--start", "2025-03-01", "--end", "2025-03-31"))
		s.Equal([]string{deposit}, s.listed(shared, code, "list-transaction", "--type", "deposit"))
	})

	s.Run("list-bill lists the own bill", func() {
		bill := s.storeObject(shared, "/v1/bills", map[string]any{
			"name": "e2e currency bill " + suffix, "amount_min": "1", "amount_max": "9", "date": "2025-01-05",
			"repeat_freq": "monthly", "active": true, "currency_id": currency,
		})

		s.Equal([]string{bill}, s.listed(shared, code, "list-bill"))
	})

	s.Run("list-budget-limit lists the own limits, filtered by --start and --end", func() {
		budget := s.storeObject(shared, "/v1/budgets", map[string]any{"name": "e2e currency budget " + suffix})
		limit := func(start, end string) string {
			return s.storeObject(shared, "/v1/budgets/"+budget+"/limits", map[string]any{
				"start": start, "end": end, "amount": "5", "currency_code": code,
			})
		}
		january, february := limit("2025-01-01", "2025-01-31"), limit("2025-02-01", "2025-02-28")

		s.ElementsMatch([]string{january, february}, s.listed(shared, code, "list-budget-limit"))
		s.Equal([]string{january},
			s.listed(shared, code, "list-budget-limit", "--start", "2025-01-01", "--end", "2025-01-31"))
	})

	s.Run("list-transaction passes the paging flags", func() {
		list := s.requireJSON(s.run(shared, "currencies", "list-transaction", "--page", "2", "--limit", "1", code))

		s.Equal(json.Number("1"), s.field(list, "meta", "pagination", "per_page"))
		s.Equal(json.Number("2"), s.field(list, "meta", "pagination", "current_page"))
	})

	// Upstream server bugs of Firefly III 6.7.23: list-available-budget answers 500 when the currency has an available
	// budget, which the server creates with a limit; list-recurrence and list-rule answer 500 when any recurrence or
	// rule exists, in whatever currency. Each case creates such an object, so the answer does not depend on other
	// tests. A fixed server image shows up as a failure.
	s.Run("list-available-budget reaches the server, which fails with a server error", func() {
		budget := s.storeObject(shared, "/v1/budgets", map[string]any{"name": "e2e currency available " + suffix})
		s.storeObject(shared, "/v1/budgets/"+budget+"/limits", map[string]any{
			"start": "2025-05-01", "end": "2025-05-31", "amount": "5", "currency_code": code,
		})

		s.requireFailure(s.run(shared, "currencies", "list-available-budget", code), 1,
			`(?m)^error: firefly api: server error: .*array offset on null`)
	})

	s.Run("list-recurrence reaches the server, which fails with a server error", func() {
		s.storeObject(shared, "/v1/recurrences", map[string]any{
			"type": "withdrawal", "title": "e2e currency recurrence " + suffix, "first_date": "2030-01-01",
			"repeat_until": "2030-12-31", "repetitions": []any{map[string]any{"type": "monthly", "moment": "1"}},
			"transactions": []any{map[string]any{
				"description": "e2e currency recurrence", "amount": "1", "source_id": asset,
				"destination_id": s.storeObject(shared, "/v1/accounts", map[string]any{
					"name": "e2e currency expense " + suffix, "type": "expense",
				}),
			}},
		})

		s.requireFailure(s.run(shared, "currencies", "list-recurrence", code), 1,
			`(?m)^error: firefly api: server error: .*array_any\(\)`)
	})

	s.Run("list-rule reaches the server, which fails with a server error", func() {
		group := s.storeObject(shared, "/v1/rule-groups", map[string]any{"title": "e2e currency rules " + suffix})
		s.storeObject(shared, "/v1/rules", map[string]any{
			"title": "e2e currency rule " + suffix, "rule_group_id": group, "trigger": "update-journal",
			"triggers": []any{map[string]any{"type": "currency_is", "value": code}},
			"actions":  []any{map[string]any{"type": "set_notes", "value": "e2e"}},
		})

		s.requireFailure(s.run(shared, "currencies", "list-rule", code), 1,
			`(?m)^error: firefly api: server error: .*array_any\(\)`)
	})

	// Upstream server bug, independent of the database (same on SQLite and PostgreSQL): routes/api.php of Firefly III
	// 6.7.23 maps GET /v1/currencies/{currency_code}/cer to ListController@cer, but
	// FireflyIII\Api\V1\Controllers\Models\TransactionCurrency\ListController has no method cer, so the server answers
	// 500 "Method ...::cer does not exist." The test pins that answer, so a fixed server image shows up as a failure.
	s.Run("list-exchange-rates reaches the server, which fails with a server error", func() {
		res := s.run(shared, "currencies", "list-exchange-rates", code)

		s.requireFailure(res, 1, `(?m)^error: firefly api: server error: .*cer does not exist`)
	})
}

// TestSetPrimary uses a fresh instance, because the primary currency is global.
func (s *CurrenciesSuite) TestSetPrimary() {
	fresh := s.env.fresh(s.T())

	s.Run("set-primary makes the own currency primary, visible in get-primary and get-default", func() {
		code := s.storeCurrency(fresh)

		primary := s.requireJSON(s.run(fresh, "currencies", "set-primary", code))

		s.Equal(code, s.str(primary, "data", "attributes", "code"))
		s.Equal(true, s.field(primary, "data", "attributes", "primary"))
		s.Equal(code, s.str(s.requireJSON(s.run(fresh, "currencies", "get-primary")), "data", "attributes", "code"))
		s.Equal(code, s.str(s.requireJSON(s.run(fresh, "currencies", "get-default")), "data", "attributes", "code"))
	})

	// The spec calls the field primary, which the server ignores; it reads default.
	s.Run("store with default makes the new currency primary", func() {
		body, code := newCurrency()

		stored := s.requireJSON(s.runWith(fresh, cliInput{stdin: strings.Replace(body, "{", `{"default":true,`, 1)},
			"currencies", "store"))

		s.Equal(true, s.field(stored, "data", "attributes", "primary"))
		s.Equal(code, s.str(s.apiData(fresh, "/v1/currencies/primary"), "attributes", "code"))
	})

	s.Run("update with default makes the own currency primary", func() {
		code := s.storeCurrency(fresh)

		updated := s.requireJSON(s.runWith(fresh, cliInput{stdin: `{"default":true}`}, "currencies", "update", code))

		s.Equal(true, s.field(updated, "data", "attributes", "primary"))
		s.Equal(code, s.str(s.apiData(fresh, "/v1/currencies/primary"), "attributes", "code"))
	})

	// This is why ff3 refuses false.
	s.Run("the API ignores default false on 6.7.23", func() {
		primary := s.str(s.apiData(fresh, "/v1/currencies/primary"), "attributes", "code")

		status, updated := s.api(fresh, http.MethodPut, "/v1/currencies/"+primary, `{"default":false}`)

		s.Require().Equal(http.StatusOK, status, "answer: %v", updated)
		s.Equal(primary, s.str(s.apiData(fresh, "/v1/currencies/primary"), "attributes", "code"))
	})

	s.Run("set-primary of an unknown code is not found", func() {
		_, code := newCurrency()

		s.requireFailure(s.run(fresh, "currencies", "set-primary", code), 1, `(?m)^error: firefly api: not found: `)
	})
}
