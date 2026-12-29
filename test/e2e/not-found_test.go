//go:build e2e

package e2e_test

import (
	"strings"
)

// NotFoundSuite covers the commands whose only argument is the ID of an object. A command whose unknown object is
// something else, such as a currency code or a limit of an existing budget, has its case in the suite of its group. So
// do the commands of webhooks, because 6.7.23 answers them differently.
type NotFoundSuite struct {
	groupSuite
}

// TestUnknownID runs each command with an ID that no object has. The server must answer with 404, and not, for example,
// with an empty list or a success.
func (s *NotFoundSuite) TestUnknownID() {
	for _, tc := range []struct{ command, stdin string }{
		{command: "accounts get"},
		{command: "accounts list-attachment"},
		{command: "accounts list-piggy-bank"},
		{command: "accounts list-transaction"},
		{command: "accounts update", stdin: `{"name":"e2e"}`},
		{command: "accounts delete"},
		{command: "attachments get"},
		{command: "attachments download"},
		{command: "attachments update", stdin: `{"title":"e2e"}`},
		{command: "attachments upload", stdin: "content"},
		{command: "attachments delete"},
		{command: "available-budgets get"},
		{command: "bills get"},
		{command: "bills list-attachment"},
		{command: "bills list-rule"},
		{command: "bills list-transaction"},
		{command: "bills update", stdin: `{"name":"e2e"}`},
		{command: "bills delete"},
		{command: "budgets get"},
		{command: "budgets list-attachment"},
		{command: "budgets list-limit"},
		{command: "budgets list-transaction"},
		{command: "budgets store-limit", stdin: `{"start":"2027-04-01","end":"2027-04-30","amount":"1"}`},
		{command: "budgets update", stdin: `{"name":"e2e"}`},
		{command: "budgets delete"},
		{command: "categories get"},
		{command: "categories list-attachment"},
		{command: "categories list-transaction"},
		{command: "categories update", stdin: `{"name":"e2e"}`},
		{command: "categories delete"},
		{command: "exchange-rates get"},
		{command: "exchange-rates update", stdin: `{"rate":"1"}`},
		{command: "exchange-rates delete"},
		{command: "link-types get"},
		{command: "link-types list-transaction"},
		{command: "link-types update", stdin: `{"name":"e2e"}`},
		{command: "link-types delete"},
		{command: "object-groups get"},
		{command: "object-groups list-bill"},
		{command: "object-groups list-piggy-bank"},
		{command: "object-groups update", stdin: `{"title":"e2e"}`},
		{command: "object-groups delete"},
		{command: "piggy-banks get"},
		{command: "piggy-banks list-account"},
		{command: "piggy-banks list-attachment"},
		{command: "piggy-banks list-event"},
		{command: "piggy-banks update", stdin: `{"name":"e2e"}`},
		{command: "piggy-banks delete"},
		{command: "recurrences get"},
		{command: "recurrences list-transaction"},
		{command: "recurrences trigger --date 2030-02-01"},
		{command: "recurrences update", stdin: `{"title":"e2e"}`},
		{command: "recurrences delete"},
		{command: "rule-groups get"},
		{command: "rule-groups list-rule"},
		{command: "rule-groups test --start 2026-07-01 --end 2026-07-31"},
		{command: "rule-groups fire"},
		{command: "rule-groups update", stdin: `{"title":"e2e"}`},
		{command: "rule-groups delete"},
		{command: "rules get"},
		{command: "rules test --start 2026-07-01 --end 2026-07-31"},
		{command: "rules fire"},
		{command: "rules update", stdin: `{"title":"e2e"}`},
		{command: "rules delete"},
		{command: "subscriptions get"},
		{command: "subscriptions list-attachment"},
		{command: "subscriptions list-rule"},
		{command: "subscriptions list-transaction"},
		{command: "subscriptions update", stdin: `{"name":"e2e"}`},
		{command: "subscriptions delete"},
		{command: "tags get"},
		{command: "tags list-attachment"},
		{command: "tags list-transaction"},
		{command: "tags update", stdin: `{"tag":"e2e"}`},
		{command: "tags delete"},
		{command: "transaction-journals get-transaction"},
		{command: "transaction-journals list-links"},
		{command: "transaction-journals delete"},
		{command: "transaction-links get"},
		{command: "transaction-links update", stdin: `{"notes":"e2e"}`},
		{command: "transaction-links delete"},
		{command: "transactions get"},
		{command: "transactions list-attachment"},
		{command: "transactions list-event"},
		{command: "transactions update", stdin: `{"transactions":[{"description":"e2e"}]}`},
		{command: "transactions delete"},
		{command: "user-groups get"},
		{command: "user-groups update", stdin: `{"title":"e2e"}`},
		{command: "users get"},
		{command: "users update", stdin: `{"email":"e2e-unknown@example.com","role":null,"blocked":false}`},
		{command: "users delete " + confirmFlag},
	} {
		s.Run(tc.command, func() {
			args := append(strings.Fields(tc.command), unknownID)

			s.requireNotFound(s.runWith(s.env.shared, cliInput{stdin: tc.stdin}, args...))
		})
	}
}
