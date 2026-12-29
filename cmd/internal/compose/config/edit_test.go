//go:build unit

package config_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
)

type EditSuite struct {
	suite.Suite
}

func (s *EditSuite) TestEditConnection() {
	for name, tc := range map[string]struct{ old, want string }{
		"no file":    {"", "---\nurl: https://new\ntoken: keychain\n"},
		"blank file": {"\n \n", "---\nurl: https://new\ntoken: keychain\n"},
		"only the start of a document": {
			"---\n# mine\n", "---\n# mine\nurl: https://new\ntoken: keychain\n",
		},
		"only comments, without a line break at the end": {
			"# mine\n\n# two", "# mine\n\n# two\nurl: https://new\ntoken: keychain\n",
		},
		"other settings, their order and the comments stay": {
			"# top\ntimeout: 1m # long\nurl: https://old   # home\n# secret\ntoken: \"old\" # mine\nread-only: yes\n" +
				"version:\n    short: true\n# end\n",
			"---\n# top\ntimeout: 1m # long\nurl: https://new # home\n# secret\ntoken: keychain # mine\nread-only: yes\n" +
				"version:\n  short: true\n# end\n",
		},
		"comments behind blank lines stay": {
			"---\n# top\n\nurl: a\ntoken: b\n\n# end\n",
			"---\n# top\nurl: https://new\ntoken: keychain\n\n# end\n",
		},
		"missing settings are added": {
			"timeout: 1m\n", "---\ntimeout: 1m\nurl: https://new\ntoken: keychain\n",
		},
		"braces stay":           {"{url: a, token: b}\n", "---\n{url: 'https://new', token: keychain}\n"},
		"a number becomes text": {"token: 123\nurl: a\n", "---\ntoken: keychain\nurl: https://new\n"},
		"an anchor that nothing refers to goes": {
			"url: &u a\ntoken: b\n", "---\nurl: https://new\ntoken: keychain\n",
		},
		"an alias of one to the other is replaced": {
			"url: &u a\ntoken: *u\n", "---\nurl: https://new\ntoken: keychain\n",
		},
		"an alias is replaced": {
			"log-format: &f text\nurl: a\ntoken: *f\n", "---\nlog-format: &f text\nurl: https://new\ntoken: keychain\n",
		},
	} {
		s.Run(name, func() {
			got, err := config.EditConnection([]byte(tc.old), "https://new", "keychain")

			s.Require().NoError(err)
			s.Equal(tc.want, string(got))
		})
	}

	s.Run("a token that looks like another type stays a text", func() {
		for _, token := range []string{"123", "true", "null", "a: b # c", "- x", "\"q'"} {
			got, err := config.EditConnection(nil, "https://new", token)
			s.Require().NoError(err)

			cfg, err := config.LoadCLI([]string{"--config", "f"}, config.Sources{
				LookupEnv: func(string) (string, bool) { return "", false },
				ReadFile:  func(string) ([]byte, error) { return got, nil },
			})

			s.Require().NoError(err)
			s.Equal(token, cfg.Firefly.Token)
			s.Equal("https://new", cfg.Firefly.URL)
		}
	})
}

// TestTrial covers that an edit without values, by which init checks a file at the start, refuses the same files.
func (s *EditSuite) TestTrial() {
	for _, old := range []string{"", "# mine\n", "url: a\ntoken: b\n", "log-format: &f text\ntoken: *f\n"} {
		_, err := config.EditConnection([]byte(old), "", "")

		s.Require().NoError(err, old)
	}
	_, err := config.EditConnection([]byte("url: &u info\nlog-level: *u\n"), "", "")
	s.Require().EqualError(err, "another line refers to url or token by an alias")
}

func (s *EditSuite) TestErrors() {
	for name, tc := range map[string]struct{ old, want string }{
		"another line refers to the old value": {
			"url: &u info\nlog-level: *u\n", "another line refers to url or token by an alias",
		},
		"a part of another line refers to the old token": {
			"token: &t yes\nversion:\n  short: *t\n", "another line refers to url or token by an alias",
		},
		"no YAML":                          {"url: [\n", "parse: "},
		"a list":                           {"- url\n", "it is not a list of settings"},
		"a text behind which nothing fits": {"null\n", "check the result: "},
	} {
		s.Run(name, func() {
			got, err := config.EditConnection([]byte(tc.old), "https://new", "TOKEN")

			s.Require().ErrorContains(err, tc.want)
			s.NotContains(err.Error(), "TOKEN")
			s.Empty(got)
		})
	}
}

func TestEdit(t *testing.T) {
	suite.Run(t, new(EditSuite))
}
