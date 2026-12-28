//go:build e2e

package e2e_test

import "encoding/json"

// tagFields returns the body fields of `tags store` and `tags update`, the properties of TagModelStore and
// TagModelUpdate in the spec, sorted by name as the operation help prints them.
func tagFields() []string {
	return []string{"date", "description", "latitude", "longitude", "tag", "zoom_level"}
}

// TagsSuite covers the tags group. Tags belong to the owner, whom all suites share, so every test works on tags it
// created itself with a unique name. The path argument is the name or the id of a tag. The tagged transactions are
// booked in September 2026 on the test's own accounts.
type TagsSuite struct {
	groupSuite
}

// newTagName returns a unique tag name with a space, as tags often have one.
func newTagName() string {
	return "e2e tag " + randomSuffix()
}

// storeTag creates a tag named name on f through the API, not the CLI, and returns its id.
func (s *TagsSuite) storeTag(f *firefly, name string) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/tags", s.jsonBody(map[string]string{"tag": name})), "id")
}

// tag returns the attributes of the tag id on f, read through the API, or nil if it does not exist.
func (s *TagsSuite) tag(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/tags/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// tagNames returns the names of all tags on f, read through the API.
func (s *TagsSuite) tagNames(f *firefly) []string {
	s.T().Helper()

	tags := s.apiAll(f, "/v1/tags", nil)
	names := make([]string, 0, len(tags))
	for _, tag := range tags {
		names = append(names, s.str(tag, "attributes", "tag"))
	}

	return names
}

// storeTagged books a withdrawal on date with the tag named name on an own asset account of f through the API and
// returns the transaction group id.
func (s *TagsSuite) storeTagged(f *firefly, name, date string) string {
	s.T().Helper()

	body := withdrawal(s.storeAccount(f), "e2e tagged "+randomSuffix(), date, "1")
	group, _ := s.storeTransaction(f, s.withSplit(body, map[string]any{"tags": []string{name}}))

	return group
}

func (s *TagsSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		name := newTagName()

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]any{
			"tag": name, "description": "e2e", "date": "2026-09-01", "latitude": 51.5, "longitude": 5.25, "zoom_level": 6,
		})}, "tags", "store"))

		s.Equal("tags", s.str(stored, "data", "type"))
		s.Equal(name, s.str(stored, "data", "attributes", "tag"))
		s.Equal("e2e", s.str(stored, "data", "attributes", "description"))
		s.Equal("2026-09-01", s.str(stored, "data", "attributes", "date"))
		s.Equal(json.Number("51.5"), s.field(stored, "data", "attributes", "latitude"))
		s.Equal(json.Number("5.25"), s.field(stored, "data", "attributes", "longitude"))
		s.Equal(json.Number("6"), s.field(stored, "data", "attributes", "zoom_level"))
		s.Equal(name, s.str(s.tag(shared, s.str(stored, "data", "id")), "tag"), "the tag must exist")
	})

	s.Run("store takes JSON bodies from files, one request per file in input order", func() {
		names := []string{newTagName(), newTagName()}
		in := cliInput{files: map[string]string{
			"first.json": s.jsonBody(map[string]string{"tag": names[0]}),
			"last.json":  s.jsonBody(map[string]string{"tag": names[1]}),
		}}

		stored := s.requireJSONStream(s.runWith(shared, in, "tags", "store", inputPath("first.json"),
			inputPath("last.json")))

		s.Require().Len(stored, 2)
		for i, name := range names {
			s.Equal(name, s.str(stored[i], "data", "attributes", "tag"))
			s.Equal(name, s.str(s.tag(shared, s.str(stored[i], "data", "id")), "tag"), "the tag must exist")
		}
	})

	s.Run("store rejects an unknown body field with exit code 2 and sends nothing", func() {
		name := newTagName()

		res := s.runWith(shared, cliInput{stdin: `{"tag":"` + name + `","name":"x"}`}, "tags", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: name")
		s.NotContains(s.tagNames(shared), name, "the tag must not exist")
	})

	s.Run("store rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		name := newTagName()

		res := s.runWith(shared, cliInput{stdin: `{"tag":"` + name + `","zoom_level":"6"}`}, "tags", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: zoom_level: expected number, got string")
		s.NotContains(s.tagNames(shared), name, "the tag must not exist")
	})

	s.Run("store without a JSON value on stdin is a usage error", func() {
		s.requireUsage(s.run(shared, "tags", "store"), "error: usage error: -: invalid request: no JSON value")
	})

	s.Run("a tag without a name is rejected with the field message", func() {
		res := s.runWith(shared, cliInput{stdin: `{"description":"e2e"}`}, "tags", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The tag field is required\.\n`+
			`  tag: The tag field is required\.$`)
	})

	s.Run("a taken name is rejected with the field message", func() {
		name := newTagName()
		s.storeTag(shared, name)

		res := s.runWith(shared, cliInput{stdin: `{"tag":"` + name + `"}`}, "tags", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This name is already in use\.\n`+
			`  tag: This name is already in use\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		names := []string{newTagName(), newTagName(), newTagName()}
		stdin := `{"body":{"tag":"` + names[0] + `"}}` + "\n" +
			`{"body":{"tag":"` + names[1] + `","bogus":1}}` + "\n" +
			`{"body":{"tag":"` + names[2] + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "tags", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(names[i], s.str(s.decodeJSON(lines[i].Body), "data", "attributes", "tag"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		stored := s.tagNames(shared)
		s.Contains(stored, names[0])
		s.NotContains(stored, names[1], "the tag of the invalid line must not exist")
		s.Contains(stored, names[2])
	})
}

func (s *TagsSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the tag by id", func() {
		name := newTagName()
		id := s.storeTag(shared, name)

		got := s.requireJSON(s.run(shared, "tags", "get", id))

		s.Equal("tags", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(name, s.str(got, "data", "attributes", "tag"))
	})

	s.Run("get prints the tag by name", func() {
		name := newTagName()
		id := s.storeTag(shared, name)

		got := s.requireJSON(s.run(shared, "tags", "get", name))

		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(name, s.str(got, "data", "attributes", "tag"))
	})

	s.Run("get takes a name that starts with a dash after --", func() {
		name := "-x" + newTagName()
		id := s.storeTag(shared, name)

		got := s.requireJSON(s.run(shared, "tags", "get", "--", name))

		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(name, s.str(got, "data", "attributes", "tag"))
	})

	// Every character here changes the request path or its query unless the CLI escapes it. A name with a slash is
	// left out: 6.7.23 does not find it by name, however it is escaped, only by id.
	s.Run("get escapes a name with reserved characters", func() {
		name := newTagName() + " a?b#c %2F&+=ü"
		id := s.storeTag(shared, name)

		got := s.requireJSON(s.run(shared, "tags", "get", name))

		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(name, s.str(got, "data", "attributes", "tag"))
	})

	s.Run("get prefers the tag whose name is the argument over the one whose id it is", func() {
		id := s.storeTag(shared, newTagName())
		named := s.storeTag(shared, id)

		got := s.requireJSON(s.run(shared, "tags", "get", id))

		s.Equal(named, s.str(got, "data", "id"))
		s.Equal(id, s.str(got, "data", "attributes", "tag"))
	})

	// The spec gives this single read the paging flags of a list; the server ignores them.
	s.Run("get takes the paging flags", func() {
		id := s.storeTag(shared, newTagName())

		got := s.requireJSON(s.run(shared, "tags", "get", "--limit", "1", "--page", "2", id))

		s.Equal(id, s.str(got, "data", "id"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "tags", "get", unknownID))
	})

	s.Run("get of an unknown name is not found", func() {
		s.requireNotFound(s.run(shared, "tags", "get", newTagName()))
	})

	s.Run("get without the tag is a usage error", func() {
		s.requireUsage(s.run(shared, "tags", "get"),
			"error: usage error: tags get: missing argument <tag>, see 'ff3 help tags get'")
	})

	// After --, a dash does not mark a flag, so the hint at the order of flags would be wrong.
	s.Run("get with two tags after -- is a usage error without the hint at the order", func() {
		s.requireUsage(s.run(shared, "tags", "get", "--", "-x", "-y"),
			`error: usage error: tags get: unexpected argument "-y", see 'ff3 help tags get'`)
	})

	s.Run("get with two tags is a usage error", func() {
		s.requireUsage(s.run(shared, "tags", "get", "a", "b"),
			`error: usage error: tags get: unexpected argument "b", see 'ff3 help tags get'`)
	})
}

func (s *TagsSuite) TestList() {
	shared := s.env.shared
	ids := []string{s.storeTag(shared, newTagName()), s.storeTag(shared, newTagName())}

	s.Run("list contains the own tags", func() {
		s.Subset(s.ids(s.allPages(shared, "tags", "list")), ids)
	})

	s.Run("list passes the paging flags", func() {
		list := s.requireJSON(s.run(shared, "tags", "list", "--page", "2", "--limit", "1"))

		s.Len(s.items(list, "data"), 1)
		s.Equal(json.Number("1"), s.field(list, "meta", "pagination", "per_page"))
		s.Equal(json.Number("2"), s.field(list, "meta", "pagination", "current_page"))
	})

	s.Run("a page that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "tags", "list", "--page", "x"),
			`error: usage error: tags list: --page: invalid value "x", expected integer`)
	})
}

