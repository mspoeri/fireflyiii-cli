//go:build e2e

package e2e_test

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
)

const (
	// linkCommand is the command `tools link-transactions` as it appears in messages.
	linkCommand = "tools link-transactions"
	// refund and refunds are the name and the outward text of a link type that every Firefly III has.
	refund  = "Refund"
	refunds = "(partially) refunds"
)

// ToolsSuite covers the tools group, the commands that need several requests. All suites share the links of the owner,
// so every test links only transactions it booked itself, in December 2026 on its own accounts.
type ToolsSuite struct {
	toolsBase
}

// toolsBase has the fixtures and checks of the suites that run the commands of the tools group. The transactions are in
// December 2026, on accounts of the test.
type toolsBase struct {
	groupSuite
}

// ownTransaction is a transaction of one split that a test booked.
type ownTransaction struct {
	// id is the id of the transaction group, which the command takes; journal is the id of its split, which a link has.
	id, journal string
	description string
	// date and amount are as the server writes them. Only the tests of `tools edit-transactions` set them.
	date, amount string
}

// newPair books two transactions on f. Their ids differ from their journal ids, so that a mix-up of the two is noticed.
func (s *toolsBase) newPair(f *firefly) (ownTransaction, ownTransaction) {
	s.T().Helper()

	// Each further split takes a journal id but no group id, so from here on the journal ids are ahead.
	s.storeSplit(f)
	from, to := s.newTransaction(f), s.newTransaction(f)
	s.Require().NotEqual(from.id, from.journal)
	s.Require().NotEqual(to.id, to.journal)

	return from, to
}

// newTransaction books a transaction of one split on f, with characters in its description that JSON or HTML escapes.
func (s *toolsBase) newTransaction(f *firefly) ownTransaction {
	s.T().Helper()

	description := `e2e "linked" <ü> & ` + randomSuffix()
	id, journal := s.storeTransaction(f, withdrawal(s.storeAccount(f), description, "2026-12-07", "1"))

	return ownTransaction{id: id, journal: journal, description: description}
}

// storeSplit books a transaction of two splits on f and returns its id and the journal ids of the splits.
func (s *toolsBase) storeSplit(f *firefly) (string, []string) {
	s.T().Helper()

	account, title := s.storeAccount(f), "e2e split "+randomSuffix()
	splits := make([]any, 0, 2)
	for _, part := range []string{" one", " two"} {
		splits = append(splits, map[string]any{
			"type": "withdrawal", "description": title + part, "date": "2026-12-07", "amount": "1",
			"source_id": account, "destination_name": title + " shop",
		})
	}
	group := s.apiStore(f, "/v1/transactions", s.jsonBody(map[string]any{"group_title": title, "transactions": splits}))
	stored := s.items(group, "attributes", "transactions")
	journals := make([]string, 0, len(stored))
	for _, split := range stored {
		journals = append(journals, s.str(split, "transaction_journal_id"))
	}
	s.Require().Len(journals, 2)

	return s.str(group, "id"), journals
}

// storeLink links from and to with the type typeName on f through the API, not the CLI, so that from is the subject of
// the sentence, and returns the id of the link. The subject is the inward transaction, see
// [TransactionLinksSuite.TestWebInterface].
func (s *toolsBase) storeLink(f *firefly, typeName string, from, to ownTransaction) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/transaction-links",
		s.jsonBody(linkBody(s.linkTypes(f)[typeName], from.journal, to.journal))), "id")
}

// linkTypes returns the ids of all link types on f by name, read through the API.
func (s *toolsBase) linkTypes(f *firefly) map[string]string {
	s.T().Helper()

	types := map[string]string{}
	for _, item := range s.apiAll(f, "/v1/link-types", nil) {
		types[s.str(item, "attributes", "name")] = s.str(item, "id")
	}

	return types
}

// link runs `ff3 tools link-transactions --type typeName flags... from to` against f.
func (s *toolsBase) link(f *firefly, typeName, from, to string, flags ...string) dockerResult {
	s.T().Helper()

	return s.run(f, slices.Concat([]string{"tools", "link-transactions", "--type", typeName}, flags,
		[]string{from, to})...)
}

