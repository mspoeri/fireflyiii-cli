//go:build e2e

package e2e_test

// AboutSuite covers the about group. It only reads, so every test runs on the shared instance. The wrong token, which
// belongs to no particular group, is tested here too.
type AboutSuite struct {
	groupSuite
}

func (s *AboutSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the system information of the server", func() {
		about := s.requireJSON(s.run(shared, "about", "get"))

		s.Equal("pgsql", s.str(about, "data", "driver"))
	})

	s.Run("a wrong token is unauthorized and hints at the token", func() {
		res := s.runWith(shared, cliInput{env: map[string]string{"FIREFLY_TOKEN": "wrong"}}, "about", "get")

		s.requireFailure(res, 1, `(?m)^error: firefly api: unauthorized: Unauthenticated\.; check the access token$`)
	})
}

func (s *AboutSuite) TestGetCurrentUser() {
	s.Run("get-current-user prints the owner of the token", func() {
		user := s.requireJSON(s.run(s.env.shared, "about", "get-current-user"))

		s.Equal("users", s.str(user, "data", "type"))
		s.Equal("e2e@example.com", s.str(user, "data", "attributes", "email"))
	})
}
