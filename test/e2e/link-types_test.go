//go:build e2e

package e2e_test

import (
	"strings"
)

// linkTypeUpdateFields returns the body fields of `link-types update`, the properties of LinkTypeUpdate in the spec,
// sorted by name as the operation help prints them.
func linkTypeUpdateFields() []string {
	return []string{"inward", "name", "outward"}
}

// LinkTypesSuite covers the link-types group. Link types are shared by all users of an instance and the seeded ones
// are not editable, so `link-types update` and `delete` work only on a link type the test created itself
// (docs/development.md, "Writing end-to-end tests"), and lists are only searched for the test's own link types. The
// linked transactions are booked in October 2026 on the test's own accounts.
type LinkTypesSuite struct {
	groupSuite
}

// linkTypeAttributes returns the attributes of the link type id on f, read through the API, or nil if it does not
// exist.
func (s *LinkTypesSuite) linkTypeAttributes(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/link-types/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// linkTypeNames returns the names of all link types on f, read through the API.
func (s *LinkTypesSuite) linkTypeNames(f *firefly) []string {
	s.T().Helper()

	linkTypes := s.apiAll(f, "/v1/link-types", nil)
	names := make([]string, 0, len(linkTypes))
	for _, item := range linkTypes {
		names = append(names, s.str(item, "attributes", "name"))
	}

	return names
}

// link connects the journals inward and outward with the link type id on f through the API, not the CLI.
func (s *LinkTypesSuite) link(f *firefly, id, inward, outward string) {
	s.T().Helper()

	s.apiStore(f, "/v1/transaction-links", s.jsonBody(map[string]string{
		"link_type_id": id, "inward_id": inward, "outward_id": outward,
	}))
}

func (s *LinkTypesSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		name := newLinkTypeName()

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: linkType(name)}, "link-types", "store"))

		s.Equal("link_types", s.str(stored, "data", "type"))
		s.Equal(name, s.str(stored, "data", "attributes", "name"))
		s.Equal(name+" inward", s.str(stored, "data", "attributes", "inward"))
		s.Equal(name+" outward", s.str(stored, "data", "attributes", "outward"))
		s.Equal(true, s.field(stored, "data", "attributes", "editable"))
		s.Equal(name, s.str(s.linkTypeAttributes(shared, s.str(stored, "data", "id")), "name"),
			"the link type must exist")
	})

	s.Run("store rejects an unknown body field with exit code 2 and sends nothing", func() {
		name := newLinkTypeName()

		res := s.runWith(shared, cliInput{stdin: strings.Replace(linkType(name), "{", `{"bogus":1,`, 1)},
			"link-types", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: bogus")
		s.NotContains(s.linkTypeNames(shared), name, "the link type must not exist")
	})

	s.Run("store rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		name := newLinkTypeName()

		res := s.runWith(shared, cliInput{stdin: strings.Replace(linkType(name), "{", `{"editable":"yes",`, 1)},
			"link-types", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: editable: expected boolean, got string")
		s.NotContains(s.linkTypeNames(shared), name, "the link type must not exist")
	})

	// The server sends the outward error first; the CLI prints the fields sorted.
	s.Run("a link type without inward and outward is rejected with one line per field, sorted", func() {
		res := s.runWith(shared, cliInput{stdin: `{"name":"` + newLinkTypeName() + `"}`}, "link-types", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The outward field is required\. `+
			`\(and 1 more error\)\n`+
			`  inward: The inward field is required\.\n`+
			`  outward: The outward field is required\.$`)
	})

	s.Run("a taken name is rejected with the field message", func() {
		taken := s.str(s.linkTypeAttributes(shared, s.storeLinkType(shared)), "name")

		free := newLinkTypeName()
		body := `{"name":"` + taken + `","inward":"` + free + ` inward","outward":"` + free + ` outward"}`

		res := s.runWith(shared, cliInput{stdin: body}, "link-types", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The name has already been taken\.\n`+
			`  name: The name has already been taken\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		names := []string{newLinkTypeName(), newLinkTypeName(), newLinkTypeName()}
		invalid := strings.Replace(linkType(names[1]), "{", `{"bogus":1,`, 1)
		stdin := `{"body":` + linkType(names[0]) + "}\n" + `{"body":` + invalid + "}\n" +
			`{"body":` + linkType(names[2]) + "}\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "link-types", "store", "--batch")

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
		stored := s.linkTypeNames(shared)
		s.Contains(stored, names[0])
		s.NotContains(stored, names[1], "the link type of the invalid line must not exist")
		s.Contains(stored, names[2])
	})
}

func (s *LinkTypesSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the link type by id", func() {
		id := s.storeLinkType(shared)

		got := s.requireJSON(s.run(shared, "link-types", "get", id))

		s.Equal("link_types", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(s.str(s.linkTypeAttributes(shared, id), "name"), s.str(got, "data", "attributes", "name"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "link-types", "get", unknownID))
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "link-types", "get"),
			"error: usage error: link-types get: missing argument <id>, see 'ff3 help link-types get'")
	})
}

func (s *LinkTypesSuite) TestList() {
	shared := s.env.shared
	id := s.storeLinkType(shared)

	s.Run("list contains the own link type", func() {
		s.Contains(s.ids(s.allPages(shared, "link-types", "list")), id)
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.storeLinkType(shared)
		}

		s.requireSecondPage(shared, "link-types")
	})

	s.Run("a page that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "link-types", "list", "--page", "x"),
			`error: usage error: link-types list: --page: invalid value "x", expected integer`)
	})
}

// TestListTransaction expects an error of the server: 6.7.23 filters this list by the link type only if the link type
// links transactions. Without any, it returns all transactions of the user.
func (s *LinkTypesSuite) TestListTransaction() {
	shared := s.env.shared
	id := s.storeLinkType(shared)
	groups, journals := s.transactionPair(shared, "2026-10-07")
	s.link(shared, id, journals[0], journals[1])

	s.Run("list-transaction lists exactly the two transactions that the own link type links", func() {
		s.ElementsMatch(groups, s.ids(s.allPages(shared, "link-types", "list-transaction", id)))
	})

	s.Run("list-transaction of a link type without links lists all transactions", func() {
		unused := s.storeLinkType(shared)

		all := s.ids(s.allPages(shared, "transactions", "list"))

		s.Subset(all, groups)
		s.ElementsMatch(all, s.ids(s.allPages(shared, "link-types", "list-transaction", unused)))
	})

	s.Run("list-transaction filters by date range and type", func() {
		in := s.allPages(shared, "link-types", "list-transaction",
			"--start", "2026-10-01", "--end", "2026-10-31", "--type", "withdrawal", id)
		s.Subset(s.ids(in), groups)

		out := s.allPages(shared, "link-types", "list-transaction", "--start", "2026-11-01", "--end", "2026-11-30", id)
		s.NotContains(s.ids(out), groups[0])

		deposits := s.allPages(shared, "link-types", "list-transaction", "--type", "deposit", id)
		s.NotContains(s.ids(deposits), groups[0])
	})

	s.Run("a type outside the enum is a usage error that lists every value in spec order", func() {
		s.requireUsage(s.run(shared, "link-types", "list-transaction", "--type", "bogus", id),
			`error: usage error: link-types list-transaction: --type: invalid value "bogus", expected one of `+
				transactionTypeFilter)
	})

	s.Run("list-transaction of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "link-types", "list-transaction", unknownID))
	})
}

func (s *LinkTypesSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update of the own link type takes the JSON body from stdin and the change is visible", func() {
		id := s.storeLinkType(shared)
		name := newLinkTypeName()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"name":"` + name + `"}`}, "link-types", "update",
			id))

		s.Equal(name, s.str(updated, "data", "attributes", "name"))
		s.Equal(name, s.str(s.linkTypeAttributes(shared, id), "name"))
	})

	s.Run("update rejects an unknown body field with exit code 2 and sends nothing", func() {
		id := s.storeLinkType(shared)
		name := s.str(s.linkTypeAttributes(shared, id), "name")

		res := s.runWith(shared, cliInput{stdin: `{"name":"` + newLinkTypeName() + `","editable":false}`},
			"link-types", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: editable")
		s.Equal(name, s.str(s.linkTypeAttributes(shared, id), "name"), "the link type must be unchanged")
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		id := s.storeLinkType(shared)
		got := s.requireJSON(s.run(shared, "link-types", "get", id))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		name := s.str(attributes, "name")
		attributes["name"] = newLinkTypeName()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "link-types", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+
			s.unknownFields(attributes, linkTypeUpdateFields()))
		s.Equal(name, s.str(s.linkTypeAttributes(shared, id), "name"), "the link type must be unchanged")

		stripped := s.withoutNulls(attributes, linkTypeUpdateFields())
		res = s.runWith(shared, cliInput{stdin: s.jsonBody(stripped)}, "link-types", "update", id)

		s.Equal(attributes["name"], s.str(s.requireJSON(res), "data", "attributes", "name"))
		s.Equal(attributes["name"], s.str(s.linkTypeAttributes(shared, id), "name"))
	})

	s.Run("update of the own link type to a taken name is rejected with the field message", func() {
		taken := s.str(s.linkTypeAttributes(shared, s.storeLinkType(shared)), "name")
		id := s.storeLinkType(shared)

		res := s.runWith(shared, cliInput{stdin: `{"name":"` + taken + `"}`}, "link-types", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The name has already been taken\.\n`+
			`  name: The name has already been taken\.$`)
	})

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"name":"` + newLinkTypeName() + `"}`}, "link-types", "update",
			unknownID)

		s.requireNotFound(res)
	})
}

func (s *LinkTypesSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own link type and prints nothing", func() {
		id := s.storeLinkType(shared)

		res := s.run(shared, "link-types", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.linkTypeAttributes(shared, id), "the link type must be deleted")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "link-types", "delete", unknownID))
	})

	s.Run("delete --batch takes the ids from the path of each envelope and reports each result", func() {
		first, second := s.storeLinkType(shared), s.storeLinkType(shared)
		stdin := `{"path":{"id":"` + first + `"}}` + "\n" + `{"path":{"id":"` + unknownID + `"}}` + "\n" +
			`{"path":{"id":"` + second + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "link-types", "delete", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("empty", lines[i].Kind)
		}
		s.Equal("failed", lines[1].Result)
		s.Equal("not-found", lines[1].Kind)
		s.Equal("Resource not found", lines[1].Error)
		s.Nil(s.linkTypeAttributes(shared, first), "the first link type must be deleted")
		s.Nil(s.linkTypeAttributes(shared, second), "the second link type must be deleted")
	})
}