// linkLine returns the output line of the command for the result, the link type with its outward text and the two
// transactions. linkID is empty if there is no link.
func (s *toolsBase) linkLine(result, typeName, outward string, from, to ownTransaction, linkID string) string {
	s.T().Helper()

	line := map[string]any{
		"command": linkCommand,
		"result":  result,
		"type":    typeName,
		"from":    map[string]string{"id": from.id, "journal_id": from.journal, "description": from.description},
		"to":      map[string]string{"id": to.id, "journal_id": to.journal, "description": to.description},
		"text":    from.id + " " + outward + " " + to.id,
	}
	if linkID != "" {
		line["link_id"] = linkID
	}

	return s.jsonBody(line)
}

// requireLine requires exit code 0 and exactly the line want on stdout. The order of the keys does not matter.
func (s *toolsBase) requireLine(res dockerResult, want string) {
	s.T().Helper()

	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
	s.Require().Equal(1, strings.Count(res.stdout, "\n"), "lines on stdout:\n%s", res.stdout)
	s.Require().True(strings.HasSuffix(res.stdout, "\n"), "end of the line: %q", res.stdout)
	s.Require().JSONEq(want, res.stdout)
}

// requireLinked requires that res reports the new link of the type typeName with the subject from, and that on f this
// link is the only one of to and has from as its inward side. It returns the id of the link.
func (s *toolsBase) requireLinked(f *firefly, res dockerResult, typeName, outward string, from, to ownTransaction,
) string {
	s.T().Helper()

	id := s.str(s.requireJSON(res), "link_id")
	s.requireLine(res, s.linkLine("ok", typeName, outward, from, to, id))
	s.Require().Equal([]string{id}, s.journalLinks(f, to.journal))
	s.Require().Contains(s.journalLinks(f, from.journal), id)
	attributes := s.linkAttributes(f, id)
	s.Require().Equal(from.journal, s.str(attributes, "inward_id"), "the first transaction is the inward one")
	s.Require().Equal(to.journal, s.str(attributes, "outward_id"))
	s.Require().Equal(s.linkTypes(f)[typeName], s.str(attributes, "link_type_id"))

	return id
}

// requireNoLink requires that none of the journals has a link on f.
func (s *toolsBase) requireNoLink(f *firefly, journals ...string) {
	s.T().Helper()

	for _, journal := range journals {
		s.Require().Empty(s.journalLinks(f, journal), "links of the journal %s", journal)
	}
}

// requireRefused requires that the command fails with exit code 1 and an error that matches every one of patterns,
// both in a real run and with `--dry-run`.
func (s *toolsBase) requireRefused(f *firefly, typeName, from, to string, patterns ...string) {
	s.T().Helper()

	for _, flags := range [][]string{{dryRun}, nil} {
		res := s.link(f, typeName, from, to, flags...)
		s.requireFailure(res, 1, `(?m)^error: `)
		for _, pattern := range patterns {
			s.Require().Regexp(pattern, res.stderr, "flags %v", flags)
		}
	}
}

// word returns a regular expression that finds text only if no letter or digit is next to it, so that the id 12 is not
// found in 112.
func word(text string) string {
	return `(^|[^\pL\pN])` + regexp.QuoteMeta(text) + `($|[^\pL\pN])`
}

