//go:build unit

package firefly

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
)

const (
	kindID     = "ID"
	kindDate   = "date"
	reasonNoID = "an ID is a number from 1 to 2147483646, written in digits only"
)

// pathArgs lists the kinds of all path arguments of the API, in path order. They come from the source of the server:
// routes/api.php has the route, and config/bindables.php the class whose routeBinder reads the value. "ID" means that
// routeBinder does nothing with the value but (int), so it knows no word. With "name or ID" it looks for the name
// first.
func pathArgs() map[string][]string {
	return map[string][]string{
		"/v1/accounts/{id}":                                           {"ID"},
		"/v1/accounts/{id}/attachments":                               {"ID"},
		"/v1/accounts/{id}/piggy-banks":                               {"ID"},
		"/v1/accounts/{id}/transactions":                              {"ID"},
		"/v1/attachments/{id}":                                        {"ID"},
		"/v1/attachments/{id}/download":                               {"ID"},
		"/v1/attachments/{id}/upload":                                 {"ID"},
		"/v1/available-budgets/{id}":                                  {"ID"},
		"/v1/bills/{id}":                                              {"ID"},
		"/v1/bills/{id}/attachments":                                  {"ID"},
		"/v1/bills/{id}/rules":                                        {"ID"},
		"/v1/bills/{id}/transactions":                                 {"ID"},
		"/v1/budgets/{id}":                                            {"ID"},
		"/v1/budgets/{id}/attachments":                                {"ID"},
		"/v1/budgets/{id}/limits":                                     {"ID"},
		"/v1/budgets/{id}/limits/{limitId}":                           {"ID", "ID"},
		"/v1/budgets/{id}/limits/{limitId}/transactions":              {"ID", "ID"},
		"/v1/budgets/{id}/transactions":                               {"ID"},
		"/v1/categories/{id}":                                         {"ID"},
		"/v1/categories/{id}/attachments":                             {"ID"},
		"/v1/categories/{id}/transactions":                            {"ID"},
		"/v1/configuration/{name}":                                    {"name"},
		"/v1/cron/{cliToken}":                                         {"cron token"},
		"/v1/currencies/{code}":                                       {"currency code"},
		"/v1/currencies/{code}/accounts":                              {"currency code"},
		"/v1/currencies/{code}/available-budgets":                     {"currency code"},
		"/v1/currencies/{code}/bills":                                 {"currency code"},
		"/v1/currencies/{code}/budget-limits":                         {"currency code"},
		"/v1/currencies/{code}/cer":                                   {"currency code"},
		"/v1/currencies/{code}/disable":                               {"currency code"},
		"/v1/currencies/{code}/enable":                                {"currency code"},
		"/v1/currencies/{code}/primary":                               {"currency code"},
		"/v1/currencies/{code}/recurrences":                           {"currency code"},
		"/v1/currencies/{code}/rules":                                 {"currency code"},
		"/v1/currencies/{code}/transactions":                          {"currency code"},
		"/v1/exchange-rates/by-currencies/{from}/{to}":                {"currency code", "currency code"},
		"/v1/exchange-rates/by-date/{date}":                           {kindDate},
		"/v1/exchange-rates/{from}/{to}":                              {"currency code", "currency code"},
		"/v1/exchange-rates/{from}/{to}/{date}":                       {"currency code", "currency code", kindDate},
		"/v1/exchange-rates/{id}":                                     {"ID"},
		"/v1/link-types/{id}":                                         {"ID"},
		"/v1/link-types/{id}/transactions":                            {"ID"},
		"/v1/notifications/test/{channel}":                            {"name"},
		"/v1/object-groups/{id}":                                      {"ID"},
		"/v1/object-groups/{id}/bills":                                {"ID"},
		"/v1/object-groups/{id}/piggy-banks":                          {"ID"},
		"/v1/piggy-banks/{id}":                                        {"ID"},
		"/v1/piggy-banks/{id}/accounts":                               {"ID"},
		"/v1/piggy-banks/{id}/attachments":                            {"ID"},
		"/v1/piggy-banks/{id}/events":                                 {"ID"},
		"/v1/preferences-list/{preferenceList}":                       {"names"},
		"/v1/preferences/{name}":                                      {"name or ID"},
		"/v1/recurrences/{id}":                                        {"ID"},
		"/v1/recurrences/{id}/transactions":                           {"ID"},
		"/v1/recurrences/{id}/trigger":                                {"ID"},
		"/v1/release-notes/{version}":                                 {"version"},
		"/v1/rule-groups/{id}":                                        {"ID"},
		"/v1/rule-groups/{id}/rules":                                  {"ID"},
		"/v1/rule-groups/{id}/test":                                   {"ID"},
		"/v1/rule-groups/{id}/trigger":                                {"ID"},
		"/v1/rules/{id}":                                              {"ID"},
		"/v1/rules/{id}/test":                                         {"ID"},
		"/v1/rules/{id}/trigger":                                      {"ID"},
		"/v1/subscriptions/{id}":                                      {"ID"},
		"/v1/subscriptions/{id}/attachments":                          {"ID"},
		"/v1/subscriptions/{id}/rules":                                {"ID"},
		"/v1/subscriptions/{id}/transactions":                         {"ID"},
		"/v1/tags/{tag}":                                              {"name or ID"},
		"/v1/tags/{tag}/attachments":                                  {"name or ID"},
		"/v1/tags/{tag}/transactions":                                 {"name or ID"},
		"/v1/transaction-journals/{id}":                               {"ID"},
		"/v1/transaction-journals/{id}/links":                         {"ID"},
		"/v1/transaction-links/{id}":                                  {"ID"},
		"/v1/transactions/{id}":                                       {"ID"},
		"/v1/transactions/{id}/attachments":                           {"ID"},
		"/v1/transactions/{id}/piggy-bank-events":                     {"ID"},
		"/v1/user-groups/{id}":                                        {"ID"},
		"/v1/users/{id}":                                              {"ID"},
		"/v1/webhooks/{id}":                                           {"ID"},
		"/v1/webhooks/{id}/messages":                                  {"ID"},
		"/v1/webhooks/{id}/messages/{messageId}":                      {"ID", "ID"},
		"/v1/webhooks/{id}/messages/{messageId}/attempts":             {"ID", "ID"},
		"/v1/webhooks/{id}/messages/{messageId}/attempts/{attemptId}": {"ID", "ID", "ID"},
		"/v1/webhooks/{id}/submit":                                    {"ID"},
		"/v1/webhooks/{id}/trigger-transaction/{transactionId}":       {"ID", "ID"},
	}
}

