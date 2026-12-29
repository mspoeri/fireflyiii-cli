//go:build e2e

package e2e_test

import "strings"

// EntriesSuite creates and changes the entries that bookings refer to: accounts, categories, tags, currencies with
// their exchange rates, and users.
type EntriesSuite struct {
	groupSuite
}

func (s *EntriesSuite) TestAccount() {
	shared := s.env.shared

	// Required by the strict body decision: `accounts get 42 | jq '.data.attributes | {name, iban, notes, active} |
	// del(..|nulls)' | accounts update 42` exits 0, and the change is visible in a following get.
	s.Run("update of the attributes stripped to name, iban, notes and active without nulls succeeds", func() {
		id := s.storeAccount(shared)
		attributes := s.field(s.requireJSON(s.run(shared, "accounts", "get", id)), "data", "attributes")
		name := newAccountName()
		stripped := withoutNullValues(map[string]any{
			"name":   name,
			"iban":   s.field(attributes, "iban"),
			"notes":  s.field(attributes, "notes"),
			"active": s.field(attributes, "active"),
		})

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(stripped)}, "accounts", "update", id))

		s.Equal(name, s.str(updated, "data", "attributes", "name"))
		got := s.requireJSON(s.run(shared, "accounts", "get", id))
		s.Equal(name, s.str(got, "data", "attributes", "name"), "the change must be visible in a following get")
		s.Equal(true, s.field(got, "data", "attributes", "active"))
	})
}

func (s *EntriesSuite) TestCategories() {
	shared := s.env.shared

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

func (s *EntriesSuite) TestTag() {
	shared := s.env.shared

	s.Run("update by name takes the JSON body from a file and keeps the name", func() {
		name := newTagName()
		id := s.storeTag(shared, name)
		in := cliInput{files: map[string]string{"tag.json": `{"description":"e2e changed"}`}}

		updated := s.requireJSON(s.runWith(shared, in, "tags", "update", name, s.inputPath("tag.json")))

		s.Equal(id, s.str(updated, "data", "id"))
		s.Equal("e2e changed", s.str(s.tag(shared, id), "description"))
		s.Equal(name, s.str(s.tag(shared, id), "tag"))
	})
}

func (s *EntriesSuite) TestCurrency() {
	shared := s.env.shared

	s.Run("disable and enable switch the own currency", func() {
		code := s.storeCurrency(shared)

		disabled := s.requireJSON(s.run(shared, "currencies", "disable", code))

		s.Equal(false, s.field(disabled, "data", "attributes", "enabled"))
		s.Equal(false, s.field(s.currency(shared, code), "enabled"))

		enabled := s.requireJSON(s.run(shared, "currencies", "enable", code))

		s.Equal(true, s.field(enabled, "data", "attributes", "enabled"))
		s.Equal(true, s.field(s.currency(shared, code), "enabled"))
	})
}

func (s *EntriesSuite) TestExchangeRates() {
	s.Run("store-by-date stores the rates of one date from one currency", func() {
		from, to := s.currencyPair(s.env.shared)
		body := `{"from":"` + from + `","rates":{"` + to + `":"3.25"}}`

		res := s.runWith(s.env.shared, cliInput{stdin: body}, "exchange-rates", "store-by-date", "2026-05-01")

		rates := s.items(s.requireJSON(res), "data")
		s.Require().Len(rates, 1)
		s.Equal(to, s.str(rates[0], "attributes", "to_currency_code"))
		s.equalDecimal("3.25", s.str(rates[0], "attributes", "rate"))
		s.True(strings.HasPrefix(s.str(rates[0], "attributes", "date"), "2026-05-01"))
	})
}

func (s *EntriesSuite) TestUser() {
	shared := s.env.shared

	s.Run("store takes the JSON body from a file, with every writable field", func() {
		email := newUserEmail()
		files := map[string]string{
			"user.json": `{"email":"` + email + `","blocked":true,"blocked_code":"email_changed","role":"demo"}`,
		}

		stored := s.requireJSON(s.runWith(shared, cliInput{files: files}, "users", "store", s.inputPath("user.json")))

		attributes := s.user(shared, s.str(stored, "data", "id"))
		s.Require().NotNil(attributes, "the user must exist")
		s.Equal(email, s.str(attributes, "email"))
		s.Equal(true, s.field(attributes, "blocked"))
		s.Equal("email_changed", s.str(attributes, "blocked_code"))
		s.Equal("demo", s.str(attributes, "role"))
	})
}
