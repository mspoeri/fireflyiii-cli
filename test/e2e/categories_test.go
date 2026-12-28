//go:build e2e

package e2e_test

// categoryUpdateFields returns the body fields of `categories update`, the properties of CategoryUpdate in the spec.
func categoryUpdateFields() []string {
	return []string{"color", "name", "notes"}
}

// CategoriesSuite covers the categories group. Categories belong to the owner, whom all suites share, so every test
// works on categories it created itself with a unique name, and books only on its own asset accounts.
type CategoriesSuite struct {
	groupSuite
}

// newCategoryName returns a unique category name.
func newCategoryName() string {
	return "e2e category " + randomSuffix()
}

// storeCategory creates a category with a unique name on f through the API, not the CLI, and returns its id.
func (s *CategoriesSuite) storeCategory(f *firefly) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/categories", `{"name":"`+newCategoryName()+`"}`), "id")
}

// category returns the attributes of the category id on f, read through the API, or nil if it does not exist.
func (s *CategoriesSuite) category(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/categories/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// categoryNames returns the names of all categories on f, read through the API.
func (s *CategoriesSuite) categoryNames(f *firefly) []string {
	s.T().Helper()

	categories := s.apiAll(f, "/v1/categories", nil)
	names := make([]string, 0, len(categories))
	for _, category := range categories {
		names = append(names, s.str(category, "attributes", "name"))
	}

	return names
}

// storeCategorized books a withdrawal of amount on date in the category id on an own asset account of f through the
// API and returns the transaction group id.
func (s *CategoriesSuite) storeCategorized(f *firefly, id, date, amount string) string {
	s.T().Helper()

	body := withdrawal(s.storeAccount(f), "e2e categorized "+randomSuffix(), date, amount)
	split, ok := s.items(body, "transactions")[0].(map[string]any)
	s.Require().True(ok)
	split["category_id"] = id
	group, _ := s.storeTransaction(f, body)

	return group
}

func (s *CategoriesSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		name := newCategoryName()

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"name":"` + name + `","notes":"e2e"}`},
			"categories", "store"))

		s.Equal("categories", s.str(stored, "data", "type"))
		s.Equal(name, s.str(stored, "data", "attributes", "name"))
		s.Equal("e2e", s.str(stored, "data", "attributes", "notes"))
		s.NotNil(s.category(shared, s.str(stored, "data", "id")), "the category must exist")
	})

	s.Run("store rejects an unknown body field with exit code 2 and sends nothing", func() {
		name := newCategoryName()

		res := s.runWith(shared, cliInput{stdin: `{"name":"` + name + `","spent":[]}`}, "categories", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: spent")
		s.NotContains(s.categoryNames(shared), name, "the category must not exist")
	})

	s.Run("store rejects two JSON values in one input with exit code 2 and sends nothing", func() {
		first, second := newCategoryName(), newCategoryName()
		stdin := `{"name":"` + first + `"}` + "\n" + `{"name":"` + second + `"}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "categories", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: more than one JSON value")
		names := s.categoryNames(shared)
		s.NotContains(names, first, "the first category must not exist")
		s.NotContains(names, second, "the second category must not exist")
	})

	s.Run("a taken name is rejected with the field message", func() {
		name := newCategoryName()
		s.apiStore(shared, "/v1/categories", `{"name":"`+name+`"}`)

		res := s.runWith(shared, cliInput{stdin: `{"name":"` + name + `"}`}, "categories", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This name is already in use\.\n`+
			`  name: This name is already in use\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		names := []string{newCategoryName(), newCategoryName(), newCategoryName()}
		stdin := `{"body":{"name":"` + names[0] + `"}}` + "\n" +
			`{"body":{"name":"` + names[1] + `","bogus":1}}` + "\n" +
			`{"body":{"name":"` + names[2] + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "categories", "store", "--batch")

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
		stored := s.categoryNames(shared)
		s.Contains(stored, names[0])
		s.NotContains(stored, names[1], "the category of the invalid line must not exist")
		s.Contains(stored, names[2])
	})
}

