//go:build e2e

package e2e_test

import (
	"encoding/json"
	"strings"
)

// transactionLinkFields returns the body fields of `transaction-links store` and `update`, the properties of
// TransactionLinkStore and TransactionLinkUpdate in the spec, sorted by name as the operation help prints them.
func transactionLinkFields() []string {
	return []string{"inward_id", "link_type_id", "link_type_name", "notes", "outward_id"}
}

// TransactionLinksSuite covers the transaction-links group. Transaction links belong to the owner, whom all suites
// share, so every test links only transactions it booked itself, in November 2026 on its own accounts, with a link
// type it created itself.
type TransactionLinksSuite struct {
	groupSuite
}

// linkBody returns the JSON body of a link of the link type linkType from the journal inward to the journal outward.
func linkBody(linkType, inward, outward string) map[string]any {
	return map[string]any{"link_type_id": linkType, "inward_id": inward, "outward_id": outward, "notes": "e2e link"}
}

// newPair returns an own link type and the journal ids of two own transactions on f, for one link.
func (s *TransactionLinksSuite) newPair(f *firefly) (string, []string) {
	s.T().Helper()

	_, journals := s.transactionPair(f, "2026-11-09")

	return s.storeLinkType(f), journals
}

// storeLink links two own transactions with an own link type on f through the API, not the CLI, and returns the id
// of the link and the journal ids of the inward and the outward transaction.
func (s *TransactionLinksSuite) storeLink(f *firefly) (string, []string) {
	s.T().Helper()

	linkType, journals := s.newPair(f)
	body := s.jsonBody(linkBody(linkType, journals[0], journals[1]))

	return s.str(s.apiStore(f, "/v1/transaction-links", body), "id"), journals
}

