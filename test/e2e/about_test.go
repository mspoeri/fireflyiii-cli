//go:build e2e

package e2e_test

import (
	"fmt"
	"regexp"
)

// AboutSuite covers the about group. It only reads, so every test runs on the shared instance. The cases of the
// error mapping that need no particular object (wrong token, no token, no server, usage errors) live here too.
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

	s.Run("a wrong token is unauthorized and hints at FIREFLY_TOKEN", func() {
		res := s.runWith(shared, cliInput{env: map[string]string{"FIREFLY_TOKEN": "wrong"}}, "about", "get")

		s.requireFailure(res, 1, `(?m)^error: firefly api: unauthorized: Unauthenticated\.; check FIREFLY_TOKEN$`)
	})

	s.Run("an empty token is a configuration error with exit code 2", func() {
		res := s.runWith(shared, cliInput{env: map[string]string{"FIREFLY_TOKEN": ""}}, "about", "get")

		s.requireUsage(res, "error: invalid configuration: firefly not configured: token is empty; "+
			"set FIREFLY_TOKEN or --token")
	})

	s.Run("an empty URL is a configuration error with exit code 2", func() {
		res := s.runWith(shared, cliInput{env: map[string]string{"FIREFLY_URL": ""}}, "about", "get")

		s.requireUsage(res, "error: invalid configuration: firefly not configured: url is empty; set FIREFLY_URL or --url")
	})

	// The message does not repeat the URL, which could hold credentials.
	s.Run("a URL with a query is a configuration error with exit code 2 that does not print the URL", func() {
		url := shared.cliEnv()["FIREFLY_URL"] + "?key=e2e-hidden"
		res := s.runWith(shared, cliInput{env: map[string]string{"FIREFLY_URL": url}}, "about", "get")

		s.requireUsage(res, "error: invalid configuration: firefly not configured: url contains a query or a fragment; "+
			"set FIREFLY_URL or --url without it")
		s.NotContains(res.stderr, "e2e-hidden")
	})

	s.Run("a negative timeout is a configuration error with exit code 2", func() {
		res := s.runWith(shared, cliInput{env: map[string]string{"FIREFLY_TIMEOUT": "-1s"}}, "about", "get")

		s.requireUsage(res, "error: invalid configuration: firefly not configured: timeout is negative; "+
			"set FIREFLY_TIMEOUT or --timeout (0 for no limit)")
	})

	s.Run("an unreachable server is a transport error", func() {
		url := "http://" + randomSuffix() + ".invalid:8080"
		res := s.runWith(shared, cliInput{env: map[string]string{"FIREFLY_URL": url}}, "about", "get")

		s.requireFailure(res, 1, `(?m)^error: transport: `)
	})

	s.Run("an extra positional argument is a usage error with exit code 2", func() {
		s.requireUsage(s.run(shared, "about", "get", "extra"),
			`error: usage error: about get: unexpected argument "extra", see 'firefly help about get'`)
	})

	s.Run("an unknown operation flag is an invalid flag with exit code 2", func() {
		s.requireUsage(s.run(shared, "about", "get", "--bogus"), "error: invalid flag: flag provided but not defined: -bogus")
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
		// The reason only: no "invalid request:" prefix and no input name (section 7).
		s.Contains(lines[1].Error, "bogus")
		s.NotContains(lines[1].Error, "invalid request")
		s.NotRegexp(`^-: `, lines[1].Error)
		s.Empty(lines[1].Body)
	})

	s.Run("batch interrupted while it waits for input keeps the printed line and exits 1", func() {
		res := interruptContainer(s.T(), image(s.T(), envCLIImage),
			containerOptions{network: s.env.network, env: shared.cliEnv(), stdin: "{}\n"}, "about", "get", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 1, res.stdout)
		s.Equal("ok", lines[0].Result)
		s.Regexp(`(?m)^error: batch interrupted: the remaining input was not read$`, res.stderr)
	})
}

