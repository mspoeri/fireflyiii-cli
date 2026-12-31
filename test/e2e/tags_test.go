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
func (s *groupSuite) storeTag(f *firefly, name string) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/tags", s.jsonBody(map[string]string{"tag": name})), "id")
}

// storeLocatedTag does the same as storeTag for a tag with a location.
func (s *groupSuite) storeLocatedTag(f *firefly, name string) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/tags", s.jsonBody(map[string]any{
		"tag": name, "latitude": 51.5, "longitude": 5.25, "zoom_level": 6,
	})), "id")
}

// tag returns the attributes of the tag id on f, read through the API, or nil if it does not exist.
func (s *groupSuite) tag(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/tags/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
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

	// Every character here changes the request path or its query unless the CLI escapes it. A name with a slash is
	// left out: 6.7.25 does not find it by name, however it is escaped, only by id.
	s.Run("get escapes a name with reserved characters", func() {
		name := newTagName() + " a?b#c %2F&+=ü"
		id := s.storeTag(shared, name)

		got := s.requireJSON(s.run(shared, "tags", "get", name))

		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(name, s.str(got, "data", "attributes", "tag"))
	})

	s.Run("get refuses a number that is the name of a tag and the ID of another one", func() {
		name := newTagName()
		id := s.storeTag(shared, name)
		named := s.storeTag(shared, id)

		res := s.run(shared, "tags", "get", id)

		s.requireFailure(res, 1, `(?m)^error: invalid request: tags get: <tag>: .*\b`+named+`\b.*`+name)
		got := s.requireJSON(s.run(shared, "tags", "get", "0"+id))
		s.Equal(name, s.str(got, "data", "attributes", "tag"), "a zero in front makes it an ID")
	})

	s.Run("get finds a name that starts with a number", func() {
		id := s.storeTag(shared, newTagName())
		// No tag has an ID as high as the first one.
		for _, name := range []string{"1999" + id, "+" + id, id + " weeks"} {
			named := s.storeTag(shared, name)

			s.Equal(named, s.str(s.requireJSON(s.run(shared, "tags", "get", name)), "data", "id"), name)
		}
	})

	s.Run("get does not take a text for the ID at its start", func() {
		name := newTagName()
		id := s.storeTag(shared, name)

		for _, text := range []string{id + " weeks", "+" + id, "\t" + id} {
			res := s.run(shared, "tags", "get", text)

			s.requireFailure(res, 1, `(?m)^error: invalid request: tags get: <tag>: .*`+name)
		}
	})

	s.Run("get of an unknown name is not found", func() {
		s.requireNotFound(s.run(shared, "tags", "get", newTagName()))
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

	s.Run("update of a get response needs stripping to the update schema", func() {
		s.requireStripped(shared, "tags", s.storeTag(shared, newTagName()), "tag", newTagName(), tagFields())
	})

	s.Run("update without the location of the tag is refused and changes nothing", func() {
		id := s.storeLocatedTag(shared, newTagName())
		before := s.tag(shared, id)

		res := s.runWith(shared, cliInput{stdin: `{"description":"e2e"}`}, "tags", "update", id)

		s.requireFailure(res, 1, `(?m)^error: invalid request: tags update: .*\blatitude\b`)
		s.Equal(before, s.tag(shared, id))
	})

	s.Run("update with the location keeps it, and with null removes it", func() {
		id := s.storeLocatedTag(shared, newTagName())
		got := s.requireJSON(s.run(shared, "tags", "get", id))

		s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(
			s.withoutNulls(s.field(got, "data", "attributes"), tagFields()))}, "tags", "update", id))
		s.Equal(json.Number("51.5"), s.field(s.tag(shared, id), "latitude"))

		s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(location(nil, nil, nil))}, "tags", "update", id))
		s.Nil(s.field(s.tag(shared, id), "latitude"))
	})

	s.Run("update to a taken name is rejected with the field message", func() {
		taken := newTagName()
		s.storeTag(shared, taken)
		id := s.storeTag(shared, newTagName())

		res := s.runWith(shared, cliInput{stdin: `{"tag":"` + taken + `"}`}, "tags", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This name is already in use\.\n`+
			`  tag: This name is already in use\.$`)
	})

	// ff3 checks the form of a date only in flags and arguments, not in a body. The server sends two messages on date; the
	// CLI prints both in its order.
	s.Run("a date the server cannot read is rejected with both messages of the field", func() {
		id := s.storeTag(shared, newTagName())

		res := s.runWith(shared, cliInput{stdin: `{"date":"bogus"}`}, "tags", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The date is not a valid date\. `+
			`\(and 1 more error\)\n`+
			`  date: The date is not a valid date\.\n`+
			`  date: The date must be a date after 1970-01-02\.$`)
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

	s.Run("delete does not take a text for the ID at its start", func() {
		id := s.storeTag(shared, newTagName())

		res := s.run(shared, "tags", "delete", id+" weeks")

		s.requireFailure(res, 1, `(?m)^error: invalid request: tags delete: <tag>: `)
		s.NotNil(s.tag(shared, id), "the tag must stay")
	})

	s.Run("delete removes the own tag by name and prints nothing", func() {
		name := newTagName()
		id := s.storeTag(shared, name)

		res := s.run(shared, "tags", "delete", name)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.tag(shared, id), "the tag must be deleted")
	})
}
