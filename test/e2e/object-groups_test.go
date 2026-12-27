//go:build e2e

package e2e_test

import (
	"encoding/json"
	"strings"
)

// objectGroupUpdateFields returns the body fields of `object-groups update`, the properties of ObjectGroupUpdate in
// the spec, sorted by name as the operation help prints them.
func objectGroupUpdateFields() []string {
	return []string{"order", "title"}
}

// ObjectGroupsSuite covers the object-groups group. There is no store: an object group comes from the
// object_group_title of a bill or a piggy bank that the test stores through the API, and is found by its unique
// title in the list (docs/development.md, "Writing end-to-end tests"). Object groups belong to the owner, whom all
// suites share, so every test works only on groups it created itself. Its bills are due in 2032, a year no other group
// uses.
type ObjectGroupsSuite struct {
	groupSuite
}

// newObjectGroupTitle returns a unique object group title.
func newObjectGroupTitle() string {
	return "e2e object group " + randomSuffix()
}

// objectGroup returns the attributes of the object group id on f, read through the API, or nil if it does not
// exist.
func (s *ObjectGroupsSuite) objectGroup(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/object-groups/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// objectGroupByTitle returns the id of the object group titled title on f, found in the list read through the API.
func (s *ObjectGroupsSuite) objectGroupByTitle(f *firefly, title string) string {
	s.T().Helper()

	for _, group := range s.apiAll(f, "/v1/object-groups", nil) {
		if s.str(group, "attributes", "title") == title {
			return s.str(group, "id")
		}
	}
	s.Require().Failf("no object group", "no object group titled %q", title)

	return ""
}

// storeBillGroup stores a bill in a new object group on f through the API, not the CLI, and returns the id of the
// group, its title and the id of the bill.
func (s *ObjectGroupsSuite) storeBillGroup(f *firefly) (string, string, string) {
	s.T().Helper()

	title := newObjectGroupTitle()
	body := bill(newBillName(), "2032-01-05")
	body["object_group_title"] = title
	billID := s.str(s.apiStore(f, "/v1/bills", s.jsonBody(body)), "id")

	return s.objectGroupByTitle(f, title), title, billID
}

// storePiggyBankGroup stores a piggy bank on an own asset account in a new object group on f through the API, not the
// CLI, and returns the id of the group and the id of the piggy bank. The body is that of [groupSuite.storePiggyBank].
func (s *ObjectGroupsSuite) storePiggyBankGroup(f *firefly) (string, string) {
	s.T().Helper()

	title := newObjectGroupTitle()
	body := s.jsonBody(map[string]any{
		"name":                      "e2e piggy bank " + randomSuffix(),
		"accounts":                  []any{map[string]string{"account_id": s.storeAccount(f), "current_amount": "0"}},
		"target_amount":             "100",
		"start_date":                "2026-01-01",
		"transaction_currency_code": seededPrimaryCurrency,
		"object_group_title":        title,
	})
	piggyBank := s.str(s.apiStore(f, "/v1/piggy-banks", body), "id")

	return s.objectGroupByTitle(f, title), piggyBank
}

func (s *ObjectGroupsSuite) TestList() {
	shared := s.env.shared
	id, title, _ := s.storeBillGroup(shared)

	s.Run("list contains the own object group", func() {
		var found any
		for _, group := range s.allPages(shared, "object-groups", "list") {
			if s.str(group, "id") == id {
				found = group
			}
		}
		s.Require().NotNil(found, "object group %s not in the list", id)
		s.Equal("object_groups", s.str(found, "type"))
		s.Equal(title, s.str(found, "attributes", "title"))
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.storeBillGroup(shared)
		}

		s.requireSecondPage(shared, "object-groups")
	})

	s.Run("a page that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "object-groups", "list", "--page", "abc"),
			`error: usage error: object-groups list: --page: invalid value "abc", expected integer`)
	})

	s.Run("list takes no positional argument", func() {
		s.requireUsage(s.run(shared, "object-groups", "list", "x"),
			`error: usage error: object-groups list: unexpected argument "x", see 'ff3 help object-groups list'`)
	})
}