func (s *CategoriesSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the category by id", func() {
		id := s.storeCategory(shared)

		got := s.requireJSON(s.run(shared, "categories", "get", id))

		s.Equal("categories", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(s.str(s.category(shared, id), "name"), s.str(got, "data", "attributes", "name"))
	})

	s.Run("get --start --end sums the spending of the own category in the range", func() {
		id := s.storeCategory(shared)
		s.storeCategorized(shared, id, "2026-07-03", "7.5")

		got := s.requireJSON(s.run(shared, "categories", "get", "--start", "2026-07-01", "--end", "2026-07-31", id))

		sums := map[string]string{}
		for _, spent := range s.items(got, "data", "attributes", "spent") {
			sums[s.str(spent, "currency_code")] = s.str(spent, "sum")
		}
		s.Require().Contains(sums, seededPrimaryCurrency, "spent: %v", sums)
		s.equalDecimal("-7.5", sums[seededPrimaryCurrency])
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "categories", "get", unknownID), 1, `(?m)^error: firefly api: not found: `)
	})
}

func (s *CategoriesSuite) TestList() {
	shared := s.env.shared

	s.Run("list contains the own category", func() {
		id := s.storeCategory(shared)

		s.Contains(s.ids(s.allPages(shared, "categories", "list")), id)
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.storeCategory(shared)
		}

		s.requireSecondPage(shared, "categories")
	})
}

func (s *CategoriesSuite) TestListAttachment() {
	shared := s.env.shared

	// The server accepts the attachable type Category, which the enum AttachableType of the spec lacks.
	s.Run("list-attachment contains the attachment of the own category", func() {
		id := s.storeCategory(shared)
		attachment := s.storeAttachment(shared, "Category", id)

		s.Contains(s.ids(s.allPages(shared, "categories", "list-attachment", id)), attachment)
	})

	s.Run("list-attachment of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "categories", "list-attachment", unknownID), 1,
			`(?m)^error: firefly api: not found: `)
	})
}

func (s *CategoriesSuite) TestListTransaction() {
	shared := s.env.shared
	id := s.storeCategory(shared)
	group := s.storeCategorized(shared, id, "2026-07-03", "1")

	s.Run("list-transaction contains the transaction of the own category", func() {
		s.Contains(s.ids(s.allPages(shared, "categories", "list-transaction", id)), group)
	})

	s.Run("list-transaction filters by date range and type", func() {
		in := s.allPages(shared, "categories", "list-transaction",
			"--start", "2026-07-01", "--end", "2026-07-31", "--type", "withdrawal", id)
		s.Contains(s.ids(in), group)

		out := s.allPages(shared, "categories", "list-transaction", "--start", "2026-08-01", "--end", "2026-08-31", id)
		s.NotContains(s.ids(out), group)

		deposits := s.allPages(shared, "categories", "list-transaction", "--type", "deposit", id)
		s.NotContains(s.ids(deposits), group)
	})

	s.Run("list-transaction of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "categories", "list-transaction", unknownID), 1,
			`(?m)^error: firefly api: not found: `)
	})
}

func (s *CategoriesSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		id := s.storeCategory(shared)
		name := newCategoryName()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"name":"` + name + `"}`}, "categories", "update", id))

		s.Equal(name, s.str(updated, "data", "attributes", "name"))
		s.Equal(name, s.str(s.category(shared, id), "name"))
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		id := s.storeCategory(shared)
		got := s.requireJSON(s.run(shared, "categories", "get", id))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		name := s.str(attributes, "name")
		attributes["name"] = newCategoryName()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "categories", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+
			s.unknownFields(attributes, categoryUpdateFields()))
		s.Equal(name, s.str(s.category(shared, id), "name"), "the category must be unchanged")

		stripped := map[string]any{}
		for _, field := range categoryUpdateFields() {
			stripped[field] = attributes[field]
		}
		res = s.runWith(shared, cliInput{stdin: s.jsonBody(withoutNullValues(stripped))}, "categories", "update", id)

		s.Equal(attributes["name"], s.str(s.requireJSON(res), "data", "attributes", "name"))
		s.Equal(attributes["name"], s.str(s.category(shared, id), "name"))
	})

	s.Run("help lists the path argument, the flags and the body fields that update accepts", func() {
		s.requireOperationHelp(s.run(shared, "help", "categories", "update"), operationHelp{
			usage: "Usage: ff3 [global flags] categories update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body:  []string{"color", "name", "notes"},
		})
	})

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"name":"` + newCategoryName() + `"}`}, "categories", "update",
			unknownID)

		s.requireFailure(res, 1, `(?m)^error: firefly api: not found: `)
	})
}