// Kinds of body fields and query parameters.
const (
	kindIDs   = "IDs in one text"
	kindOther = "no ID"
)

// bodyNames lists the kinds of all body fields that look like an ID, see looksLikeID. They come from the requests of
// the server in app/Api/V1/Requests: an ID is converted with (int), convertInteger or integerFromValue.
func bodyNames() map[string]string {
	return map[string]string{
		"account_id":              kindID,
		"attachable_id":           kindID,
		"auto_budget_currency_id": kindID,
		"bill_id":                 kindID,
		"budget_id":               kindID,
		"category_id":             kindID,
		"currency_id":             kindID,
		"destination_id":          kindID,
		"external_id":             kindOther,
		"foreign_currency_id":     kindID,
		"id":                      kindID,
		"inward_id":               kindID,
		"link_type_id":            kindID,
		"object_group_id":         kindID,
		"outward_id":              kindID,
		"piggy_bank_id":           kindID,
		"primary_currency_id":     kindID,
		"rule_group_id":           kindID,
		"sepa_batch_id":           kindOther,
		"sepa_ct_id":              kindOther,
		"source_id":               kindID,
		"tags":                    kindOther,
		"transaction_currency_id": kindID,
		"transaction_journal_id":  kindID,
	}
}

// queryNames lists the kinds of all query parameters, because a name such as accounts does not tell that it holds IDs.
// The server converts IDs with (int), or looks them up in a table.
func queryNames() map[string]string {
	return map[string]string{
		"accounts":            kindIDs,
		"accounts[]":          kindID,
		"active":              kindOther,
		"apply_rules":         kindOther,
		"bills[]":             kindID,
		"budgets[]":           kindID,
		"categories[]":        kindID,
		"code":                kindOther,
		"date":                kindOther,
		"description":         kindOther,
		"end":                 kindOther,
		"expression":          kindOther,
		"external_identifier": kindOther,
		"field":               kindOther,
		"force":               kindOther,
		"include_deleted":     kindOther,
		"internal_reference":  kindOther,
		"limit":               kindOther,
		"notes":               kindOther,
		"objects":             kindOther,
		"page":                kindOther,
		"period":              kindOther,
		"preselected":         kindOther,
		"query":               kindOther,
		"start":               kindOther,
		"tags[]":              kindID,
		"type":                kindOther,
		"types":               kindOther,
		"unused":              kindOther,
	}
}

