//go:build e2e

package e2e_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// NoEffectSuite covers the body fields and query flags that the spec or an earlier overlay offered and that Firefly III
// 6.7.23 accepts without any effect. ff3 does not have them, so that it refuses them instead of reporting success.
// TestRefused... check ff3; TestServer... check through the API, not through ff3, that the server still ignores them:
// when one of these fails, a new version of the server reads the field, and ff3 can offer it again.
//
// The server tests work on objects they create with unique names on the shared instance.
type NoEffectSuite struct {
	groupSuite
}

// noEffectBodies returns for each command, `<group> <verb>`, a body that holds only fields without effect. The values
// differ from what the server stores by itself, so that a field that gets an effect shows.
func noEffectBodies() map[string]map[string]any {
	const past = "2001-02-03T04:05:06+00:00"
	times := map[string]any{"created_at": past, "updated_at": past}
	budget := map[string]any{"order": 4242, "fire_webhooks": false}
	reversed := []any{map[string]any{"order": 2}, map[string]any{"order": 1}}
	ruleItems := map[string]any{"triggers": reversed, "actions": reversed}

	return map[string]map[string]any{
		"budgets store":       budget,
		"budgets update":      budget,
		"budgets store-limit": {"budget_id": unknownID, "period": "yearly"},
		"budgets update-limit": {
			"budget_id": unknownID, "period": "yearly", "created_at": past, "updated_at": past,
			"currency_name": "e2e", "currency_symbol": "e2e", "currency_decimal_places": 7,
			"object_has_currency_setting": false, "pc_amount": "4242", "primary_currency_id": unknownID,
			"primary_currency_code": "USD", "primary_currency_name": "e2e", "primary_currency_symbol": "e2e",
			"primary_currency_decimal_places": 7, "spent": "4242",
		},
		"currencies store":      {"primary": true},
		"currencies update":     {"primary": true},
		"exchange-rates update": {"from": "USD", "to": "GBP"},
		"link-types store":      {"editable": false},
		"piggy-banks store": {
			"active": false, "current_amount": "42", "transaction_currency_code": "USD",
			"accounts": []any{map[string]any{"id": unknownID, "name": "e2e other"}},
		},
		"piggy-banks update": {
			"active": false, "currency_id": unknownID, "currency_code": "USD",
			"accounts": []any{map[string]any{"name": "e2e other"}},
		},
		"preferences store": times,
		"rules store":       ruleItems,
		"rules update":      ruleItems,
		"transactions update": {
			"batch_submission": true,
			"transactions": []any{map[string]any{
				"currency_name": "e2e", "currency_symbol": "e2e", "currency_decimal_places": 7,
				"foreign_currency_symbol": "e2e", "foreign_currency_decimal_places": 7,
			}},
		},
		"users store":     times,
		"users update":    times,
		"webhooks update": {"secret": strings.Repeat("e2e", 8)},
	}
}

// noEffectFlags is a command with flags without effect.
type noEffectFlags struct {
	// command is the command with its required arguments and flags.
	command []string
	// flags are the flags without effect, without dashes.
	flags []string
	// route is the route of the command in the form of [normalRoute].
	route string
}

// noEffectQueries returns the commands with flags without effect.
func noEffectQueries() []noEffectFlags {
	paging := []string{"limit", "page"}

	return []noEffectFlags{
		{[]string{"exchange-rates", "get", "1"}, paging, "GET /v1/exchange-rates/{}"},
		{[]string{"exchange-rates", "get-on-date", "EUR", "USD", "2026-01-01"}, paging, "GET /v1/exchange-rates/{}/{}/{}"},
		{[]string{"tags", "get", "1"}, paging, "GET /v1/tags/{}"},
		{[]string{"search", "accounts", "--query", "x", "--field", "all"}, paging, "GET /v1/search/accounts"},
		{
			[]string{"rule-groups", "test", "1"},
			[]string{"limit", "page", "search-limit", "triggered-limit"},
			"GET /v1/rule-groups/{}/test",
		},
	}
}

// unreachable returns an instance that does not exist. ff3 refuses a body and a flag before it sends anything, so a run
// against it ends with exit code 2; a run that sends something fails with a connection error and exit code 1.
func unreachable() *firefly {
	return &firefly{networkURL: "http://127.0.0.1:9", token: "unused"}
}