func (s *TransactionLinksSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		linkType, journals := s.newPair(shared)

		stored := s.requireJSON(s.runWith(shared,
			cliInput{stdin: s.jsonBody(linkBody(linkType, journals[0], journals[1]))}, "transaction-links", "store"))

		s.Equal("transaction_links", s.str(stored, "data", "type"))
		s.Equal(linkType, s.str(stored, "data", "attributes", "link_type_id"))
		s.Equal(journals[0], s.str(stored, "data", "attributes", "inward_id"))
		s.Equal(journals[1], s.str(stored, "data", "attributes", "outward_id"))
		s.Equal("e2e link", s.str(stored, "data", "attributes", "notes"))
		s.Contains(s.journalLinks(shared, journals[0]), s.str(stored, "data", "id"), "the link must exist")
	})

	s.Run("store rejects an unknown body field with exit code 2 and sends nothing", func() {
		linkType, journals := s.newPair(shared)
		body := linkBody(linkType, journals[0], journals[1])
		body["link_type"] = "Related"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "transaction-links", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: link_type")
		s.Empty(s.journalLinks(shared, journals[0]), "the own transaction must have no link")
	})

	s.Run("store rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		linkType, journals := s.newPair(shared)
		body := linkBody(linkType, journals[0], journals[1])
		body["inward_id"] = json.Number(journals[0])

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "transaction-links", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: inward_id: expected string, got number")
		s.Empty(s.journalLinks(shared, journals[0]), "the own transaction must have no link")
	})

	// The server sends the outward error first; the CLI prints the fields sorted.
	s.Run("a second link of the same transactions is rejected with one line per field, sorted", func() {
		linkType, journals := s.newPair(shared)
		body := s.jsonBody(linkBody(linkType, journals[0], journals[1]))
		s.apiStore(shared, "/v1/transaction-links", body)

		res := s.runWith(shared, cliInput{stdin: body}, "transaction-links", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: Already have a link between inward and outward\. `+
			`\(and 1 more error\)\n`+
			`  inward_id: Already have a link between inward and outward\.\n`+
			`  outward_id: Already have a link between inward and outward\.$`)
	})

	// The server sends two messages on outward_id; the CLI prints both in the server's order.
	s.Run("a link to an unknown transaction is rejected with both messages of the field in server order", func() {
		linkType, journals := s.newPair(shared)

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(linkBody(linkType, journals[0], unknownID))},
			"transaction-links", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The value of outward id is unknown\. `+
			`\(and 1 more error\)\n`+
			`  outward_id: The value of outward id is unknown\.\n`+
			`  outward_id: Invalid outward ID\.$`)
	})

	s.Run("a link of an unknown link type is rejected with the field message", func() {
		_, journals := s.newPair(shared)

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(linkBody(unknownID, journals[0], journals[1]))},
			"transaction-links", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The selected link type id is invalid\.\n`+
			`  link_type_id: The selected link type id is invalid\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		inwards := make([]string, 3)
		var stdin strings.Builder
		for i := range inwards {
			linkType, journals := s.newPair(shared)
			inwards[i] = journals[0]
			body := linkBody(linkType, journals[0], journals[1])
			if i == 1 {
				body["bogus"] = 1
			}
			stdin.WriteString(`{"body":` + s.jsonBody(body) + "}\n")
		}

		res := s.runWith(shared, cliInput{stdin: stdin.String()}, "transaction-links", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			stored := s.decodeJSON(lines[i].Body)
			s.Equal(inwards[i], s.str(stored, "data", "attributes", "inward_id"))
			s.Contains(s.journalLinks(shared, inwards[i]), s.str(stored, "data", "id"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		s.Empty(s.journalLinks(shared, inwards[1]), "the link of the invalid line must not exist")
	})
}

// TestWebInterface fixes what the server makes of the two sides of a link. The API description calls them inward and
// outward without saying which of the two texts of the link type belongs to which transaction.
func (s *TransactionLinksSuite) TestWebInterface() {
	shared := s.env.shared

	s.Run("the page of the inward transaction shows the outward text, and the other page the inward text", func() {
		groups, journals := s.transactionPair(shared, "2026-11-09")
		body := s.jsonBody(map[string]string{
			"link_type_name": "Refund", "inward_id": journals[0], "outward_id": journals[1],
		})

		s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transaction-links", "store"))

		s.Equal([]string{"(partially) refunds " + groups[1]}, s.shownLinks(shared, groups[0]))
		s.Equal([]string{"is (partially) refunded by " + groups[0]}, s.shownLinks(shared, groups[1]))
	})
}

func (s *TransactionLinksSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the transaction link by id", func() {
		id, journals := s.storeLink(shared)

		got := s.requireJSON(s.run(shared, "transaction-links", "get", id))

		s.Equal("transaction_links", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(journals[0], s.str(got, "data", "attributes", "inward_id"))
		s.Equal(journals[1], s.str(got, "data", "attributes", "outward_id"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "transaction-links", "get", unknownID))
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "transaction-links", "get"),
			"error: usage error: transaction-links get: missing argument <id>, see 'ff3 help transaction-links get'")
	})
}

func (s *TransactionLinksSuite) TestList() {
	shared := s.env.shared
	id, _ := s.storeLink(shared)

	s.Run("list contains the own transaction link", func() {
		s.Contains(s.ids(s.allPages(shared, "transaction-links", "list")), id)
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.storeLink(shared)
		}

		s.requireSecondPage(shared, "transaction-links")
	})

	s.Run("a limit that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "transaction-links", "list", "--limit", "ten"),
			`error: usage error: transaction-links list: --limit: invalid value "ten", expected integer`)
	})

	s.Run("list takes no positional argument", func() {
		s.requireUsage(s.run(shared, "transaction-links", "list", id),
			`error: usage error: transaction-links list: unexpected argument "`+id+`", `+
				`see 'ff3 help transaction-links list'`)
	})
}