type IDSuite struct {
	suite.Suite
}

// TestPathArgs fails for a new path argument until somebody has looked up in the server what it is.
func (s *IDSuite) TestPathArgs() {
	kinds, seen := pathArgs(), map[string]bool{}
	for id, create := range client.Bindings() {
		b := binding(create())
		if len(b.Meta.Args) == 0 {
			continue
		}
		seen[b.Meta.Path] = true
		s.Require().Len(kinds[b.Meta.Path], len(b.Meta.Args), "%s: list the arguments of %s", id, b.Meta.Path)

		for i, arg := range b.Meta.Args {
			values := make([]string, len(b.Meta.Args))
			for j := range values {
				values[j] = "1"
				if kinds[b.Meta.Path][j] == kindDate {
					values[j] = "2026-01-31"
				}
			}
			values[i] = "1 x"
			err := b.bindPath(values)

			switch kinds[b.Meta.Path][i] {
			case kindID:
				s.Require().EqualError(err, "invalid request: path "+arg.Name+": "+reasonNoID, id)
			case kindDate:
				s.Require().EqualError(err, "invalid request: path "+arg.Name+
					`: invalid value "1 x", expected a date YYYY-MM-DD`, id)
			default:
				s.Require().NoError(err, "%s: %s", id, arg.Name)
			}
		}
	}
	for path := range kinds {
		s.True(seen[path], "%s is no longer in the API", path)
	}
}

func (s *IDSuite) TestInvalidPathID() {
	for _, value := range []string{"1", "42", "007", "2147483646", "00000000000000000000001"} {
		s.Empty(invalidPathID(value), value)
	}

	for name, value := range map[string]string{
		"empty":                           "",
		"zero, which no object has":       "0",
		"zeros":                           "000",
		"a plus":                          "+1",
		"a minus, which is read as 0":     "-1",
		"a space before":                  " 1",
		"a space after":                   "1 ",
		"a line break":                    "1\n",
		"a no-break space":                "1\u00a0",
		"text behind":                     "1 --dry-run",
		"text without a space":            "1--dry-run",
		"a word":                          "abc",
		"a dot segment":                   "..",
		"a decimal":                       "1.0",
		"an exponent, which is 1000":      "1e3",
		"an underscore":                   "1_0",
		"hexadecimal":                     "0x1",
		"Arabic digits, which are 0":      "\u0661",
		"full-width digits, which are 0":  "\uff11",
		"the first that is read as other": "2147483647",
		"more than 64 bits":               "18446744073709551617",
	} {
		s.Equal(reasonNoID, invalidPathID(value), name)
	}
}

// looksLikeID tells whether a new body field needs a look into the server: by its name, or because it is a list of
// plain values, such as the accounts 1 and 2.
func looksLikeID(name string, t reflect.Type) bool {
	if name == "id" || name == "ids" || strings.HasSuffix(name, "_id") || strings.HasSuffix(name, "_ids") ||
		strings.HasSuffix(name, "Id") || strings.HasSuffix(name, "Ids") || strings.HasSuffix(name, "ID") {
		return true
	}
	elem, list := elemType(t)

	return list && elem.Kind() != reflect.Struct && len(enumValues(elem)) == 0
}

// TestBodyNames fails for a new body field that looks like an ID until somebody has looked up in the server what it is.
func (s *IDSuite) TestBodyNames() {
	kinds, seen, withOwnID := bodyNames(), map[string]bool{}, map[string]bool{}
	var walk func(id string, t reflect.Type)
	walk = func(id string, t reflect.Type) {
		if isOpaque(t) {
			return
		}
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Map:
			walk(id, t.Elem())
		case reflect.Struct:
			for field := range t.Fields() {
				name := jsonName(field)
				if looksLikeID(name, field.Type) {
					s.Contains(kinds, name, "%s: list the body field", id)
				}
				s.Equal(kinds[name] == kindID, isBodyID(name), "%s: %s", id, name)
				if name == ownID {
					withOwnID[id] = true
				}
				seen[name] = true
				walk(id, field.Type)
			}
		default: // no fields
		}
	}
	for id, create := range client.Bindings() {
		if body := create().Body; body != nil {
			walk(id, reflect.TypeOf(body))
		}
	}
	s.Equal(map[string]bool{"updateRecurrence": true}, withOwnID,
		"ff3 refuses an empty id and null: look up what the server does with them in another body")
	for name := range kinds {
		s.True(seen[name], "%s is no longer in the API", name)
	}
}