// leafPaths returns the paths of the values in v that are neither object nor list, as the strict body check names them
// ("name", "accounts[0].name"). The prefix is the path of v.
func leafPaths(prefix string, v any) []string {
	var paths []string
	switch v := v.(type) {
	case map[string]any:
		for key, value := range v {
			paths = append(paths, leafPaths(strings.TrimPrefix(prefix+"."+key, "."), value)...)
		}
	case []any:
		for i, value := range v {
			paths = append(paths, leafPaths(prefix+"["+strconv.Itoa(i)+"]", value)...)
		}
	default:
		paths = []string{prefix}
	}

	return paths
}

// merged returns base with the values of extra added at every depth; lists are merged item by item. Neither argument
// changes.
func merged(base, extra any) any {
	switch extra := extra.(type) {
	case map[string]any:
		out := maps.Clone(extra)
		if object, ok := base.(map[string]any); ok {
			for key, value := range object {
				out[key] = value
				if more, ok := extra[key]; ok {
					out[key] = merged(value, more)
				}
			}
		}

		return out
	case []any:
		out := slices.Clone(extra)
		if list, ok := base.([]any); ok {
			for i := range min(len(list), len(out)) {
				out[i] = merged(list[i], extra[i])
			}
		}

		return out
	default:
		return extra
	}
}

func (s *NoEffectSuite) TestRefusedFields() {
	for command, body := range noEffectBodies() {
		s.Run(command+" refuses every field without effect and sends nothing", func() {
			fields := leafPaths("", body)
			slices.Sort(fields)
			args := strings.Fields(command)
			// The path arguments: the id of the object, and that of its budget.
			if strings.HasPrefix(args[1], "update") {
				args = append(args, "1")
			}
			if strings.HasSuffix(args[1], "-limit") {
				args = append(args, "1")
			}

			res := s.runWith(unreachable(), cliInput{stdin: s.jsonBody(body)}, args...)

			s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+strings.Join(fields, ", "))
		})
	}
}

func (s *NoEffectSuite) TestRefusedFlags() {
	for _, query := range noEffectQueries() {
		for _, flag := range query.flags {
			s.Run(strings.Join(query.command[:2], " ")+" does not have --"+flag, func() {
				args := slices.Insert(slices.Clone(query.command), 2, "--"+flag, "1")

				s.requireUsage(s.run(unreachable(), args...),
					"error: invalid flag: flag provided but not defined: -"+flag)
			})
		}
	}
}

// TestServerIgnoresFlags looks up what the server reads as the subtest spec-params does. --page of `rule-groups test`
// is left out: the server reads it, but only repeats it in meta, see TestServerIgnoresPageOfRuleGroupTest.
func (s *NoEffectSuite) TestServerIgnoresFlags() {
	served := map[string]routeParams{}
	for _, route := range s.env.shared.params(s.T()) {
		served[normalRoute(route.Method, route.Path)] = route
	}

	for _, query := range noEffectQueries() {
		s.Run(query.route+" does not read the flags without effect", func() {
			route, ok := served[query.route]
			s.Require().True(ok, "no server route")

			for _, flag := range query.flags {
				if query.command[0] == "rule-groups" && flag == "page" {
					continue
				}
				s.NotContains(route.Keys, strings.ReplaceAll(flag, "-", "_"), "read by %s", route.Action)
			}
		})
	}
}

// TestServerIgnoresPageOfRuleGroupTest asks for the second page of one transaction each and expects all transactions.
func (s *NoEffectSuite) TestServerIgnoresPageOfRuleGroupTest() {
	shared := s.env.shared
	marker, group, account := randomSuffix(), s.storeRuleGroup(shared), s.storeAccount(shared)
	s.storeRule(shared, group, marker, "e2e notes")
	first, _ := s.storeTransaction(shared, withdrawal(account, "e2e no effect "+marker, "2026-05-03", "1"))
	second, _ := s.storeTransaction(shared, withdrawal(account, "e2e no effect "+marker, "2026-05-03", "2"))

	found := s.apiData(shared, "/v1/rule-groups/"+group+"/test?start=2026-05-01&end=2026-05-31&limit=1&page=2")

	s.ElementsMatch([]string{first, second}, s.ids(s.items(found)))
}

