//go:build e2e

package e2e_test

// ImageSuite covers what the container image adds to the program: the network, the environment, mounted files, signals,
// and the exit code.
type ImageSuite struct {
	groupSuite
}

// categories returns how many categories named name the shared instance has, read through the API.
func (s *ImageSuite) categories(name string) int {
	s.T().Helper()

	count := 0
	for _, category := range s.apiAll(s.env.shared, "/v1/categories", nil) {
		if s.str(category, "attributes", "name") == name {
			count++
		}
	}

	return count
}

func (s *ImageSuite) TestNetwork() {
	s.Run("a container on the test network reaches the instance with the CLI environment and piped input", func() {
		// The Firefly III image brings curl; it reads the Accept header from standard input.
		res := runContainer(s.T(), setting(s.T(), envFireflyImage), containerOptions{
			network:    s.env.network,
			env:        s.env.shared.cliEnv(s.env.shared.networkURL),
			stdin:      "Accept: " + fireflyMediaType + "\n",
			entrypoint: "sh",
		}, "-c", `curl -fsS -H @- -H "Authorization: Bearer ${FIREFLY_TOKEN}" "${FIREFLY_URL}/api/v1/about/user"`)

		s.Require().Equal(0, res.exitCode, res.stderr)
		s.Contains(res.stdout, `"email":"e2e@example.com"`)
	})
}

func (s *ImageSuite) TestAbout() {
	shared := s.env.shared

	s.Run("get prints the system information of the instance", func() {
		about := s.requireJSON(s.run(shared, "about", "get"))

		s.Equal("pgsql", s.str(about, "data", "driver"))
		s.NotEmpty(s.str(about, "data", "version"))
	})
}

// TestConfigFile gives the address and the token only in the file, so a run that does not read it cannot pass.
func (s *ImageSuite) TestConfigFile() {
	shared := s.env.shared

	s.Run("--config names a mounted file with the address and the token", func() {
		in := cliInput{files: map[string]string{
			"ff3.yaml": "url: " + shared.networkURL + "\ntoken: " + shared.token + "\n",
		}}

		res := s.env.program.run(s.T(), s.env.network, in, "--config", s.inputPath("ff3.yaml"), "about", "get-current-user")

		s.Equal("e2e@example.com", s.str(s.requireJSON(res), "data", "attributes", "email"))
	})
}

func (s *ImageSuite) TestInterrupt() {
	shared := s.env.shared

	s.Run("batch interrupted while it waits for input keeps the printed line and exits 1", func() {
		opts := containerOptions{network: s.env.network, env: shared.cliEnv(shared.networkURL), stdin: "{}\n"}
		res := interruptContainer(s.T(), setting(s.T(), envCLIImage), opts, "about", "get", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 1, res.stdout)
		s.Equal("ok", lines[0].Result)
		s.Regexp(`(?m)^error: batch interrupted: the remaining input was not read$`, res.stderr)
	})
}

func (s *ImageSuite) TestReadOnly() {
	shared := s.env.shared
	line := readOnlyLine("categories store")

	s.Run("--read-only refuses a command that changes something, and nothing is created", func() {
		name := newCategoryName()

		s.requireUsage(s.runWith(shared, cliInput{stdin: `{"name":"` + name + `"}`}, readOnlyFlag, "categories", "store"),
			line)
		s.Zero(s.categories(name))
	})
}
