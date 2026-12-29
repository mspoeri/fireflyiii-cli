//go:build e2e

package e2e_test

// AboutSuite covers the about group. It only reads, so every test runs on the shared instance. The wrong token and the
// interrupted batch, which belong to no particular group, are tested here too.
type AboutSuite struct {
	groupSuite
}

func (s *AboutSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the system information of the instance", func() {
		about := s.requireJSON(s.run(shared, "about", "get"))

		s.Equal("pgsql", s.str(about, "data", "driver"))
		s.NotEmpty(s.str(about, "data", "version"))
	})

	s.Run("a wrong token is unauthorized and hints at the token", func() {
		res := s.runWith(shared, cliInput{env: map[string]string{"FIREFLY_TOKEN": "wrong"}}, "about", "get")

		s.requireFailure(res, 1, `(?m)^error: firefly api: unauthorized: Unauthenticated\.; check the access token$`)
	})

	s.Run("batch runs one request per envelope and reports an invalid envelope without stopping", func() {
		res := s.runWith(shared, cliInput{stdin: "{}\n" + `{"bogus":{}}` + "\n{}\n"}, "about", "get", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for i, line := range lines {
			s.Equal("-", line.Input)
			s.Equal(i+1, line.Line)
		}
		for _, line := range []batchLine{lines[0], lines[2]} {
			s.Equal("ok", line.Result)
			s.Equal("json", line.Kind)
			s.Empty(line.Error)
			s.Equal("pgsql", s.str(s.decodeJSON(line.Body), "data", "driver"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		// The reason only: no "invalid request:" prefix and no input name.
		s.Contains(lines[1].Error, "bogus")
		s.NotContains(lines[1].Error, "invalid request")
		s.NotRegexp(`^-: `, lines[1].Error)
		s.Empty(lines[1].Body)
	})

	s.Run("batch interrupted while it waits for input keeps the printed line and exits 1", func() {
		opts := containerOptions{network: s.env.network, env: shared.cliEnv(shared.networkURL), stdin: "{}\n"}
		res := interruptContainer(s.T(), image(s.T(), envCLIImage), opts, "about", "get", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 1, res.stdout)
		s.Equal("ok", lines[0].Result)
		s.Regexp(`(?m)^error: batch interrupted: the remaining input was not read$`, res.stderr)
	})
}

func (s *AboutSuite) TestGetCurrentUser() {
	s.Run("get-current-user prints the owner of the token", func() {
		user := s.requireJSON(s.run(s.env.shared, "about", "get-current-user"))

		s.Equal("users", s.str(user, "data", "type"))
		s.Equal("e2e@example.com", s.str(user, "data", "attributes", "email"))
	})
}
