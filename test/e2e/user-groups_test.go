//go:build e2e

package e2e_test

import (
	"encoding/json"
	"strconv"
)

// userGroupUpdateFields returns the body fields of `user-groups update`, the properties of UserGroupUpdate in the
// spec, sorted by name as the operation help prints them.
func userGroupUpdateFields() []string {
	return []string{"primary_currency_code", "primary_currency_id", "title"}
}

// UserGroupsSuite covers the user-groups group. The server creates one user group per user, there is no `store`, and
// the group of the owner holds the primary currency of the whole instance. So `user-groups update` runs only on a
// fresh instance (section 12 of docs/architecture.md); the reads run on the shared one.
type UserGroupsSuite struct {
	groupSuite
}

// ownerGroup returns the user group of the owner on f, the only one the list holds, read through the API.
func (s *UserGroupsSuite) ownerGroup(f *firefly) any {
	s.T().Helper()

	groups := s.apiAll(f, "/v1/user-groups", nil)
	s.Require().Len(groups, 1, "the owner is a member of one user group")

	return groups[0]
}

// title returns the title of the user group id on f, read through the API.
func (s *UserGroupsSuite) title(f *firefly, id string) string {
	s.T().Helper()

	return s.str(s.apiData(f, "/v1/user-groups/"+id), "attributes", "title")
}

// primaryCurrency returns the code of the primary currency of f, read through the API.
func (s *UserGroupsSuite) primaryCurrency(f *firefly) string {
	s.T().Helper()

	return s.str(s.apiData(f, "/v1/currencies/primary"), "attributes", "code")
}

// newUserGroupTitle returns a unique user group title.
func newUserGroupTitle() string {
	return "e2e user group " + randomSuffix()
}

func (s *UserGroupsSuite) TestList() {
	shared := s.env.shared

	s.Run("list prints the group of the owner with its member", func() {
		doc := s.requireJSON(s.run(shared, "user-groups", "list"))

		groups := s.items(doc, "data")
		s.Require().Len(groups, 1, "the owner is a member of one user group")
		s.Equal("user_groups", s.str(groups[0], "type"))
		s.Equal(seededPrimaryCurrency, s.str(groups[0], "attributes", "primary_currency_code"))
		members := s.items(groups[0], "attributes", "members")
		s.Require().Len(members, 1)
		s.Equal(true, s.field(members[0], "you"))
		s.Equal([]any{"owner"}, s.items(members[0], "roles"))
	})

	s.Run("list pages by --limit and --page", func() {
		doc := s.requireJSON(s.run(shared, "user-groups", "list", "--limit", "1", "--page", "2"))

		s.Empty(s.items(doc, "data"), "the only group is on page 1")
		s.Equal(json.Number("1"), s.field(doc, "meta", "pagination", "per_page"))
		s.Equal(json.Number("2"), s.field(doc, "meta", "pagination", "current_page"))
	})

	s.Run("a limit that is not an integer is a usage error", func() {
		s.requireUsage(s.run(shared, "user-groups", "list", "--limit", "abc"),
			`error: usage error: user-groups list: --limit: invalid value "abc", expected integer`)
	})

	s.Run("list with a positional argument is a usage error", func() {
		s.requireUsage(s.run(shared, "user-groups", "list", "extra"),
			`error: usage error: user-groups list: unexpected argument "extra", see 'firefly help user-groups list'`)
	})
}

