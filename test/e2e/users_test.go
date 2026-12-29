//go:build e2e

package e2e_test

import (
	"net/http"
	"strings"
)

// userFields returns the body fields of `users store` and `users update`, the properties of User in the spec, sorted
// by name as the operation help prints them, without the read-only timestamps of the answer.
func userFields() []string {
	return []string{"blocked", "blocked_code", "email", "role"}
}

// UsersSuite covers the users group. Users are global, but a test touches only users it created itself; the owner,
// whose token is the only login, is never updated or deleted (docs/development.md, "Writing end-to-end tests"). That
// matters most for `users update`: 6.7.23 removes the role of the user when the body has none, and unblocks the user
// without blocked. ff3 refuses such a body, and only a null still removes the role.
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

// storeBlockedDemoUser creates a blocked user with the role demo on f through the API, not the CLI, and returns its id.
// Every field that an update can reset has a value.
func (s *UsersSuite) storeBlockedDemoUser(f *firefly) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/users",
		`{"email":"`+newUserEmail()+`","role":"demo","blocked":true,"blocked_code":"email_changed"}`), "id")
}

// userUpdate returns a complete body of `users update` with a new email address, for a user with the role, nil for
// none.
func userUpdate(role any, blocked bool) map[string]any {
	return map[string]any{"email": newUserEmail(), "role": role, "blocked": blocked}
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

		stored := s.requireJSON(s.runWith(shared, cliInput{files: files}, "users", "store", s.inputPath("user.json")))

		attributes := s.attributes(shared, s.str(stored, "data", "id"))
		s.Require().NotNil(attributes, "the user must exist")
		s.Equal(email, s.str(attributes, "email"))
		s.Equal(true, s.field(attributes, "blocked"))
		s.Equal("email_changed", s.str(attributes, "blocked_code"))
		s.Equal("demo", s.str(attributes, "role"))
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
}