// TestLoginPage covers a FIREFLY_URL that leads to another web server, which answers every request with 200 and a web
// page. No operation returns a web page, so all of them fail: also the downloads and exports, whose answers are not
// JSON, and `configuration get`, for which the spec declares a second format. That these print the answers of
// Firefly III is covered by their own groups.
func (s *AboutSuite) TestLoginPage() {
	shared := s.env.shared
	page := map[string]string{"FIREFLY_URL": s.env.loginPage(s.T())}
	const reason = "the server answered in a format this command does not return (for example a web page); " +
		"check FIREFLY_URL"

	for name, tc := range map[string]struct {
		stdin string
		args  []string
	}{
		"a read":                        {args: []string{"about", "get"}},
		"a write with a JSON body":      {stdin: `{"name":"e2e"}`, args: []string{"categories", "store"}},
		"an operation without a result": {args: []string{"accounts", "delete", unknownID}},
		"a download":                    {args: []string{"attachments", "download", unknownID}},
		"an export":                     {args: []string{"data", "export-tags"}},
		"configuration get":             {args: []string{"configuration", "get"}},
	} {
		s.Run(name+" fails with exit code 1 and prints nothing on stdout", func() {
			res := s.runWith(shared, cliInput{stdin: tc.stdin, env: page}, tc.args...)

			s.requireFailure(res, 1, `(?m)^error: firefly api: unexpected response: `+regexp.QuoteMeta(reason)+`$`)
		})
	}

	s.Run("batch reports every line as failed and goes on", func() {
		res := s.runWith(shared, cliInput{stdin: "{}\n{}\n", env: page}, "about", "get", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 2, res.stdout)
		for _, line := range lines {
			s.Equal("failed", line.Result)
			s.Equal("unexpected", line.Kind)
			s.Equal(reason, line.Error)
			s.Empty(line.Body)
		}
	})
}

// TestTimeout covers the timeout from its three sources: the flag, the environment variable and the config file.
func (s *AboutSuite) TestTimeout() {
	shared := s.env.shared
	const (
		config = "config.yaml"
		hint   = "give a unit, for example 30s or 2m"
	)

	for source, tc := range map[string]struct {
		run func(value string) dockerResult
		// problem is the message about the value %q, up to the hint.
		problem string
	}{
		"the flag": {
			run: func(value string) dockerResult {
				return s.run(shared, "--timeout", value, "about", "get")
			},
			problem: `invalid flag: invalid value %q for flag -timeout: missing unit; `,
		},
		"the environment": {
			run: func(value string) dockerResult {
				return s.runWith(shared, cliInput{env: map[string]string{"FIREFLY_TIMEOUT": value}}, "about", "get")
			},
			problem: `invalid value: env FIREFLY_TIMEOUT: %q: missing unit; `,
		},
		"the config file": {
			run: func(value string) dockerResult {
				return s.runWith(shared, cliInput{files: map[string]string{config: "timeout: " + value + "\n"}},
					"--config", inputPath(config), "about", "get")
			},
			problem: "config file " + inputPath(config) + ": invalid value: timeout: %q: missing unit; ",
		},
	} {
		for _, value := range []string{"5", "1m30"} {
			s.Run("the timeout "+value+" from "+source+" is a configuration error that asks for a unit", func() {
				s.requireUsage(tc.run(value), "error: load configuration: "+fmt.Sprintf(tc.problem, value)+hint)
			})
		}

		s.Run("a bare timeout of 0 from "+source+" sets no limit", func() {
			s.Equal("pgsql", s.str(s.requireJSON(tc.run("0")), "data", "driver"))
		})
	}
}

func (s *AboutSuite) TestGetCurrentUser() {
	s.Run("get-current-user prints the owner of the token", func() {
		user := s.requireJSON(s.run(s.env.shared, "about", "get-current-user"))

		s.Equal("users", s.str(user, "data", "type"))
		s.Equal("e2e@example.com", s.str(user, "data", "attributes", "email"))
	})
}

func (s *AboutSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help about lists the verbs of the group", func() {
		res := s.run(shared, "help", "about")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Contains(res.stdout, "get-current-user")
	})

	s.Run("about -h prints the same help", func() {
		res := s.run(shared, "about", "-h")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Contains(res.stdout, "get-current-user")
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "about", "nope"),
			`error: usage error: unknown command "about nope", see 'firefly help about'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "about"), "error: usage error: no command given, see 'firefly help about'")
	})
}