func (s *LinkTypesSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help link-types lists the verbs of the group", func() {
		res := s.run(shared, "help", "link-types")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{"delete", "get", "list", "list-transaction", "store", "update"} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("help link-types store lists the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "link-types", "store"), operationHelp{
			usage: "Usage: ff3 [global flags] link-types store [flags] [input...]",
			flags: []helpFlag{batchFlag()},
			body:  []string{"editable", "inward", "name", "outward"},
		})
	})

	s.Run("help link-types update lists the path argument and the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "link-types", "update"), operationHelp{
			usage: "Usage: ff3 [global flags] link-types update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body:  linkTypeUpdateFields(),
		})
	})

	s.Run("help link-types list-transaction lists the flags with the values of the type enum", func() {
		s.requireOperationHelp(s.run(shared, "help", "link-types", "list-transaction"), operationHelp{
			usage: "Usage: ff3 [global flags] link-types list-transaction [flags] <id>",
			args:  []string{"<id>"},
			flags: []helpFlag{
				{entry: "--limit integer"},
				{entry: "--page integer"},
				{entry: "--start string"},
				{entry: "--end string"},
				{entry: "--type string", oneOf: transactionTypeFilter},
				batchFlag(),
			},
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "link-types", "frob"),
			`error: usage error: unknown command "link-types frob", see 'ff3 help link-types'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "link-types"),
			"error: usage error: no command given, see 'ff3 help link-types'")
	})
}