func (s *UsersSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and changes the own user only", func() {
		other := newUserEmail()
		id, otherID := s.storeUser(shared, newUserEmail()), s.storeUser(shared, other)
		body := userUpdate(nil, false)
		email := s.str(body, "email")

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "users", "update", id))

		s.Equal(id, s.str(updated, "data", "id"))
		s.Equal(email, s.str(updated, "data", "attributes", "email"))
		s.Equal(email, s.str(s.attributes(shared, id), "email"))
		s.Equal(other, s.str(s.attributes(shared, otherID), "email"), "the other user must not change")
	})

	s.Run("update takes the JSON body from a file and blocks the user", func() {
		email := newUserEmail()
		id := s.storeUser(shared, email)
		files := map[string]string{"user.json": `{"role":null,"blocked":true,"blocked_code":"email_changed"}`}

		s.requireJSON(s.runWith(shared, cliInput{files: files}, "users", "update", id, s.inputPath("user.json")))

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
			body := `{"email":"` + email + `","role":"` + role + `","blocked":false}`
			updated := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "users", "update", id))

			s.Equal("demo", s.field(updated, "data", "attributes", "role"), "role after %s", body)
			s.Equal("demo", s.field(s.attributes(shared, id), "role"), "role after %s", body)
		}
	})

	// This is why ff3 requires both fields (docs/firefly-iii-api.md, "Evidence for the overlay"), so the bodies go through
	// the API. A role sent later does not bring the old one back. That is why no test updates the owner.
	s.Run("the API removes the role and unblocks the user without role and blocked on 6.7.23", func() {
		id := s.storeBlockedDemoUser(shared)
		before := s.attributes(shared, id)
		s.Require().Equal("demo", s.str(before, "role"))
		s.Require().Equal(true, s.field(before, "blocked"))
		email := s.str(before, "email")

		for _, body := range []string{userBody(email), `{"email":"` + email + `","role":"demo"}`} {
			status, updated := s.api(shared, http.MethodPut, "/v1/users/"+id, body)

			s.Require().Equal(http.StatusOK, status, "answer to %s: %v", body, updated)
			s.Nil(s.field(s.attributes(shared, id), "role"), "role after %s", body)
			s.Equal(false, s.field(s.attributes(shared, id), "blocked"), "blocked after %s", body)
		}
	})

	s.Run("the API unblocks the user without blocked on 6.7.23, also with a role", func() {
		id := s.storeBlockedDemoUser(shared)

		status, updated := s.api(shared, http.MethodPut, "/v1/users/"+id, `{"role":"demo"}`)

		s.Require().Equal(http.StatusOK, status, "answer: %v", updated)
		attributes := s.attributes(shared, id)
		s.Equal("demo", s.field(attributes, "role"))
		s.Equal(false, s.field(attributes, "blocked"))
	})

	s.Run("update with null for blocked is rejected by the server and changes nothing", func() {
		id := s.storeBlockedDemoUser(shared)
		before, body := s.attributes(shared, id), userUpdate("demo", true)
		body["blocked"] = nil

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "users", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The blocked field must be true or false\.$`)
		s.Equal(before, s.attributes(shared, id), "the user must not change")
	})

	// Null is what get returns for a user without a role, so the recipe for users sends it.
	s.Run("update with a null role changes a user without a role", func() {
		id, body := s.storeUser(shared, newUserEmail()), userUpdate(nil, false)
		s.Require().Nil(s.field(s.attributes(shared, id), "role"))

		s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "users", "update", id))

		attributes := s.attributes(shared, id)
		s.Equal(body["email"], s.field(attributes, "email"))
		s.Nil(s.field(attributes, "role"))
	})

	s.Run("update with a null role removes the role on 6.7.23", func() {
		id := s.storeBlockedDemoUser(shared)

		s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(userUpdate(nil, true))}, "users", "update", id))

		attributes := s.attributes(shared, id)
		s.Nil(s.field(attributes, "role"))
		s.Equal(true, s.field(attributes, "blocked"))
	})

	s.Run("the attributes of get without nulls and without the times are a valid update", func() {
		id, email := s.storeBlockedDemoUser(shared), newUserEmail()
		got := s.requireJSON(s.run(shared, "users", "get", id))
		body := s.withoutNulls(s.field(got, "data", "attributes"), userFields())
		body["email"] = email

		s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "users", "update", id))

		attributes := s.attributes(shared, id)
		s.Equal(email, s.str(attributes, "email"))
		s.Equal("demo", s.field(attributes, "role"))
		s.Equal(true, s.field(attributes, "blocked"))
	})

	s.Run("the email address of another user is rejected with the field message", func() {
		email, taken := newUserEmail(), newUserEmail()
		id := s.storeUser(shared, email)
		s.storeUser(shared, taken)

		body := userUpdate(nil, false)
		body["email"] = taken

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "users", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The email address has already been taken\.\n`+
			`  email: The email address has already been taken\.$`)
		s.Equal(email, s.str(s.attributes(shared, id), "email"), "the user must not change")
	})

	s.Run("update of an unknown id is not found", func() {
		s.requireNotFound(s.runWith(shared, cliInput{stdin: s.jsonBody(userUpdate(nil, false))}, "users", "update",
			unknownID))
	})
}

func (s *UsersSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own user only and prints nothing", func() {
		id, kept := s.storeUser(shared, newUserEmail()), s.storeUser(shared, newUserEmail())

		res := s.run(shared, "users", "delete", confirmFlag, id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.attributes(shared, id), "the user must be deleted")
		s.NotNil(s.attributes(shared, kept), "the other user must be kept")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, "users", "delete", confirmFlag, unknownID))
	})

	s.Run("delete --batch takes the ids from the path of each envelope and reports each result", func() {
		ids := []string{s.storeUser(shared, newUserEmail()), unknownID, s.storeUser(shared, newUserEmail())}
		var stdin strings.Builder
		for _, id := range ids {
			stdin.WriteString(`{"path":{"id":"` + id + `"}}` + "\n")
		}

		res := s.runWith(shared, cliInput{stdin: stdin.String()}, "users", "delete", confirmFlag, "--batch")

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