// store sends base with the fields without effect of the command to POST /api+path on the shared instance, and returns
// the attributes of the stored object.
func (s *NoEffectSuite) store(command, path string, base map[string]any) any {
	s.T().Helper()

	body := noEffectBodies()[command]
	s.Require().NotEmpty(body, "no fields for %s", command)

	return s.field(s.apiStore(s.env.shared, path, s.jsonBody(merged(base, body))), "attributes")
}

func (s *NoEffectSuite) TestServerIgnoresFieldsOfStore() {
	shared := s.env.shared
	usd := s.str(s.apiData(shared, "/v1/currencies/USD"), "id")

	s.Run("budgets store sets the order itself", func() {
		budget := s.store("budgets store", "/v1/budgets", map[string]any{"name": newBudgetName()})

		s.NotEqual(json.Number("4242"), s.field(budget, "order"))
	})

	s.Run("budgets store-limit takes the budget from the path and stores no period", func() {
		id := s.storeBudget(shared)

		limit := s.store("budgets store-limit", "/v1/budgets/"+id+"/limits",
			map[string]any{"start": "2027-04-01", "end": "2027-04-30", "amount": "100"})

		s.Equal(id, s.str(limit, "budget_id"))
		s.NotEqual("yearly", s.field(limit, "period"))
	})

	s.Run("currencies store does not make the currency primary", func() {
		body, _ := newCurrency()
		base, ok := s.decodeJSON([]byte(body)).(map[string]any)
		s.Require().True(ok)

		s.Equal(false, s.field(s.store("currencies store", "/v1/currencies", base), "primary"))
	})

	s.Run("link-types store always stores an editable link type", func() {
		base, ok := s.decodeJSON([]byte(linkType(newLinkTypeName()))).(map[string]any)
		s.Require().True(ok)

		s.Equal(true, s.field(s.store("link-types store", "/v1/link-types", base), "editable"))
	})

	// The account is in USD, so that the server accepts the currency code; it stores the primary currency all the same.
	s.Run("piggy-banks store stores an active, empty piggy bank in the primary currency", func() {
		name := newAccountName()
		account := s.str(s.apiStore(shared, "/v1/accounts", s.jsonBody(map[string]any{
			"name": name, "type": "asset", "account_role": "defaultAsset", "currency_id": usd,
		})), "id")

		piggy := s.store("piggy-banks store", "/v1/piggy-banks", map[string]any{
			"name": "e2e piggy bank " + randomSuffix(), "target_amount": "100", "start_date": "2030-01-01",
			"accounts": []any{map[string]any{"account_id": account, "current_amount": "0"}},
		})

		s.Equal(true, s.field(piggy, "active"))
		s.equalDecimal("0", s.str(piggy, "current_amount"))
		s.Equal(seededPrimaryCurrency, s.str(piggy, "currency_code"))
		accounts := s.items(piggy, "accounts")
		s.Require().Len(accounts, 1)
		s.Equal(account, s.str(accounts[0], "account_id"))
		s.Equal(name, s.str(accounts[0], "name"))
	})

	s.Run("rules store numbers triggers and actions by their position", func() {
		s.requirePositions(s.store("rules store", "/v1/rules", s.twoItemRule()))
	})

	for command, base := range map[string]map[string]any{
		"preferences store": {"name": newPreferenceName(), "data": "e2e"},
		"users store":       {"email": newUserEmail()},
	} {
		s.Run(command+" sets the times itself", func() {
			stored := s.store(command, "/v1/"+strings.Fields(command)[0], base)

			s.NotContains(s.str(stored, "created_at"), "2001-")
			s.NotContains(s.str(stored, "updated_at"), "2001-")
		})
	}
}

// twoItemRule returns the body of a rule with two triggers and two actions in a new rule group of the shared instance.
func (s *NoEffectSuite) twoItemRule() map[string]any {
	s.T().Helper()

	body := rule(newRuleTitle(), s.storeRuleGroup(s.env.shared), "update-journal", randomSuffix(), "e2e")
	body["triggers"] = []any{
		map[string]any{"type": "description_contains", "value": randomSuffix()},
		map[string]any{"type": "description_starts", "value": randomSuffix()},
	}
	body["actions"] = []any{
		map[string]any{"type": "set_notes", "value": "e2e"},
		map[string]any{"type": "set_category", "value": "e2e category"},
	}

	return body
}