func (s *IDSuite) TestLooksLikeID() {
	text, texts, numbers := reflect.TypeFor[*string](), reflect.TypeFor[*[]string](), reflect.TypeFor[[]int64]()
	for _, name := range []string{"id", "ids", "foo_id", "foo_ids", "fooId", "fooIds", "fooID"} {
		s.True(looksLikeID(name, text), name)
	}
	s.True(looksLikeID("accounts", texts))
	s.True(looksLikeID("accounts", numbers))
	s.False(looksLikeID("accounts", reflect.TypeFor[*[]client.PiggyBankAccountStore]()))
	s.False(looksLikeID("types", reflect.TypeFor[[]client.AttachableType]()), "a list from an enum")
	s.False(looksLikeID("paid", text))
}

// TestQueryNames fails for every new query parameter until somebody has looked up in the server what it is.
func (s *IDSuite) TestQueryNames() {
	kinds, seen := queryNames(), map[string]bool{}
	for id, create := range client.Bindings() {
		for _, param := range create().Meta.Query {
			s.Contains(kinds, param.Name, "%s: list the query parameter", id)
			s.Equal(kinds[param.Name] == kindID, isQueryID(param.Name), "%s: %s", id, param.Name)
			s.Equal(kinds[param.Name] == kindIDs, isQueryIDList(param.Name), "%s: %s", id, param.Name)
			seen[param.Name] = true
		}
	}
	for name := range kinds {
		s.True(seen[name], "%s is no longer in the API", name)
	}
}

const noIDReason = "expected an ID, written in digits only, of at most 64 bits"

func (s *IDSuite) TestInvalidBodyID() {
	for _, name := range []string{"source_id", "id"} {
		for _, value := range []string{"0", "1", "007", "2147483647", "9223372036854775807"} {
			s.Empty(invalidBodyID(name, value), value)
		}
		for _, value := range []string{
			"abc", "12abc", "1e1", "1.0", "+1", "-1", " 1", "1 ", " ", "1,2", "0x1", "１", "9223372036854775808", "<nil>",
		} {
			s.Equal(fmt.Sprintf("invalid value %q, %s", value, noIDReason), invalidBodyID(name, value), value)
		}
	}

	s.Empty(invalidBodyID("source_id", ""), "removes a link")
	s.Empty(invalidBodyNull("source_id"), "removes a link")
	s.Equal(`invalid value "", `+noIDReason, invalidBodyID("id", ""))
	s.Equal("invalid value null, "+noIDReason, invalidBodyNull("id"))
	s.Empty(invalidBodyID("tags", "abc"), "names, other than tags[] in the query")
	s.Empty(invalidBodyID("notes", "abc"))
}

func (s *IDSuite) TestInvalidQueryID() {
	for _, value := range []string{"1", "007", "9223372036854775807"} {
		s.Empty(invalidQueryID("tags[]", value), value)
	}
	for _, value := range []string{"0", "-1", "+1", "9223372036854775808"} {
		s.Equal(fmt.Sprintf("invalid value %q, %s", value, noIDReason), invalidQueryID("tags[]", value), value)
	}
	s.Empty(invalidQueryID("notes", "abc"))
}

func (s *IDSuite) TestInvalidQueryIDs() {
	for _, value := range []string{"1", "1,2", "1, 2", " 1 ,2 ", "1,", "1,,2", ",1", "01", "9223372036854775807"} {
		s.Empty(invalidQueryID("accounts", value), value)
	}
	for _, value := range []string{
		"", " ", ",", " , ", "abc", "1abc", "1,abc", "1 2", "1;2", "-1", "+1", "1.5", "0", "1,0", "9223372036854775808",
	} {
		s.Equal(fmt.Sprintf("invalid value %q, expected IDs separated by commas, written in digits only", value),
			invalidQueryID("accounts", value), value)
	}
}