func (s *TagsSuite) TestListAttachment() {
	shared := s.env.shared
	name := newTagName()
	id := s.storeTag(shared, name)
	attachments := []string{s.storeAttachment(shared, "Tag", id), s.storeAttachment(shared, "Tag", id)}
	other := s.storeAttachment(shared, "Tag", s.storeTag(shared, newTagName()))

	s.Run("list-attachment contains the attachments of the own tag, by id and by name", func() {
		for _, tag := range []string{id, name} {
			found := s.ids(s.allPages(shared, "tags", "list-attachment", tag))
			s.Subset(found, attachments, "attachments of %s", tag)
			s.NotContains(found, other, "attachments of %s", tag)
		}
	})

	s.Run("list-attachment pages by the paging flags", func() {
		s.requirePaged(attachments, func(page string) any {
			return s.requireJSON(s.run(shared, "tags", "list-attachment", "--limit", "1", "--page", page, id))
		})
	})

	s.Run("list-attachment of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "tags", "list-attachment", unknownID))
	})
}

func (s *TagsSuite) TestListTransaction() {
	shared := s.env.shared
	name := newTagName()
	id := s.storeTag(shared, name)
	groups := []string{s.storeTagged(shared, name, "2026-09-03"), s.storeTagged(shared, name, "2026-09-04")}
	otherName := newTagName()
	s.storeTag(shared, otherName)
	other := s.storeTagged(shared, otherName, "2026-09-03")

	s.Run("list-transaction contains the transactions of the own tag, by id and by name", func() {
		for _, tag := range []string{id, name} {
			found := s.ids(s.allPages(shared, "tags", "list-transaction", tag))
			s.Subset(found, groups, "transactions of %s", tag)
			s.NotContains(found, other, "transactions of %s", tag)
		}
	})

	s.Run("list-transaction pages by the paging flags", func() {
		s.requirePaged(groups, func(page string) any {
			return s.requireJSON(s.run(shared, "tags", "list-transaction", "--limit", "1", "--page", page, id))
		})
	})

	s.Run("list-transaction filters by date range and type", func() {
		in := s.ids(s.allPages(shared, "tags", "list-transaction",
			"--start", "2026-09-01", "--end", "2026-09-03", "--type", "withdrawal", id))
		s.Contains(in, groups[0])
		s.NotContains(in, groups[1], "a transaction after --end must not be listed")

		deposits := s.allPages(shared, "tags", "list-transaction", "--type", "deposit", id)
		s.NotContains(s.ids(deposits), groups[0])
	})

	s.Run("a type outside the enum is a usage error that lists every value in spec order", func() {
		s.requireUsage(s.run(shared, "tags", "list-transaction", "--type", "bogus", id),
			`error: usage error: tags list-transaction: --type: invalid value "bogus", expected one of `+
				transactionTypeFilter)
	})

	s.Run("list-transaction of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "tags", "list-transaction", unknownID))
	})
}