func (s *UserGroupsSuite) TestGet() {
	shared := s.env.shared
	group := s.ownerGroup(shared)
	id := s.str(group, "id")

	s.Run("get prints the group of the owner", func() {
		got := s.requireJSON(s.run(shared, "user-groups", "get", id))

		s.Equal("user_groups", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(s.str(group, "attributes", "title"), s.str(got, "data", "attributes", "title"))
		s.Equal(seededPrimaryCurrency, s.str(got, "data", "attributes", "primary_currency_code"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "user-groups", "get", unknownID))
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "user-groups", "get"),
			"error: usage error: user-groups get: missing argument <id>, see 'firefly help user-groups get'")
	})

	s.Run("get --batch reports each envelope", func() {
		stdin := `{"path":{"id":"` + id + `"}}` + "\n" + `{"path":{"id":"` + unknownID + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "user-groups", "get", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 2, res.stdout)
		s.Equal("ok", lines[0].Result)
		s.Equal(id, s.str(s.decodeJSON(lines[0].Body), "data", "id"))
		s.Equal("failed", lines[1].Result)
		s.Equal("not-found", lines[1].Kind)
		s.Equal("Resource not found", lines[1].Error)
	})
}

// TestUpdate uses a fresh instance, because the group of the owner sets the primary currency of the instance.
func (s *UserGroupsSuite) TestUpdate() {
	fresh := s.env.fresh(s.T())
	id := s.str(s.ownerGroup(fresh), "id")

	s.Run("update takes the JSON body from stdin and changes the title only", func() {
		title := newUserGroupTitle()

		updated := s.requireJSON(s.runWith(fresh, cliInput{stdin: `{"title":"` + title + `"}`},
			"user-groups", "update", id))

		s.Equal(id, s.str(updated, "data", "id"))
		s.Equal(title, s.str(updated, "data", "attributes", "title"))
		s.Equal(title, s.title(fresh, id))
		s.Equal(seededPrimaryCurrency, s.primaryCurrency(fresh))
	})

	s.Run("update takes the JSON body from a file and changes the primary currency", func() {
		title := newUserGroupTitle()
		files := map[string]string{"group.json": `{"title":"` + title + `","primary_currency_code":"USD"}`}

		updated := s.requireJSON(s.runWith(fresh, cliInput{files: files}, "user-groups", "update", id,
			inputPath("group.json")))

		s.Equal("USD", s.str(updated, "data", "attributes", "primary_currency_code"))
		s.Equal(title, s.title(fresh, id))
		s.Equal("USD", s.primaryCurrency(fresh), "the primary currency of the instance must change")
	})

	s.Run("the attributes of get, stripped to the known fields without nulls, are a valid update", func() {
		got := s.requireJSON(s.run(fresh, "user-groups", "get", id))
		title := newUserGroupTitle()
		body := s.withoutNulls(s.field(got, "data", "attributes"), userGroupUpdateFields())
		body["title"] = title

		updated := s.requireJSON(s.runWith(fresh, cliInput{stdin: s.jsonBody(body)}, "user-groups", "update", id))

		s.Equal(title, s.str(updated, "data", "attributes", "title"))
		s.Equal(title, s.title(fresh, id))
	})

	s.Run("the raw attributes of get are rejected with exit code 2 and nothing is sent", func() {
		before := s.title(fresh, id)
		attributes := s.field(s.requireJSON(s.run(fresh, "user-groups", "get", id)), "data", "attributes")
		body, ok := attributes.(map[string]any)
		s.Require().True(ok, "attributes are not an object: %v", attributes)
		body["title"] = newUserGroupTitle()

		res := s.runWith(fresh, cliInput{stdin: s.jsonBody(body)}, "user-groups", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+
			s.unknownFields(body, userGroupUpdateFields()))
		s.Equal(before, s.title(fresh, id), "the group must not change")
	})

	s.Run("update rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		before := s.title(fresh, id)

		res := s.runWith(fresh, cliInput{stdin: `{"title":1}`}, "user-groups", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: title: expected string, got number")
		s.Equal(before, s.title(fresh, id), "the group must not change")
	})

	s.Run("update with empty input is an invalid request with exit code 2", func() {
		s.requireUsage(s.run(fresh, "user-groups", "update", id),
			"error: usage error: -: invalid request: no JSON value")
	})

	s.Run("update without the title is rejected with the field message", func() {
		before := s.primaryCurrency(fresh)

		res := s.runWith(fresh, cliInput{stdin: `{"primary_currency_code":"GBP"}`}, "user-groups", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The title field is required\.\n`+
			`  title: The title field is required\.$`)
		s.Equal(before, s.primaryCurrency(fresh), "the primary currency must not change")
	})

	s.Run("an unknown currency is rejected with the field message", func() {
		res := s.runWith(fresh, cliInput{stdin: `{"title":"x","primary_currency_code":"NOPE"}`},
			"user-groups", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The selected primary currency code is invalid\.\n`+
			`  primary_currency_code: The selected primary currency code is invalid\.$`)
	})

	// The server creates a user group with every user. The owner can read the group of another user but not change it.
	// The answer has the status 401, but the token is right, so the CLI must not point to it.
	s.Run("update of the group of another user is unauthorized without a hint at FIREFLY_TOKEN", func() {
		email := "e2e-" + randomSuffix() + "@example.com"
		s.apiStore(fresh, "/v1/users", `{"email":"`+email+`"}`)
		number, err := strconv.Atoi(id)
		s.Require().NoError(err)
		other := strconv.Itoa(number + 1)
		got := s.requireJSON(s.run(fresh, "user-groups", "get", other))
		s.Require().Equal(email, s.str(got, "data", "attributes", "title"), "the group after the owner's is the new one")

		res := s.runWith(fresh, cliInput{stdin: `{"title":"x"}`}, "user-groups", "update", other)

		s.requireFailure(res, 1, `(?m)^error: firefly api: unauthorized: This action is unauthorized\.$`)
		s.NotContains(res.stderr, "FIREFLY_TOKEN")
		s.Equal(email, s.title(fresh, other), "the group must not change")
	})

	s.Run("update --batch sends the valid lines and reports the invalid one", func() {
		title := newUserGroupTitle()
		envelope := func(body string) string {
			return `{"path":{"id":"` + id + `"},"body":` + body + "}\n"
		}
		stdin := envelope(`{"title":"`+newUserGroupTitle()+`"}`) + envelope(`{"title":"x","bogus":1}`) +
			envelope(`{"title":"`+title+`"}`)

		res := s.runWith(fresh, cliInput{stdin: stdin}, "user-groups", "update", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		s.Equal("ok", lines[0].Result)
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		s.Equal("ok", lines[2].Result)
		s.Equal(title, s.title(fresh, id), "the last valid line must win")
	})

	s.Run("update of an unknown id is not found", func() {
		s.requireNotFound(s.runWith(fresh, cliInput{stdin: `{"title":"x"}`}, "user-groups", "update", unknownID))
	})

	s.Run("update without the id is a usage error", func() {
		s.requireUsage(s.run(fresh, "user-groups", "update"),
			"error: usage error: user-groups update: missing argument <id>, see 'firefly help user-groups update'")
	})
}

func (s *UserGroupsSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help user-groups lists the verbs of the group", func() {
		res := s.run(shared, "help", "user-groups")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{"get", "list", "update"} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("help user-groups list prints the paging flags", func() {
		s.requireOperationHelp(s.run(shared, "help", "user-groups", "list"), operationHelp{
			usage: "Usage: firefly [global flags] user-groups list [flags]",
			flags: []helpFlag{{entry: "--limit integer"}, {entry: "--page integer"}, batchFlag()},
		})
	})

	s.Run("help user-groups get prints the argument", func() {
		s.requireOperationHelp(s.run(shared, "help", "user-groups", "get"), operationHelp{
			usage: "Usage: firefly [global flags] user-groups get [flags] <id>",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
		})
	})

	s.Run("help user-groups update prints the argument and the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "user-groups", "update"), operationHelp{
			usage: "Usage: firefly [global flags] user-groups update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body:  userGroupUpdateFields(),
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "user-groups", "store"),
			`error: usage error: unknown command "user-groups store", see 'firefly help user-groups'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "user-groups"),
			"error: usage error: no command given, see 'firefly help user-groups'")
	})
}