// TestBodyIDs checks the places of IDs in a body, and that the wrong JSON type of one is still reported as such.
func (s *IDSuite) TestBodyIDs() {
	const noID = ", expected an ID, written in digits only, of at most 64 bits"
	transaction, recurrence := reflect.TypeFor[client.TransactionStore](), reflect.TypeFor[client.RecurrenceUpdate]()
	for name, in := range map[string]struct {
		body string
		t    reflect.Type
		want string
	}{
		"in a list": {
			`{"transactions":[{"source_id":"1"},{"source_id":"1e0"}]}`, transaction,
			`transactions[1].source_id: invalid value "1e0"` + noID,
		},
		"named id": {`{"transactions":[{"id":"abc"}]}`, recurrence, `transactions[0].id: invalid value "abc"` + noID},
		"at the top": {
			`{"rule_group_id":"x"}`, reflect.TypeFor[client.RuleStore](), `rule_group_id: invalid value "x"` + noID,
		},
		"the first of two": {
			`{"transactions":[{"budget_id":"a","bill_id":"b"}]}`, transaction,
			`transactions[0].budget_id: invalid value "a"` + noID,
		},
		"a negative integer": {
			`{"transactions":[{"piggy_bank_id":-1}]}`, transaction,
			`transactions[0].piggy_bank_id: invalid value "-1"` + noID,
		},
		"an integer for a text": {
			`{"transactions":[{"source_id":1}]}`, transaction, "transactions[0].source_id: expected string, got number",
		},
		"what removes a link": {
			`{"transactions":[{"budget_id":"","category_id":null,"bill_id":"0","piggy_bank_id":0}]}`, transaction, "",
		},
		"an empty id": {
			`{"transactions":[{"id":"","description":"n"}]}`, recurrence, `transactions[0].id: invalid value ""` + noID,
		},
		"null as id": {
			`{"transactions":[{"id":null,"description":"n"}]}`, recurrence, "transactions[0].id: invalid value null" + noID,
		},
		"0 as id":       {`{"transactions":[{"id":"0"}]}`, recurrence, ""},
		"names of tags": {`{"transactions":[{"tags":["abc"]}]}`, transaction, ""},
		"a free value":  {`{"name":"n","data":{"id":"abc"}}`, reflect.TypeFor[client.Preference](), ""},
		"free keys": {
			`{"from":"EUR","rates":{"id":"1.5","x_id":"1.5"}}`,
			reflect.TypeFor[client.CurrencyExchangeRateStoreByDate](), "",
		},
		"a negative integer of a budget limit": {
			`{"currency_id":-1}`, reflect.TypeFor[client.BudgetLimitStore](), `currency_id: invalid value "-1"` + noID,
		},
		"a list of IDs": {
			`{"id":["1","x"]}`, reflect.TypeFor[struct {
				IDs []string `json:"id"`
			}](), `id[1]: invalid value "x"` + noID,
		},
		"IDs of other systems": {
			`{"transactions":[{"external_id":"a-1","sepa_ct_id":"b 2","sepa_batch_id":"3c"}]}`, transaction, "",
		},
	} {
		s.Run(name, func() {
			err := checkBody([]byte(in.body), in.t, nil)

			if in.want == "" {
				s.Require().NoError(err)

				return
			}
			s.Require().EqualError(err, "invalid request: "+in.want)
		})
	}
}

// TestOrder has two kinds of mistakes in one body, the one that is reported first behind the other.
func (s *IDSuite) TestOrder() {
	const (
		day     = `"date":"2026-02-30"`
		id      = `"source_id":"x"`
		enum    = `"type":"x"`
		kind    = `"amount":1`
		unknown = `"x":1`
	)
	for name, tc := range map[string]struct{ body, want string }{
		"unknown fields before missing ones": {`{"transactions":[{` + unknown + `}]}`, "unknown fields: transactions[0].x"},
		"missing fields before types":        {`{"transactions":[{` + kind + `}]}`, "missing fields: group_title; "},
		"types before enums": {
			`{"group_title":null,"transactions":[{` + enum + "," + kind + `}]}`,
			"transactions[0].amount: expected string",
		},
		"enums before IDs": {
			`{"group_title":null,"transactions":[{` + id + "," + enum + `}]}`, `transactions[0].type: invalid value "x"`,
		},
		"IDs before days": {
			`{"group_title":null,"transactions":[{` + day + "," + id + `}]}`,
			`transactions[0].source_id: invalid value "x"`,
		},
	} {
		s.Run(name, func() {
			err := checkBody([]byte(tc.body), reflect.TypeFor[client.TransactionUpdate](), []string{"group_title"})

			s.Require().ErrorContains(err, "invalid request: "+tc.want)
		})
	}
}

func TestID(t *testing.T) {
	suite.Run(t, new(IDSuite))
}