func (s *TagsSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update by id takes the JSON body from stdin and the change is visible", func() {
		id := s.storeTag(shared, newTagName())
		name := newTagName()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"tag":"` + name + `"}`}, "tags", "update", id))

		s.Equal(name, s.str(updated, "data", "attributes", "tag"))
		s.Equal(name, s.str(s.tag(shared, id), "tag"))
	})

	s.Run("update by name takes the JSON body from a file and keeps the name", func() {
		name := newTagName()
		id := s.storeTag(shared, name)
		in := cliInput{files: map[string]string{"tag.json": `{"description":"e2e changed"}`}}

		updated := s.requireJSON(s.runWith(shared, in, "tags", "update", name, inputPath("tag.json")))

		s.Equal(id, s.str(updated, "data", "id"))
		s.Equal("e2e changed", s.str(s.tag(shared, id), "description"))
		s.Equal(name, s.str(s.tag(shared, id), "tag"))
	})

	s.Run("update rejects an unknown body field with exit code 2 and sends nothing", func() {
		name := newTagName()
		id := s.storeTag(shared, name)

		res := s.runWith(shared, cliInput{stdin: `{"tag":"` + newTagName() + `","bogus":1}`}, "tags", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: bogus")
		s.Equal(name, s.str(s.tag(shared, id), "tag"), "the tag must be unchanged")
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		name := newTagName()
		id := s.storeTag(shared, name)
		got := s.requireJSON(s.run(shared, "tags", "get", id))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		attributes["tag"] = newTagName()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "tags", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+
			s.unknownFields(attributes, tagFields()))
		s.Equal(name, s.str(s.tag(shared, id), "tag"), "the tag must be unchanged")

		stripped := s.withoutNulls(attributes, tagFields())
		res = s.runWith(shared, cliInput{stdin: s.jsonBody(stripped)}, "tags", "update", id)

		s.Equal(attributes["tag"], s.str(s.requireJSON(res), "data", "attributes", "tag"))
		s.Equal(attributes["tag"], s.str(s.tag(shared, id), "tag"))
	})

	s.Run("update to a taken name is rejected with the field message", func() {
		taken := newTagName()
		s.storeTag(shared, taken)
		id := s.storeTag(shared, newTagName())

		res := s.runWith(shared, cliInput{stdin: `{"tag":"` + taken + `"}`}, "tags", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This name is already in use\.\n`+
			`  tag: This name is already in use\.$`)
	})

	// Dates are not checked locally. The server sends two messages on date; the CLI prints both in its order.
	s.Run("a date the server cannot read is rejected with both messages of the field", func() {
		id := s.storeTag(shared, newTagName())

		res := s.runWith(shared, cliInput{stdin: `{"date":"bogus"}`}, "tags", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The date is not a valid date\. `+
			`\(and 1 more error\)\n`+
			`  date: The date is not a valid date\.\n`+
			`  date: The date must be a date after 1970-01-02\.$`)
	})

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"tag":"` + newTagName() + `"}`}, "tags", "update", unknownID)

		s.requireNotFound(res)
	})
}