// TestUnreadableJSON covers JSON that Go accepts and the JSON decoder of PHP does not. 6.7.23 takes such a body as
// empty, so an update would report success and change nothing.
func (s *CategoriesSuite) TestUnreadableJSON() {
	shared := s.env.shared
	const (
		notUTF8  = "invalid JSON: not valid UTF-8; save the input as UTF-8 without a byte order mark"
		unpaired = `invalid JSON: unpaired surrogate \ud800`
	)
	bodies := map[string]struct{ body, message string }{
		"Latin-1 text":              {"{\"name\":\"K\xfcche\"}", notUTF8},
		"an unpaired surrogate":     {`{"name":"K\ud800che"}`, unpaired},
		"a Latin-1 key":             {"{\"n\xe4me\":\"Food\"}", notUTF8},
		"an unpaired surrogate key": {`{"\ud800":"Food"}`, unpaired},
	}

	for name, tc := range bodies {
		s.Run("update with "+name+" is a usage error and changes nothing", func() {
			id := s.storeCategory(shared)
			before := s.category(shared, id)

			res := s.runWith(shared, cliInput{stdin: tc.body}, "categories", "update", id)

			s.requireUsage(res, "error: usage error: -: invalid request: "+tc.message)
			s.Equal(before, s.category(shared, id), "the category must be unchanged")
		})
	}

	s.Run("update --batch reports the unreadable lines as invalid, sends the others and exits with 1", func() {
		first, second, third := s.storeCategory(shared), s.storeCategory(shared), s.storeCategory(shared)
		beforeFirst, beforeSecond, name := s.category(shared, first), s.category(shared, second), newCategoryName()
		stdin := `{"path":{"id":` + first + "},\"body\":{\"name\":\"K\xfcche\"}}\n" +
			`{"path":{"id":` + second + `},"body":{"name":"K\ud800che"}}` + "\n" +
			`{"path":{"id":` + third + `},"body":{"name":"` + name + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "categories", "update", "--batch")

		s.Require().Equal(1, res.exitCode, res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3)
		s.Equal([]string{"invalid", "invalid", "ok"}, []string{lines[0].Result, lines[1].Result, lines[2].Result})
		s.Equal(notUTF8, lines[0].Error)
		s.Equal(unpaired, lines[1].Error)
		s.Equal(beforeFirst, s.category(shared, first), "the first category must be unchanged")
		s.Equal(beforeSecond, s.category(shared, second), "the second category must be unchanged")
		s.Equal(name, s.str(s.category(shared, third), "name"))
	})

	s.Run("store of two files sends nothing if the second one is not UTF-8", func() {
		name := newCategoryName()
		files := map[string]string{"a.json": `{"name":"` + name + `"}`, "b.json": "{\"name\":\"K\xfcche\"}"}

		res := s.runWith(shared, cliInput{files: files}, "categories", "store", inputPath("a.json"), inputPath("b.json"))

		s.requireUsage(res, "error: usage error: /in/b.json: invalid request: "+notUTF8)
		s.NotContains(s.categoryNames(shared), name, "the category must not exist")
	})

	s.Run("update accepts UTF-8, a surrogate pair and an escaped backslash", func() {
		for body, want := range map[string]string{
			`{"notes":"K\u00fcche für"}`: "Küche für",
			`{"notes":"\ud83d\ude00 😀"}`: "😀 😀",
			`{"notes":"a\\ud800"}`:       `a\ud800`,
		} {
			id := s.storeCategory(shared)

			s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "categories", "update", id))

			s.Equal(want, s.str(s.category(shared, id), "notes"), body)
		}
	})
}

func (s *CategoriesSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own category and prints nothing", func() {
		id := s.storeCategory(shared)

		res := s.run(shared, "categories", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.category(shared, id), "the category must be deleted")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "categories", "delete", unknownID), 1, `(?m)^error: firefly api: not found: `)
	})
}

func (s *CategoriesSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help categories lists the verbs of the group", func() {
		res := s.run(shared, "help", "categories")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{
			"delete", "get", "list", "list-attachment", "list-transaction", "store", "update",
		} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "categories", "frob"),
			`error: usage error: unknown command "categories frob", see 'ff3 help categories'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "categories"),
			"error: usage error: no command given, see 'ff3 help categories'")
	})
}