func (s *ObjectGroupsSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the object group by id", func() {
		id, title, _ := s.storeBillGroup(shared)

		got := s.requireJSON(s.run(shared, "object-groups", "get", id))

		s.Equal("object_groups", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(title, s.str(got, "data", "attributes", "title"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "object-groups", "get", unknownID))
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "object-groups", "get"),
			"error: usage error: object-groups get: missing argument <id>, see 'ff3 help object-groups get'")
	})
}

func (s *ObjectGroupsSuite) TestListBill() {
	shared := s.env.shared

	s.Run("list-bill contains the bill of the own object group", func() {
		id, _, billID := s.storeBillGroup(shared)

		bills := s.allPages(shared, "object-groups", "list-bill", id)

		s.Contains(s.ids(bills), billID)
		for _, item := range bills {
			s.Equal("bills", s.str(item, "type"))
		}
	})

	s.Run("list-bill passes the paging flags", func() {
		id, _, _ := s.storeBillGroup(shared)

		list := s.requireJSON(s.run(shared, "object-groups", "list-bill", "--page", "2", "--limit", "1", id))

		s.Empty(s.items(list, "data"), "the only object is on page 1")
		s.Equal(json.Number("1"), s.field(list, "meta", "pagination", "per_page"))
		s.Equal(json.Number("2"), s.field(list, "meta", "pagination", "current_page"))
	})

	s.Run("list-bill of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "object-groups", "list-bill", unknownID))
	})
}

func (s *ObjectGroupsSuite) TestListPiggyBank() {
	shared := s.env.shared

	s.Run("list-piggy-bank contains the piggy bank of the own object group", func() {
		id, piggyBank := s.storePiggyBankGroup(shared)

		piggyBanks := s.allPages(shared, "object-groups", "list-piggy-bank", id)

		s.Contains(s.ids(piggyBanks), piggyBank)
		for _, item := range piggyBanks {
			s.Equal("piggy-banks", s.str(item, "type"))
		}
	})

	s.Run("list-piggy-bank passes the paging flags", func() {
		id, _ := s.storePiggyBankGroup(shared)

		list := s.requireJSON(s.run(shared, "object-groups", "list-piggy-bank", "--page", "2", "--limit", "1", id))

		s.Empty(s.items(list, "data"), "the only object is on page 1")
		s.Equal(json.Number("1"), s.field(list, "meta", "pagination", "per_page"))
		s.Equal(json.Number("2"), s.field(list, "meta", "pagination", "current_page"))
	})

	s.Run("list-piggy-bank of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "object-groups", "list-piggy-bank", unknownID))
	})
}