func (s *TagsSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own tag by id and prints nothing", func() {
		id := s.storeTag(shared, newTagName())

		res := s.run(shared, "tags", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.tag(shared, id), "the tag must be deleted")
	})

	s.Run("delete removes the own tag by name and prints nothing", func() {
		name := newTagName()
		id := s.storeTag(shared, name)

		res := s.run(shared, "tags", "delete", name)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.tag(shared, id), "the tag must be deleted")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "tags", "delete", unknownID))
	})

	s.Run("delete --batch takes the tags from the path of each envelope and reports each result", func() {
		name := newTagName()
		first, second := s.storeTag(shared, newTagName()), s.storeTag(shared, name)
		stdin := `{"path":{"tag":"` + first + `"}}` + "\n" + `{"path":{"tag":"` + unknownID + `"}}` + "\n" +
			`{"path":{"tag":"` + name + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "tags", "delete", "--batch")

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
		s.Nil(s.tag(shared, first), "the first tag must be deleted")
		s.Nil(s.tag(shared, second), "the second tag must be deleted")
	})
}

// TestUnreadableBatchPath covers path values that Go decodes with U+FFFD in place of what it cannot read: the line
// would delete the tag that really has this character in its name.
func (s *TagsSuite) TestUnreadableBatchPath() {
	shared := s.env.shared
	suffix := " " + newTagName()
	other, own := s.storeTag(shared, "K\ufffdche"+suffix), s.storeTag(shared, newTagName())
	stdin := "{\"path\":{\"tag\":\"K\xfcche" + suffix + "\"}}\n" +
		`{"path":{"tag":"K\ud800che` + suffix + `"}}` + "\n" +
		`{"path":{"tag":` + own + `}}` + "\n"

	res := s.runWith(shared, cliInput{stdin: stdin}, "tags", "delete", "--batch")

	s.Require().Equal(1, res.exitCode, res.stderr)
	lines := s.batch(res)
	s.Require().Len(lines, 3)
	s.Equal([]string{"invalid", "invalid", "ok"}, []string{lines[0].Result, lines[1].Result, lines[2].Result})
	s.Equal("invalid JSON: not valid UTF-8; save the input as UTF-8 without a byte order mark", lines[0].Error)
	s.Equal(`invalid JSON: unpaired surrogate \ud800`, lines[1].Error)
	s.NotNil(s.tag(shared, other), "the tag with the replacement character must not be deleted")
	s.Nil(s.tag(shared, own), "the tag of the valid line must be deleted")
}

