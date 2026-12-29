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

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"name":"` + newCategoryName() + `"}`}, "categories", "update",
			unknownID)

		s.requireFailure(res, 1, `(?m)^error: firefly api: not found: `)
	})
}

// TestUnreadableJSON covers the limits of a check of ff3: it refuses JSON that Go accepts and the JSON decoder of PHP
// does not, because 6.7.23 takes such a body as empty. JSON that only looks like it must reach the server unchanged.
func (s *CategoriesSuite) TestUnreadableJSON() {
	shared := s.env.shared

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