// requirePositions requires that triggers and actions of the attributes of a stored [NoEffectSuite.twoItemRule] are in
// the order in which they were sent and numbered from 1.
func (s *NoEffectSuite) requirePositions(attributes any) {
	s.T().Helper()

	for key, types := range map[string][]string{
		"triggers": {"description_contains", "description_starts"},
		"actions":  {"set_notes", "set_category"},
	} {
		items := s.items(attributes, key)
		s.Require().Len(items, len(types), key)
		for i, item := range items {
			s.Equal(types[i], s.str(item, "type"), "%s[%d]", key, i)
			s.Equal(json.Number(strconv.Itoa(i+1)), s.field(item, "order"), "%s[%d]", key, i)
		}
	}
}

// updateTarget is an object whose update shows whether the server reads a field.
type updateTarget struct {
	// path is the path of the object below /api.
	path string
	// base holds the fields that the update needs besides those without effect, with the stored values.
	base map[string]any
}

// updateTargets returns for each update command of [noEffectBodies], except `rules update`, a function that stores an
// object for it on the shared instance.
func (s *NoEffectSuite) updateTargets() map[string]func() updateTarget {
	shared := s.env.shared

	return map[string]func() updateTarget{
		"budgets update": func() updateTarget {
			return updateTarget{path: "/v1/budgets/" + s.storeBudget(shared)}
		},
		"budgets update-limit": func() updateTarget {
			budget := s.storeBudget(shared)
			limit := s.storeBudgetLimit(shared, budget, "2027-04-01", "2027-04-30", "100")

			return updateTarget{path: "/v1/budgets/" + budget + "/limits/" + limit}
		},
		"currencies update": func() updateTarget {
			body, code := newCurrency()
			s.apiStore(shared, "/v1/currencies", body)

			return updateTarget{path: "/v1/currencies/" + code}
		},
		"exchange-rates update": func() updateTarget {
			from, fromCode := newCurrency()
			to, toCode := newCurrency()
			s.apiStore(shared, "/v1/currencies", from)
			s.apiStore(shared, "/v1/currencies", to)
			rate := s.apiStore(shared, "/v1/exchange-rates", s.jsonBody(map[string]any{
				"from": fromCode, "to": toCode, "date": "2026-03-01", "rate": "1.5",
			}))

			return updateTarget{path: "/v1/exchange-rates/" + s.str(rate, "id"), base: map[string]any{"rate": "1.5"}}
		},
		"piggy-banks update": func() updateTarget {
			account := s.storeAccount(shared)

			return updateTarget{
				path: "/v1/piggy-banks/" + s.storePiggyBank(shared, account),
				base: map[string]any{"accounts": []any{map[string]any{"account_id": account, "current_amount": "0"}}},
			}
		},
		"transactions update": func() updateTarget {
			body := withdrawal(s.storeAccount(shared), "e2e no effect "+randomSuffix(), "2026-05-03", "1")
			group, journal := s.storeTransaction(shared,
				s.withSplit(body, map[string]any{"foreign_amount": "2", "foreign_currency_code": "USD"}))
			splits := s.items(s.apiData(shared, "/v1/transactions/"+group), "attributes", "transactions")
			s.Require().Len(splits, 1)
			s.Require().Equal("USD", s.str(splits[0], "foreign_currency_code"), "the split needs a foreign currency")

			return updateTarget{
				path: "/v1/transactions/" + group,
				base: map[string]any{"transactions": []any{map[string]any{"transaction_journal_id": journal}}},
			}
		},
		"users update": func() updateTarget {
			email := newUserEmail()
			user := s.apiStore(shared, "/v1/users", userBody(email))

			return updateTarget{path: "/v1/users/" + s.str(user, "id"), base: map[string]any{"email": email}}
		},
		"webhooks update": func() updateTarget {
			body := webhook(newWebhookTitle())
			hook := s.apiStore(shared, "/v1/webhooks", s.jsonBody(body))

			return updateTarget{path: "/v1/webhooks/" + s.str(hook, "id"), base: body}
		},
	}
}