func (s *TagsSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help tags lists the verbs of the group", func() {
		res := s.run(shared, "help", "tags")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{
			"delete", "get", "list", "list-attachment", "list-transaction", "store", "update",
		} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("help tags store lists the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "tags", "store"), operationHelp{
			usage: "Usage: ff3 [global flags] tags store [flags] [input...]",
			flags: []helpFlag{batchFlag()},
			body:  tagFields(),
		})
	})

	s.Run("tags update -h lists the path argument and the body fields", func() {
		s.requireOperationHelp(s.run(shared, "tags", "update", "-h"), operationHelp{
			usage: "Usage: ff3 [global flags] tags update [flags] <tag> [input...]",
			args:  []string{"<tag>"},
			flags: []helpFlag{batchFlag()},
			body:  tagFields(),
		})
	})

	s.Run("help tags delete lists the path argument", func() {
		s.requireOperationHelp(s.run(shared, "help", "tags", "delete"), operationHelp{
			usage: "Usage: ff3 [global flags] tags delete [flags] <tag>",
			args:  []string{"<tag>"},
			flags: []helpFlag{batchFlag()},
		})
	})

	s.Run("help tags list lists the paging flags", func() {
		s.requireOperationHelp(s.run(shared, "help", "tags", "list"), operationHelp{
			usage: "Usage: ff3 [global flags] tags list [flags]",
			flags: []helpFlag{{entry: "--limit integer"}, {entry: "--page integer"}, batchFlag()},
		})
	})

	for _, verb := range []string{"get", "list-attachment"} {
		s.Run("help tags "+verb+" lists the path argument and the paging flags", func() {
			s.requireOperationHelp(s.run(shared, "help", "tags", verb), operationHelp{
				usage: "Usage: ff3 [global flags] tags " + verb + " [flags] <tag>",
				args:  []string{"<tag>"},
				flags: []helpFlag{{entry: "--limit integer"}, {entry: "--page integer"}, batchFlag()},
			})
		})
	}

	s.Run("help tags list-transaction lists the flags with the values of the type enum", func() {
		s.requireOperationHelp(s.run(shared, "help", "tags", "list-transaction"), operationHelp{
			usage: "Usage: ff3 [global flags] tags list-transaction [flags] <tag>",
			args:  []string{"<tag>"},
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
		s.requireUsage(s.run(shared, "tags", "frob"),
			`error: usage error: unknown command "tags frob", see 'ff3 help tags'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "tags"), "error: usage error: no command given, see 'ff3 help tags'")
	})
}