func (s *ObjectGroupsSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		id, _, _ := s.storeBillGroup(shared)
		title := newObjectGroupTitle()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"title":"` + title + `"}`},
			"object-groups", "update", id))

		s.Equal(title, s.str(updated, "data", "attributes", "title"))
		s.Equal(title, s.str(s.objectGroup(shared, id), "title"))
	})

	s.Run("update rejects an unknown body field with exit code 2 and sends nothing", func() {
		id, title, _ := s.storeBillGroup(shared)

		res := s.runWith(shared, cliInput{stdin: `{"title":"` + newObjectGroupTitle() + `","bogus":1}`},
			"object-groups", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: bogus")
		s.Equal(title, s.str(s.objectGroup(shared, id), "title"), "the object group must be unchanged")
	})

	s.Run("update rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		id, title, _ := s.storeBillGroup(shared)

		res := s.runWith(shared, cliInput{stdin: `{"title":"` + newObjectGroupTitle() + `","order":"1"}`},
			"object-groups", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: order: expected number, got string")
		s.Equal(title, s.str(s.objectGroup(shared, id), "title"), "the object group must be unchanged")
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		id, title, _ := s.storeBillGroup(shared)
		got := s.requireJSON(s.run(shared, "object-groups", "get", id))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		attributes["title"] = newObjectGroupTitle()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "object-groups", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+
			s.unknownFields(attributes, objectGroupUpdateFields()))
		s.Equal(title, s.str(s.objectGroup(shared, id), "title"), "the object group must be unchanged")

		stripped := s.withoutNulls(attributes, objectGroupUpdateFields())
		res = s.runWith(shared, cliInput{stdin: s.jsonBody(stripped)}, "object-groups", "update", id)

		s.Equal(attributes["title"], s.str(s.requireJSON(res), "data", "attributes", "title"))
		s.Equal(attributes["title"], s.str(s.objectGroup(shared, id), "title"))
	})

	s.Run("update to a taken title is rejected with the field message", func() {
		_, taken, _ := s.storeBillGroup(shared)
		id, _, _ := s.storeBillGroup(shared)

		res := s.runWith(shared, cliInput{stdin: `{"title":"` + taken + `"}`}, "object-groups", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The group name must be unique\n`+
			`  title: The group name must be unique$`)
	})

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"title":"` + newObjectGroupTitle() + `"}`}, "object-groups",
			"update", unknownID)

		s.requireNotFound(res)
	})

	s.Run("update --batch sends the valid lines and reports the invalid one", func() {
		ids, titles, newTitles := make([]string, 3), make([]string, 3), make([]string, 3)
		var stdin strings.Builder
		for i := range ids {
			ids[i], titles[i], _ = s.storeBillGroup(shared)
			newTitles[i] = newObjectGroupTitle()
			body := map[string]any{"title": newTitles[i]}
			if i == 1 {
				body["bogus"] = 1
			}
			stdin.WriteString(s.jsonBody(map[string]any{"path": map[string]string{"id": ids[i]}, "body": body}) + "\n")
		}

		res := s.runWith(shared, cliInput{stdin: stdin.String()}, "object-groups", "update", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(newTitles[i], s.str(s.decodeJSON(lines[i].Body), "data", "attributes", "title"))
			s.Equal(newTitles[i], s.str(s.objectGroup(shared, ids[i]), "title"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		s.Equal(titles[1], s.str(s.objectGroup(shared, ids[1]), "title"), "the invalid line must not be sent")
	})
}

func (s *ObjectGroupsSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own object group, keeps its bill and prints nothing", func() {
		id, _, billID := s.storeBillGroup(shared)

		res := s.run(shared, "object-groups", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.objectGroup(shared, id), "the object group must be deleted")
		remaining := s.apiData(shared, "/v1/bills/"+billID)
		s.Require().NotNil(remaining, "the bill must remain")
		s.Nil(s.field(remaining, "attributes", "object_group_id"), "the bill must have no object group")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "object-groups", "delete", unknownID))
	})
}

func (s *ObjectGroupsSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help object-groups lists the verbs of the group", func() {
		res := s.run(shared, "help", "object-groups")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{"delete", "get", "list", "list-bill", "list-piggy-bank", "update"} {
			s.Contains(res.stdout, verb)
		}
	})

	updateHelp := operationHelp{
		usage: "Usage: ff3 [global flags] object-groups update [flags] <id> [input...]",
		args:  []string{"<id>"},
		flags: []helpFlag{batchFlag()},
		body:  objectGroupUpdateFields(),
	}

	s.Run("help object-groups update lists the path argument, the flags and the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "object-groups", "update"), updateHelp)
	})

	s.Run("object-groups update -h prints the same help", func() {
		s.requireOperationHelp(s.run(shared, "object-groups", "update", "-h"), updateHelp)
	})

	s.Run("help object-groups list-bill lists the path argument and the paging flags", func() {
		s.requireOperationHelp(s.run(shared, "help", "object-groups", "list-bill"), operationHelp{
			usage: "Usage: ff3 [global flags] object-groups list-bill [flags] <id>",
			args:  []string{"<id>"},
			flags: []helpFlag{{entry: "--limit integer"}, {entry: "--page integer"}, batchFlag()},
		})
	})

	s.Run("help object-groups delete lists the path argument and the flags", func() {
		s.requireOperationHelp(s.run(shared, "help", "object-groups", "delete"), operationHelp{
			usage:   "Usage: ff3 [global flags] object-groups delete [flags] <id>",
			args:    []string{"<id>"},
			flags:   []helpFlag{batchFlag()},
			changes: true,
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "object-groups", "frob"),
			`error: usage error: unknown command "object-groups frob", see 'ff3 help object-groups'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "object-groups"),
			"error: usage error: no command given, see 'ff3 help object-groups'")
	})

	s.Run("a flag after the id is an unexpected argument with a hint at the order", func() {
		id, _, _ := s.storeBillGroup(shared)

		s.requireUsage(s.run(shared, "object-groups", "list-bill", id, "--limit", "1"),
			`error: usage error: object-groups list-bill: unexpected argument "--limit"; flags go before arguments, `+
				`see 'ff3 help object-groups list-bill'`)
	})
}