func (s *TransactionLinksSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		id, _ := s.storeLink(shared)
		notes := "e2e notes " + randomSuffix()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"notes":"` + notes + `"}`},
			"transaction-links", "update", id))

		s.Equal(notes, s.str(updated, "data", "attributes", "notes"))
		s.Equal(notes, s.str(s.linkAttributes(shared, id), "notes"))
	})

	s.Run("update rejects an unknown body field with exit code 2 and sends nothing", func() {
		id, _ := s.storeLink(shared)

		res := s.runWith(shared, cliInput{stdin: `{"notes":"changed","comment":"x"}`}, "transaction-links", "update",
			id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: comment")
		s.Equal("e2e link", s.str(s.linkAttributes(shared, id), "notes"), "the link must be unchanged")
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		id, _ := s.storeLink(shared)
		got := s.requireJSON(s.run(shared, "transaction-links", "get", id))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		attributes["notes"] = "e2e notes " + randomSuffix()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "transaction-links", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+
			s.unknownFields(attributes, transactionLinkFields()))
		s.Equal("e2e link", s.str(s.linkAttributes(shared, id), "notes"), "the link must be unchanged")

		stripped := s.withoutNulls(attributes, transactionLinkFields())
		res = s.runWith(shared, cliInput{stdin: s.jsonBody(stripped)}, "transaction-links", "update", id)

		s.Equal(attributes["notes"], s.str(s.requireJSON(res), "data", "attributes", "notes"))
		s.Equal(attributes["notes"], s.str(s.linkAttributes(shared, id), "notes"))
	})

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"notes":"x"}`}, "transaction-links", "update", unknownID)

		s.requireNotFound(res)
	})
}

// TestInvalidIDs covers IDs that are no whole number. Firefly III cuts them to a number.
func (s *TransactionLinksSuite) TestInvalidIDs() {
	shared := s.env.shared

	for _, field := range []string{"link_type_id", "inward_id", "outward_id"} {
		s.Run("store refuses an invalid "+field+" and sends nothing", func() {
			linkType, journals := s.newPair(shared)
			body := linkBody(linkType, journals[0], journals[1])
			value := "+" + s.str(body, field)
			body[field] = value

			res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "transaction-links", "store")

			s.requireInvalidID(res, field, value)
			s.Empty(s.journalLinks(shared, journals[0]), "the own transaction must have no link")
			s.Empty(s.journalLinks(shared, journals[1]), "the own transaction must have no link")
		})
	}

	s.Run("update refuses an invalid link type and changes nothing", func() {
		id, _ := s.storeLink(shared)
		before := s.linkAttributes(shared, id)
		value := " " + s.storeLinkType(shared)

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]any{"link_type_id": value})},
			"transaction-links", "update", id)

		s.requireInvalidID(res, "link_type_id", value)
		s.Equal(before, s.linkAttributes(shared, id), "the link must be unchanged")
	})
}

func (s *TransactionLinksSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own transaction link and prints nothing", func() {
		id, journals := s.storeLink(shared)

		res := s.run(shared, "transaction-links", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.linkAttributes(shared, id), "the link must be deleted")
		s.NotContains(s.journalLinks(shared, journals[0]), id)
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "transaction-links", "delete", unknownID))
	})
}

func (s *TransactionLinksSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help transaction-links lists the verbs of the group", func() {
		res := s.run(shared, "help", "transaction-links")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{"delete", "get", "list", "store", "update"} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("help transaction-links store lists the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "transaction-links", "store"), operationHelp{
			usage: "Usage: ff3 [global flags] transaction-links store [flags] [input...]",
			flags: []helpFlag{batchFlag()},
			body:  transactionLinkFields(),
		})
	})

	s.Run("help transaction-links update lists the path argument and the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "transaction-links", "update"), operationHelp{
			usage: "Usage: ff3 [global flags] transaction-links update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body:  transactionLinkFields(),
		})
	})

	s.Run("help transaction-links list lists the paging flags", func() {
		s.requireOperationHelp(s.run(shared, "help", "transaction-links", "list"), operationHelp{
			usage: "Usage: ff3 [global flags] transaction-links list [flags]",
			flags: []helpFlag{{entry: "--limit integer"}, {entry: "--page integer"}, batchFlag()},
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "transaction-links", "frob"),
			`error: usage error: unknown command "transaction-links frob", see 'ff3 help transaction-links'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "transaction-links"),
			"error: usage error: no command given, see 'ff3 help transaction-links'")
	})
}
