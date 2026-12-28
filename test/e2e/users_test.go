//go:build e2e

package e2e_test

import "strings"

// userFields returns the body fields of `users store` and `users update`, the properties of User in the spec, sorted
// by name as the operation help prints them. The spec uses one schema for both and for the answer, so the read-only
// timestamps are among them.
func userFields() []string {
	return []string{"blocked", "blocked_code", "created_at", "email", "role", "updated_at"}
}

// UsersSuite covers the users group. Users are global, but a test touches only users it created itself; the owner,
// whose token is the only login, is never updated or deleted (docs/development.md, "Writing end-to-end tests"). That
// matters most for `users update`: 6.7.23 removes the roles of the user when the body has no role.
type UsersSuite struct {
	groupSuite
}

// newUserEmail returns a unique email address for a user.
func newUserEmail() string {
	return "e2e-" + randomSuffix() + "@example.com"
}

// userBody returns the JSON body of a user with the email address.
func userBody(email string) string {
	return `{"email":"` + email + `"}`
}

// storeUser creates a user with the email address on f through the API, not the CLI, and returns its id.
func (s *UsersSuite) storeUser(f *firefly, email string) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/users", userBody(email)), "id")
}

// attributes returns the attributes of the user id on f, read through the API, or nil if it does not exist.
func (s *UsersSuite) attributes(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/users/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// emails returns the email addresses of all users on f, read through the API.
func (s *UsersSuite) emails(f *firefly) []string {
	s.T().Helper()

	users := s.apiAll(f, "/v1/users", nil)
	emails := make([]string, 0, len(users))
	for _, user := range users {
		emails = append(emails, s.str(user, "attributes", "email"))
	}

	return emails
}

func (s *UsersSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		email := newUserEmail()

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: userBody(email)}, "users", "store"))

		s.Equal("users", s.str(stored, "data", "type"))
		s.Equal(email, s.str(stored, "data", "attributes", "email"))
		s.Equal(false, s.field(stored, "data", "attributes", "blocked"))
		s.Equal(email, s.str(s.attributes(shared, s.str(stored, "data", "id")), "email"), "the user must exist")
	})

	s.Run("store takes the JSON body from a file, with every writable field", func() {
		email := newUserEmail()
		files := map[string]string{
			"user.json": `{"email":"` + email + `","blocked":true,"blocked_code":"email_changed","role":"demo"}`,
		}

		stored := s.requireJSON(s.runWith(shared, cliInput{files: files}, "users", "store", inputPath("user.json")))

		attributes := s.attributes(shared, s.str(stored, "data", "id"))
		s.Require().NotNil(attributes, "the user must exist")
		s.Equal(email, s.str(attributes, "email"))
		s.Equal(true, s.field(attributes, "blocked"))
		s.Equal("email_changed", s.str(attributes, "blocked_code"))
		s.Equal("demo", s.str(attributes, "role"))
	})

	s.Run("store rejects an unknown body field with exit code 2 and sends nothing", func() {
		email := newUserEmail()

		res := s.runWith(shared, cliInput{stdin: `{"email":"` + email + `","bogus":1}`}, "users", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: bogus")
		s.NotContains(s.emails(shared), email, "the user must not exist")
	})

	s.Run("store rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		email := newUserEmail()

		res := s.runWith(shared, cliInput{stdin: `{"email":"` + email + `","blocked":"yes"}`}, "users", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: blocked: expected boolean, got string")
		s.NotContains(s.emails(shared), email, "the user must not exist")
	})

	s.Run("store with empty input is an invalid request with exit code 2", func() {
		s.requireUsage(s.run(shared, "users", "store"), "error: usage error: -: invalid request: no JSON value")
	})

	s.Run("a taken email address is rejected with the field message", func() {
		email := newUserEmail()
		s.storeUser(shared, email)

		res := s.runWith(shared, cliInput{stdin: userBody(email)}, "users", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The email address has already been taken\.\n`+
			`  email: The email address has already been taken\.$`)
	})

	s.Run("a body without the email address is rejected with the field message", func() {
		res := s.runWith(shared, cliInput{stdin: `{}`}, "users", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The email address field is required\.\n`+
			`  email: The email address field is required\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		emails := []string{newUserEmail(), newUserEmail(), newUserEmail()}
		stdin := `{"body":` + userBody(emails[0]) + "}\n" +
			`{"body":{"email":"` + emails[1] + `","bogus":1}}` + "\n" +
			`{"body":` + userBody(emails[2]) + "}\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "users", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(emails[i], s.str(s.decodeJSON(lines[i].Body), "data", "attributes", "email"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		stored := s.emails(shared)
		s.Contains(stored, emails[0])
		s.NotContains(stored, emails[1], "the user of the invalid line must not exist")
		s.Contains(stored, emails[2])
	})
}

func (s *UsersSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the own user", func() {
		email := newUserEmail()
		id := s.storeUser(shared, email)

		got := s.requireJSON(s.run(shared, "users", "get", id))

		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(email, s.str(got, "data", "attributes", "email"))
		s.Equal(false, s.field(got, "data", "attributes", "blocked"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "users", "get", unknownID))
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "users", "get"),
			"error: usage error: users get: missing argument <id>, see 'ff3 help users get'")
	})

	s.Run("get with an extra argument is a usage error", func() {
		s.requireUsage(s.run(shared, "users", "get", unknownID, "x"),
			`error: usage error: users get: unexpected argument "x", see 'ff3 help users get'`)
	})
}

func (s *UsersSuite) TestList() {
	shared := s.env.shared

	s.Run("list contains the own users and pages by --limit and --page", func() {
		own := []string{s.storeUser(shared, newUserEmail()), s.storeUser(shared, newUserEmail())}

		s.requirePaged(own, func(page string) any {
			return s.requireJSON(s.run(shared, "users", "list", "--limit", "1", "--page", page))
		})
	})

	s.Run("list without flags prints the own user", func() {
		id := s.storeUser(shared, newUserEmail())

		s.Contains(s.ids(s.allPages(shared, "users", "list")), id)
	})

	s.Run("a page that is not an integer is a usage error", func() {
		s.requireUsage(s.run(shared, "users", "list", "--page", "abc"),
			`error: usage error: users list: --page: invalid value "abc", expected integer`)
	})
}

func (s *UsersSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and changes the own user only", func() {
		other := newUserEmail()
		id, otherID := s.storeUser(shared, newUserEmail()), s.storeUser(shared, other)
		email := newUserEmail()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: userBody(email)}, "users", "update", id))

		s.Equal(id, s.str(updated, "data", "id"))
		s.Equal(email, s.str(updated, "data", "attributes", "email"))
		s.Equal(email, s.str(s.attributes(shared, id), "email"))
		s.Equal(other, s.str(s.attributes(shared, otherID), "email"), "the other user must not change")
	})

	s.Run("update takes the JSON body from a file and blocks the user", func() {
		email := newUserEmail()
		id := s.storeUser(shared, email)
		files := map[string]string{"user.json": `{"blocked":true,"blocked_code":"email_changed"}`}

		s.requireJSON(s.runWith(shared, cliInput{files: files}, "users", "update", id, inputPath("user.json")))

		attributes := s.attributes(shared, id)
		s.Equal(true, s.field(attributes, "blocked"))
		s.Equal("email_changed", s.str(attributes, "blocked_code"))
		s.Equal(email, s.str(attributes, "email"), "the email address must not change")
	})

	// 6.7.23 never sets a role on update: any valid role in the body, even a different one, keeps the current role.
	s.Run("update with a role keeps the current role", func() {
		email := newUserEmail()
		id := s.str(s.apiStore(shared, "/v1/users", `{"email":"`+email+`","role":"demo"}`), "id")
		s.Require().Equal("demo", s.str(s.attributes(shared, id), "role"))

		for _, role := range []string{"demo", "owner"} {
			body := `{"email":"` + email + `","role":"` + role + `"}`
			updated := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "users", "update", id))

			s.Equal("demo", s.field(updated, "data", "attributes", "role"), "role after %s", body)
			s.Equal("demo", s.field(s.attributes(shared, id), "role"), "role after %s", body)
		}
	})

	// A missing role removes the current one, and a role sent later does not bring it back. That is why no test updates
	// the owner. A missing blocked unblocks the user.
	s.Run("update without role and blocked removes the role and unblocks the user", func() {
		email := newUserEmail()
		id := s.str(s.apiStore(shared, "/v1/users",
			`{"email":"`+email+`","role":"demo","blocked":true,"blocked_code":"email_changed"}`), "id")
		before := s.attributes(shared, id)
		s.Require().Equal("demo", s.str(before, "role"))
		s.Require().Equal(true, s.field(before, "blocked"))

		for _, body := range []string{userBody(email), `{"email":"` + email + `","role":"demo"}`} {
			updated := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "users", "update", id))

			s.Nil(s.field(updated, "data", "attributes", "role"), "role after %s", body)
			s.Nil(s.field(s.attributes(shared, id), "role"), "role after %s", body)
			s.Equal(false, s.field(s.attributes(shared, id), "blocked"))
		}
	})

	// 6.7.23 cannot read the body and takes role and blocked as missing, see the case above.
	s.Run("update with a body that is not UTF-8 is a usage error and keeps role and blocked", func() {
		email := newUserEmail()
		id := s.str(s.apiStore(shared, "/v1/users",
			`{"email":"`+email+`","role":"demo","blocked":true,"blocked_code":"email_changed"}`), "id")
		before := s.attributes(shared, id)
		body := "{\"email\":\"\xfc" + email + `","role":"demo","blocked":true}`

		res := s.runWith(shared, cliInput{stdin: body}, "users", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: invalid JSON: not valid UTF-8; "+
			"save the input as UTF-8 without a byte order mark")
		s.Equal(before, s.attributes(shared, id), "the user must be unchanged")
	})

	// The spec has one schema for body and answer, so no field of the answer is unknown.
	s.Run("the attributes of get without nulls are a valid update", func() {
		id, email := s.storeUser(shared, newUserEmail()), newUserEmail()
		got := s.requireJSON(s.run(shared, "users", "get", id))
		body := s.withoutNulls(s.field(got, "data", "attributes"), userFields())
		body["email"] = email

		s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "users", "update", id))

		s.Equal(email, s.str(s.attributes(shared, id), "email"))
	})

	s.Run("update rejects an unknown body field with exit code 2 and sends nothing", func() {
		email := newUserEmail()
		id := s.storeUser(shared, email)
		stdin := `{"email":"` + newUserEmail() + `","bogus":1}`

		res := s.runWith(shared, cliInput{stdin: stdin}, "users", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: bogus")
		s.Equal(email, s.str(s.attributes(shared, id), "email"), "the user must not change")
	})

	s.Run("update with empty input is an invalid request with exit code 2", func() {
		s.requireUsage(s.run(shared, "users", "update", s.storeUser(shared, newUserEmail())),
			"error: usage error: -: invalid request: no JSON value")
	})

	s.Run("the email address of another user is rejected with the field message", func() {
		email, taken := newUserEmail(), newUserEmail()
		id := s.storeUser(shared, email)
		s.storeUser(shared, taken)

		res := s.runWith(shared, cliInput{stdin: userBody(taken)}, "users", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The email address has already been taken\.\n`+
			`  email: The email address has already been taken\.$`)
		s.Equal(email, s.str(s.attributes(shared, id), "email"), "the user must not change")
	})

	s.Run("update of an unknown id is not found", func() {
		s.requireNotFound(s.runWith(shared, cliInput{stdin: userBody(newUserEmail())}, "users", "update", unknownID))
	})

	s.Run("update without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "users", "update"),
			"error: usage error: users update: missing argument <id>, see 'ff3 help users update'")
	})
}

func (s *UsersSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own user only and prints nothing", func() {
		id, kept := s.storeUser(shared, newUserEmail()), s.storeUser(shared, newUserEmail())

		res := s.run(shared, "users", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.attributes(shared, id), "the user must be deleted")
		s.NotNil(s.attributes(shared, kept), "the other user must be kept")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "users", "delete", unknownID))
	})

	s.Run("delete without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "users", "delete"),
			"error: usage error: users delete: missing argument <id>, see 'ff3 help users delete'")
	})

	s.Run("delete --batch takes the ids from the path of each envelope and reports each result", func() {
		ids := []string{s.storeUser(shared, newUserEmail()), unknownID, s.storeUser(shared, newUserEmail())}
		var stdin strings.Builder
		for _, id := range ids {
			stdin.WriteString(`{"path":{"id":"` + id + `"}}` + "\n")
		}

		res := s.runWith(shared, cliInput{stdin: stdin.String()}, "users", "delete", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("empty", lines[i].Kind)
			s.Nil(s.attributes(shared, ids[i]), "the user must be deleted")
		}
		s.Equal("failed", lines[1].Result)
		s.Equal("not-found", lines[1].Kind)
		s.Equal("Resource not found", lines[1].Error)
	})
}

func (s *UsersSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help users lists the verbs of the group", func() {
		res := s.run(shared, "help", "users")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{"delete", "get", "list", "store", "update"} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("help users list prints the paging flags", func() {
		s.requireOperationHelp(s.run(shared, "help", "users", "list"), operationHelp{
			usage: "Usage: ff3 [global flags] users list [flags]",
			flags: []helpFlag{{entry: "--limit integer"}, {entry: "--page integer"}, batchFlag()},
		})
	})

	s.Run("help users store prints the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "users", "store"), operationHelp{
			usage: "Usage: ff3 [global flags] users store [flags] [input...]",
			flags: []helpFlag{batchFlag()},
			body:  userFields(),
		})
	})

	s.Run("help users update prints the argument and the body fields", func() {
		s.requireOperationHelp(s.run(shared, "help", "users", "update"), operationHelp{
			usage: "Usage: ff3 [global flags] users update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body:  userFields(),
		})
	})

	for _, verb := range []string{"get", "delete"} {
		s.Run("help users "+verb+" prints the argument", func() {
			s.requireOperationHelp(s.run(shared, "help", "users", verb), operationHelp{
				usage: "Usage: ff3 [global flags] users " + verb + " [flags] <id>",
				args:  []string{"<id>"},
				flags: []helpFlag{batchFlag()},
			})
		})
	}

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "users", "frob"),
			`error: usage error: unknown command "users frob", see 'ff3 help users'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "users"), "error: usage error: no command given, see 'ff3 help users'")
	})
}