// requireUpdated sends body to PUT /api+path on the shared instance and requires 200.
func (s *NoEffectSuite) requireUpdated(path string, body any) {
	s.T().Helper()

	status, res := s.api(s.env.shared, http.MethodPut, path, s.jsonBody(body))
	s.Require().Equal(http.StatusOK, status, "PUT %s: %v", path, res)
}

func (s *NoEffectSuite) TestServerIgnoresFieldsOfUpdate() {
	shared := s.env.shared
	// attributes leaves out the time of the last change after checking that it is not the one that was sent.
	attributes := func(path string) map[string]any {
		attributes, ok := s.field(s.apiData(shared, path), "attributes").(map[string]any)
		s.Require().True(ok, "%s has no attributes", path)
		s.NotContains(s.str(attributes, "updated_at"), "2001-")
		delete(attributes, "updated_at")

		return attributes
	}

	targets := s.updateTargets()
	for command, body := range noEffectBodies() {
		if !strings.Contains(command, " update") || command == "rules update" {
			continue
		}
		s.Run(command+" changes nothing", func() {
			s.Require().Contains(targets, command, "no object to update")
			object := targets[command]()
			before := attributes(object.path)

			s.requireUpdated(object.path, merged(object.base, body))

			s.Equal(before, attributes(object.path))
		})
	}

	// The server has code that makes a new secret for true, but its request class does not pass the field on.
	s.Run("webhooks update keeps the secret with true", func() {
		object := targets["webhooks update"]()
		before := attributes(object.path)
		s.Require().NotEmpty(before["secret"])

		s.requireUpdated(object.path, merged(object.base, map[string]any{"secret": true}))

		s.Equal(before, attributes(object.path))
	})

	s.Run("rules update numbers triggers and actions by their position", func() {
		body := s.twoItemRule()
		path := "/v1/rules/" + s.str(s.apiStore(shared, "/v1/rules", s.jsonBody(body)), "id")

		s.requireUpdated(path, merged(body, noEffectBodies()["rules update"]))

		s.requirePositions(s.field(s.apiData(shared, path), "attributes"))
	})
}

// TestServerIgnoresBatchSubmissionOfUpdate shows it by a rule: the server defers the rules of a batch submission until
// `batch finish` (see [BatchSuite]), and those of an update run at once.
func (s *NoEffectSuite) TestServerIgnoresBatchSubmissionOfUpdate() {
	shared := s.env.shared
	marker := randomSuffix()
	group, journal := s.storeTransaction(shared,
		withdrawal(s.storeAccount(shared), "e2e no effect "+marker, "2026-05-03", "1"))
	s.storeRule(shared, s.storeRuleGroup(shared), marker, "e2e notes "+marker)

	s.requireUpdated("/v1/transactions/"+group, map[string]any{
		"batch_submission": true, "apply_rules": true,
		"transactions": []any{map[string]any{"transaction_journal_id": journal, "amount": "2"}},
	})

	s.Equal("e2e notes "+marker, s.splitNotes(shared, group), "the rule must run")
}

// TestServerIgnoresFireWebhooksOfBudgets counts the messages of an own active webhook. The suites run one after
// another, so it sees only the budget of this test, and the test deletes it at its end.
func (s *NoEffectSuite) TestServerIgnoresFireWebhooksOfBudgets() {
	shared := s.env.shared
	hook := webhook(newWebhookTitle())
	hook["active"] = true
	hook["triggers"] = []any{"STORE_BUDGET", "UPDATE_BUDGET"}
	hook["responses"] = []any{"BUDGET"}
	path := "/v1/webhooks/" + s.str(s.apiStore(shared, "/v1/webhooks", s.jsonBody(hook)), "id")
	defer func() {
		status, res := s.api(shared, http.MethodDelete, path, "")
		s.Equal(http.StatusNoContent, status, "delete the webhook: %v", res)
	}()

	budget := s.str(s.apiStore(shared, "/v1/budgets",
		s.jsonBody(map[string]any{"name": newBudgetName(), "fire_webhooks": false})), "id")
	s.Len(s.apiAll(shared, path+"/messages", nil), 1, "messages after the store")

	s.requireUpdated("/v1/budgets/"+budget, map[string]any{"name": newBudgetName(), "fire_webhooks": false})
	s.Len(s.apiAll(shared, path+"/messages", nil), 2, "messages after the update")
}