func (s *ToolsSuite) TestLink() {
	shared := s.env.shared

	s.Run("the first transaction is the subject, in the output, in the link and in the web interface", func() {
		from, to := s.newPair(shared)

		s.requireLinked(shared, s.link(shared, refund, from.id, to.id), refund, refunds, from, to)

		s.Equal([]string{refunds + " " + to.id}, s.shownLinks(shared, from.id))
		s.Equal([]string{"is (partially) refunded by " + from.id}, s.shownLinks(shared, to.id))
	})

	s.Run("the order of the arguments counts, not that of the ids", func() {
		older, newer := s.newPair(shared)

		s.requireLinked(shared, s.link(shared, refund, newer.id, older.id), refund, refunds, newer, older)
	})

	s.Run("a type that the user created gives the sentence its outward text", func() {
		from, to := s.newPair(shared)
		name := newLinkTypeName()
		s.apiStore(shared, "/v1/link-types", linkType(name))

		s.requireLinked(shared, s.link(shared, name, from.id, to.id), name, name+" outward", from, to)
	})

	s.Run("a link to another transaction does not count as this link", func() {
		from, to := s.newPair(shared)
		other := s.newTransaction(shared)
		s.storeLink(shared, refund, from, other)

		s.requireLinked(shared, s.link(shared, refund, from.id, to.id), refund, refunds, from, to)
	})
}

func (s *ToolsSuite) TestUnchanged() {
	shared := s.env.shared

	s.Run("a second run reports the link of the first one and creates nothing", func() {
		from, to := s.newPair(shared)
		id := s.requireLinked(shared, s.link(shared, refund, from.id, to.id), refund, refunds, from, to)

		res := s.link(shared, refund, from.id, to.id)

		s.requireLine(res, s.linkLine("unchanged", refund, refunds, from, to, id))
		s.Equal([]string{id}, s.journalLinks(shared, from.journal))
		s.Equal([]string{id}, s.journalLinks(shared, to.journal))
	})

	// The two texts of Related are the same, so its sentence is true in both directions.
	s.Run("a link of a type with one text for both directions is found in the opposite direction too", func() {
		from, to := s.newPair(shared)
		id := s.storeLink(shared, "Related", to, from)
		before := s.linkAttributes(shared, id)

		for _, flags := range [][]string{{dryRun}, nil} {
			res := s.link(shared, "Related", from.id, to.id, flags...)

			s.requireLine(res, s.linkLine("unchanged", "Related", "relates to", from, to, id))
		}
		s.Equal(before, s.linkAttributes(shared, id))
		s.Equal([]string{id}, s.journalLinks(shared, from.journal))
		s.Equal([]string{id}, s.journalLinks(shared, to.journal))
	})
}

func (s *ToolsSuite) TestRefused() {
	shared := s.env.shared

	// Firefly III accepts names that differ only in case. The command must not choose one of them.
	s.Run("a type that fits several names only without their case is refused, the exact name works", func() {
		from, to := s.newPair(shared)
		lower := newLinkTypeName()
		upper := strings.ToUpper(lower)
		s.apiStore(shared, "/v1/link-types", linkType(lower))
		s.apiStore(shared, "/v1/link-types", linkType(upper))

		s.requireRefused(shared, "E2E"+strings.TrimPrefix(lower, "e2e"), from.id, to.id, word(lower), word(upper))
		s.requireNoLink(shared, from.journal, to.journal)

		s.requireLinked(shared, s.link(shared, upper, from.id, to.id), upper, upper+" outward", from, to)
	})

	// Firefly III keeps the links of a deleted link type, and they still block the pair.
	s.Run("a link whose type is deleted is an error with its id, and the pair can be linked after its deletion", func() {
		from, to := s.newPair(shared)
		name := newLinkTypeName()
		linkTypeID := s.str(s.apiStore(shared, "/v1/link-types", linkType(name)), "id")
		id := s.storeLink(shared, name, from, to)
		status, _ := s.api(shared, http.MethodDelete, "/v1/link-types/"+linkTypeID, "")
		s.Require().Equal(http.StatusNoContent, status, "delete the link type")

		s.requireRefused(shared, refund, from.id, to.id, `(?m)^error: already linked: link `+id+
			`, whose type no longer exists; delete it with 'ff3 transaction-links delete'$`)
		s.Equal([]string{id}, s.journalLinks(shared, from.journal))

		deleted := s.run(shared, "transaction-links", "delete", id)
		s.Require().Zero(deleted.exitCode, deleted.stderr)
		s.requireLinked(shared, s.link(shared, refund, from.id, to.id), refund, refunds, from, to)
	})
}
