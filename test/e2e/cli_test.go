//go:build e2e

package e2e_test

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type CLISuite struct {
	suite.Suite
}

func (s *CLISuite) SetupSuite() {
	requireImage(s.T(), envCLIImage)
}

// run executes the CLI image once with standard input empty and the environment variables env set in the container,
// and removes the container afterwards.
func (s *CLISuite) run(env map[string]string, args ...string) dockerResult {
	s.T().Helper()

	return runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{env: env}, args...)
}

// requireNoValue requires exit code 2 and the error line as the only output, without the values that the test cases
// give.
func (s *CLISuite) requireNoValue(res dockerResult, line string) {
	s.T().Helper()

	s.Equal(2, res.exitCode)
	s.Empty(res.stdout)
	s.Equal("error: "+line+"\n", res.stderr)
	s.NotContains(res.stderr, "SECRET")
	s.NotContains(res.stderr, "PASS")
}

func (s *CLISuite) TestCommands() {
	s.Run("version prints the version line and exits 0", func() {
		res := s.run(nil, "version")

		s.Equal(0, res.exitCode, res.stderr)
		s.Regexp(`^ff3 \S+ \(commit \S+\)\n$`, res.stdout)
	})

	s.Run("version --short prints the version only", func() {
		res := s.run(nil, "version", "--short")

		s.Equal(0, res.exitCode, res.stderr)
		s.Regexp(`^\S+\n$`, res.stdout)
	})

	s.Run("licenses prints the project license, the upstream notice and the third-party notices", func() {
		res := s.run(nil, "licenses")

		s.Equal(0, res.exitCode, res.stderr)
		s.Empty(res.stderr)
		for _, text := range []string{
			"Copyright (c) 2026 mspoeri",
			"SPDX-License-Identifier: AGPL-3.0-only",
			"https://github.com/mspoeri/fireflyiii-cli",
			"https://github.com/firefly-iii/api-docs",
			"GNU AFFERO GENERAL PUBLIC LICENSE",
			"Copyright 2009 The Go Authors.",
			"github.com/apapsch/go-jsonmerge/v2",
			"github.com/google/uuid",
			"github.com/oapi-codegen/oapi-codegen/v2",
			"github.com/oapi-codegen/runtime",
			"go.yaml.in/yaml/v3",
		} {
			s.Contains(res.stdout, text)
		}
	})

	s.Run("help exits 0 and lists the commands", func() {
		res := s.run(nil, "help")

		s.Equal(0, res.exitCode, res.stderr)
		s.Contains(res.stdout, "Usage: ff3")
		s.Contains(res.stdout, "version")
		s.Contains(res.stdout, "licenses")
	})

	s.Run("help lists --read-only with its environment variable", func() {
		res := s.run(nil, "help")

		s.Equal(0, res.exitCode, res.stderr)
		s.Regexp(`(?m)^  --read-only\n.*\[env FIREFLY_READ_ONLY\]$`, res.stdout)
	})

	s.Run("an unknown command is a usage error with exit code 2", func() {
		res := s.run(nil, "nope")

		s.Equal(2, res.exitCode)
		s.Contains(res.stderr, "nope")
	})

	for line, args := range map[string][]string{
		`accounts list: unexpected argument "--token="; global flags go before the command, see 'ff3 help'`: {
			"accounts", "list", "--batch", "in.ndjson", "--token=SECRET",
		},
		`accounts get: unexpected argument "--token="; global flags go before the command, see 'ff3 help'`: {
			"accounts", "get", "42", "--token=SECRET",
		},
		`accounts get: unexpected argument "--url="; global flags go before the command, see 'ff3 help'`: {
			"accounts", "get", "42", "--url=http://u:PASS@host",
		},
		`accounts get: unexpected argument "--token"; global flags go before the command, see 'ff3 help'`: {
			"accounts", "get", "42", "--token", "SECRET",
		},
		`categories store: unexpected argument "--token"; global flags go before the command, see 'ff3 help'`: {
			"categories", "store", "in.json", "--token", "SECRET",
		},
		`unknown command "accounts --token=", see 'ff3 help accounts'`: {"accounts", "--token=SECRET", "get", "42"},
		`unknown command "--token=", see 'ff3 help'`:                   {"help", "--token=SECRET"},
		`unknown command "accounts --token", see 'ff3 help accounts'`:  {"accounts", "--token SECRET", "get", "42"},
	} {
		s.Run("a usage error does not show the value of a flag: "+line, func() {
			s.requireNoValue(s.run(nil, args...), "usage error: "+line)
		})
	}

	s.Run("a usage error does not show a flag with its value as the value of another one", func() {
		// ff3 needs an address and a token before it reads the value, but sends nothing.
		res := s.run(map[string]string{"FIREFLY_URL": "http://localhost", "FIREFLY_TOKEN": "unused"},
			"accounts", "list", "--limit", "--token SECRET")

		s.requireNoValue(res, `usage error: accounts list: --limit: invalid value "--token", expected integer`)
	})

	s.Run("a usage error does not show the value of a flag in place of the command, after --", func() {
		s.requireNoValue(s.run(nil, "--", "--token=SECRET"),
			`usage error: unknown command "--token=", see 'ff3 help'`)
	})

	for line, args := range map[string][]string{
		"load configuration: invalid flag: bad flag syntax: ---token=": {"---token=SECRET", "accounts", "get", "42"},
		"invalid flag: bad flag syntax: ---token=":                     {"accounts", "get", "---token=SECRET", "42"},
	} {
		s.Run("an error about the syntax of a flag does not show its value: "+line, func() {
			s.requireNoValue(s.run(nil, args...), line)
		})
	}

	for line, args := range map[string][]string{
		"load configuration: invalid flag: flag provided but not defined: -token": {"--token SECRET", "accounts", "list"},
		`load configuration: invalid flag: invalid value "--token" for flag -timeout: parse error`: {
			"--timeout", "--token SECRET", "accounts", "list",
		},
		"invalid flag: flag provided but not defined: -token": {"accounts", "get", "--token\tSECRET"},
	} {
		s.Run("an error about an unknown flag does not show what follows in the same argument: "+line, func() {
			s.requireNoValue(s.run(nil, args...), line)
		})
	}

	s.Run("no command is a usage error with exit code 2", func() {
		res := s.run(nil)

		s.Equal(2, res.exitCode)
	})

	s.Run("debug logs go to stderr only", func() {
		res := s.run(nil, "--log-level", "debug", "version", "--short")

		s.Equal(0, res.exitCode, res.stderr)
		s.Regexp(`^\S+\n$`, res.stdout)
		s.Contains(res.stderr, "run command")
	})

	s.Run("settings come from FIREFLY_ environment variables", func() {
		res := s.run(nil, "version")
		short := s.run(map[string]string{"FIREFLY_VERSION_SHORT": "true"}, "version")

		s.Equal(0, short.exitCode, short.stderr)
		s.Regexp(`^\S+\n$`, short.stdout)
		s.NotEqual(res.stdout, short.stdout)
	})
}

func (s *CLISuite) TestImage() {
	s.Run("the image is configured to run as a non-root user", func() {
		user := mustDocker(s.T(), "image", "inspect", "-f", "{{.Config.User}}", image(s.T(), envCLIImage))

		s.Equal(nonRootUser, user)
	})
}

func TestCLISuite(t *testing.T) {
	suite.Run(t, new(CLISuite))
}
