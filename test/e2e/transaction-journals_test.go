//go:build e2e

package e2e_test

import (
	"encoding/json"
	"strconv"
)

// seededLinkType is a link type that every new instance has. Tests only link with it, they never change it.
const seededLinkType = "Related"

// TransactionJournalsSuite covers the transaction-journals group. A journal is one split of a transaction group and
// has no store of its own: it comes from a transaction the test stores through the API on its own asset account
// (docs/development.md, "Writing end-to-end tests").
type TransactionJournalsSuite struct {
	groupSuite
}

// journalIDs returns the journal id of each split of the transaction group id on f by description, read through the
// API.
func (s *TransactionJournalsSuite) journalIDs(f *firefly, id string) map[string]string {
	s.T().Helper()

	data := s.apiData(f, "/v1/transactions/"+id)
	s.Require().NotNil(data, "transaction %s", id)
	journals := map[string]string{}
	for _, split := range s.items(data, "attributes", "transactions") {
		journals[s.str(split, "description")] = s.str(split, "transaction_journal_id")
	}

	return journals
}

// linkTypeID returns the id of the link type name on f, read through the API.
func (s *TransactionJournalsSuite) linkTypeID(f *firefly, name string) string {
	s.T().Helper()

	for _, linkType := range s.apiAll(f, "/v1/link-types", nil) {
		if s.str(linkType, "attributes", "name") == name {
			return s.str(linkType, "id")
		}
	}
	s.Require().Failf("no link type", "link type %q not found", name)

	return ""
}

func (s *TransactionJournalsSuite) TestGetTransaction() {
	shared := s.env.shared

	s.Run("get-transaction prints the transaction group of the journal", func() {
		description := "e2e journal " + randomSuffix()
		group, journal := s.storeTransaction(shared, withdrawal(s.storeAccount(shared), description, "2026-05-03", "1"))

		got := s.requireJSON(s.run(shared, "transaction-journals", "get-transaction", journal))

		s.Equal("transactions", s.str(got, "data", "type"))
		s.Equal(group, s.str(got, "data", "id"))
		journals := map[string]string{}
		for _, split := range s.items(got, "data", "attributes", "transactions") {
			journals[s.str(split, "transaction_journal_id")] = s.str(split, "description")
		}
		s.Equal(description, journals[journal])
	})

	s.Run("get-transaction of an unknown journal is not found", func() {
		s.requireFailure(s.run(shared, "transaction-journals", "get-transaction", unknownID), 1,
			`(?m)^error: firefly api: not found: `)
	})

	s.Run("get-transaction without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "transaction-journals", "get-transaction"),
			"error: usage error: transaction-journals get-transaction: missing argument <id>, "+
				"see 'ff3 help transaction-journals get-transaction'")
	})
}

func (s *TransactionJournalsSuite) TestListLinks() {
	shared := s.env.shared

	s.Run("list-links contains the link between two own journals", func() {
		account := s.storeAccount(shared)
		_, inward := s.storeTransaction(shared, withdrawal(account, "e2e inward "+randomSuffix(), "2026-05-03", "1"))
		_, outward := s.storeTransaction(shared, withdrawal(account, "e2e outward "+randomSuffix(), "2026-05-03", "2"))
		link := s.str(s.apiStore(shared, "/v1/transaction-links", s.jsonBody(map[string]string{
			"link_type_id": s.linkTypeID(shared, seededLinkType),
			"inward_id":    inward,
			"outward_id":   outward,
		})), "id")

		for _, journal := range []string{inward, outward} {
			links := s.allPages(shared, "transaction-journals", "list-links", journal)

			s.Contains(s.ids(links), link, "links of journal %s", journal)
		}
	})

	s.Run("list-links passes the paging flags", func() {
		_, journal := s.storeTransaction(shared,
			withdrawal(s.storeAccount(shared), "e2e links "+randomSuffix(), "2026-05-03", "1"))

		list := s.requireJSON(s.run(shared, "transaction-journals", "list-links", "--page", "2", "--limit", "1", journal))

		s.Empty(s.items(list, "data"), "the journal has no links")
		s.Equal(json.Number("1"), s.field(list, "meta", "pagination", "per_page"))
		s.Equal(json.Number("2"), s.field(list, "meta", "pagination", "current_page"))
	})

	s.Run("list-links divides the links of a journal into pages and lists none twice", func() {
		account := s.storeAccount(shared)
		linkType := s.linkTypeID(shared, seededLinkType)
		journals := make([]string, 3)
		for i := range journals {
			_, journals[i] = s.storeTransaction(shared, withdrawal(account, "e2e pages "+randomSuffix(), "2026-05-03", "1"))
		}
		// The journal is on both sides, because the server collects the links of the two sides separately.
		links := make([]string, 0, 2)
		for _, sides := range [][]string{{journals[0], journals[1]}, {journals[2], journals[0]}} {
			links = append(links, s.str(s.apiStore(shared, "/v1/transaction-links", s.jsonBody(map[string]string{
				"link_type_id": linkType, "inward_id": sides[0], "outward_id": sides[1],
			})), "id"))
		}

		var listed []string
		for number := 1; number <= len(links); number++ {
			page := strconv.Itoa(number)
			list := s.requireJSON(s.run(shared, "transaction-journals", "list-links", "--page", page, "--limit", "1",
				journals[0]))

			s.Len(s.items(list, "data"), 1, "links of page %s", page)
			s.Equal(json.Number(page), s.field(list, "meta", "pagination", "current_page"))
			s.Equal(json.Number("2"), s.field(list, "meta", "pagination", "total_pages"))
			listed = append(listed, s.ids(s.items(list, "data"))...)
		}
		s.ElementsMatch(links, listed)
	})

	s.Run("list-links of an unknown journal is not found", func() {
		s.requireFailure(s.run(shared, "transaction-journals", "list-links", unknownID), 1,
			`(?m)^error: firefly api: not found: `)
	})
}

func (s *TransactionJournalsSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes one split and keeps the other split of the group", func() {
		account := s.storeAccount(shared)
		removed, kept := "e2e removed "+randomSuffix(), "e2e kept "+randomSuffix()
		body := withdrawal(account, removed, "2026-05-03", "1")
		other := withdrawal(account, kept, "2026-05-03", "2")
		body["group_title"] = "e2e split " + randomSuffix()
		body["transactions"] = append(s.items(body, "transactions"), s.items(other, "transactions")...)
		group, _ := s.storeTransaction(shared, body)
		journals := s.journalIDs(shared, group)

		res := s.run(shared, "transaction-journals", "delete", journals[removed])

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.apiData(shared, "/v1/transaction-journals/"+journals[removed]), "the journal must be deleted")
		s.Equal(map[string]string{kept: journals[kept]}, s.journalIDs(shared, group), "the other split must remain")
	})

	s.Run("delete of an unknown journal is not found", func() {
		s.requireFailure(s.run(shared, "transaction-journals", "delete", unknownID), 1,
			`(?m)^error: firefly api: not found: `)
	})
}

func (s *TransactionJournalsSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help transaction-journals lists the verbs of the group", func() {
		res := s.run(shared, "help", "transaction-journals")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{"delete", "get-transaction", "list-links"} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "transaction-journals", "get"),
			`error: usage error: unknown command "transaction-journals get", see 'ff3 help transaction-journals'`)
	})
}
