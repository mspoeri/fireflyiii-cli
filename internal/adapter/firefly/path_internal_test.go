//go:build unit

package firefly

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
)

const (
	kindID     = "ID"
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
		"/v1/exchange-rates/by-date/{date}":                           {"date"},
		"/v1/exchange-rates/{from}/{to}":                              {"currency code", "currency code"},
		"/v1/exchange-rates/{from}/{to}/{date}":                       {"currency code", "currency code", "date"},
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

type PathSuite struct {
	suite.Suite
}

// TestPathArgs fails for a new path argument until somebody has looked up in the server what it is.
func (s *PathSuite) TestPathArgs() {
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
			}
			values[i] = "1 x"
			err := b.bindPath(values)

			if kinds[b.Meta.Path][i] == kindID {
				s.Require().EqualError(err, "invalid request: path "+arg.Name+": "+reasonNoID, id)
			} else {
				s.Require().NoError(err, "%s: %s", id, arg.Name)
			}
		}
	}
	for path := range kinds {
		s.True(seen[path], "%s is no longer in the API", path)
	}
}

func (s *PathSuite) TestInvalidID() {
	for _, value := range []string{"1", "42", "007", "2147483646", "00000000000000000000001"} {
		s.Empty(invalidID(value), value)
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
		s.Equal(reasonNoID, invalidID(value), name)
	}
}

func TestPath(t *testing.T) {
	suite.Run(t, new(PathSuite))
}
