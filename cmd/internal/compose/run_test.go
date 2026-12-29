//go:build unit

package compose_test

import (
	"bytes"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/exitcode"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
)

const cfgPath = "/a.yaml"

type RunCLISuite struct {
	suite.Suite
}

func (s *RunCLISuite) run(args []string, vars, files map[string]string) (string, error) {
	s.T().Helper()
	stdout, _, err := s.runIO(args, vars, files, "")

	return stdout, err
}

// runIO runs the CLI with the given standard input and returns stdout and stderr.
func (s *RunCLISuite) runIO(
	args []string, vars, files map[string]string, stdin string,
) (string, string, error) {
	s.T().Helper()
	var stdout, stderr bytes.Buffer
	err := compose.RunCLI(s.T().Context(), &compose.CLIProcess{
		Args:  args,
		Stdin: strings.NewReader(stdin),
		OpenFile: func(name string) (io.ReadCloser, error) {
			content, ok := files[name]
			if !ok {
				return nil, os.ErrNotExist
			}

			return io.NopCloser(strings.NewReader(content)), nil
		},
		StatFile: func(name string) (fs.FileInfo, error) { return fstest.MapFS{name: {}}.Stat(name) },
		LookupEnv: func(key string) (string, bool) {
			v, ok := vars[key]

			return v, ok
		},
		ReadFile: func(path string) ([]byte, error) {
			content, ok := files[path]
			if !ok {
				return nil, os.ErrNotExist
			}

			return []byte(content), nil
		},
		Stdout: &stdout,
		Stderr: &stderr,
	})

	return stdout.String(), stderr.String(), err
}

func (s *RunCLISuite) TestRunCLI() {
	s.Run("runs the version command", func() {
		out, err := s.run([]string{"version"}, nil, nil)

		s.Require().NoError(err)
		s.Contains(out, "ff3 ")
	})

	s.Run("version settings reach the command from every source", func() {
		for name, in := range map[string]struct {
			args  []string
			vars  map[string]string
			files map[string]string
		}{
			"flag": {args: []string{"version", "--short"}},
			"env":  {args: []string{"version"}, vars: map[string]string{"FIREFLY_VERSION_SHORT": "true"}},
			"file": {
				args:  []string{"--config", cfgPath, "version"},
				files: map[string]string{cfgPath: "version:\n  short: true\n"},
			},
		} {
			out, err := s.run(in.args, in.vars, in.files)

			s.Require().NoError(err, name)
			s.NotContains(out, "ff3 ", name)
		}
	})

	s.Run("help lists the composed commands and the global flags", func() {
		out, err := s.run([]string{"help"}, nil, nil)

		s.Require().NoError(err)
		s.Contains(out, "version")
		s.Contains(out, "\n  init ")
		s.Contains(out, "Global flags:")
		s.Contains(out, "[env FIREFLY_LOG_LEVEL]")
	})

	s.Run("every help flag shows the same help", func() {
		plain, err := s.run([]string{"help"}, nil, nil)
		s.Require().NoError(err)

		for _, args := range [][]string{{"-h"}, {"--help"}, {"help", "-h"}, {"help", "--help"}, {"help", "-help"}} {
			viaFlag, err := s.run(args, nil, nil)
			s.Require().NoError(err, args)

			s.Equal(plain, viaFlag, args)
		}
	})

	s.Run("init needs a terminal, and its help names the dry run", func() {
		_, err := s.run([]string{"init"}, nil, nil)
		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Require().ErrorContains(err, "init: needs a terminal")

		out, err := s.run([]string{"help", "init"}, nil, nil)

		s.Require().NoError(err)
		s.Contains(out, "Usage: ff3 [global flags] init [flags]\n")
		s.Contains(out, "\nFlags:\n  --dry-run\n")
	})

	s.Run("command -h shows the command help with its environment variable", func() {
		out, err := s.run([]string{"version", "-h"}, nil, nil)

		s.Require().NoError(err)
		s.Contains(out, "--short")
		s.Contains(out, "[env FIREFLY_VERSION_SHORT]")
	})

	s.Run("debug logs go to stderr and keep stdout to the command output", func() {
		stdout, stderr, err := s.runIO([]string{"--log-level", "debug", "version", "--short"}, nil, nil, "")

		s.Require().NoError(err)
		s.Regexp(`^\S+\n$`, stdout)
		s.Contains(stderr, "msg=\"run command\" command=version")
	})

	s.Run("the default log level hides debug logs", func() {
		_, stderr, err := s.runIO([]string{"version"}, nil, nil, "")

		s.Require().NoError(err)
		s.Empty(stderr)
	})

	s.Run("usage errors map to exit code 2", func() {
		for name, args := range map[string][]string{
			"no command":      nil,
			"unknown command": {"nope"},
			"unknown flag":    {"--nope", "version"},
		} {
			_, err := s.run(args, nil, nil)

			s.Require().ErrorIs(err, apperror.ErrUsage, name)
			s.Equal(2, exitcode.Of(err), name)
		}
	})

	s.Run("the value of a flag in place of the command is not shown, also behind --", func() {
		_, err := s.run([]string{"--", "--token=SECRET"}, nil, nil)

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Require().EqualError(err, `usage error: unknown command "--token=", see 'ff3 help'`)
	})

	s.Run("licenses prints the notice, the license and the ones of other authors", func() {
		out, err := s.run([]string{"licenses"}, nil, nil)

		s.Require().NoError(err)
		for _, text := range []string{
			"Copyright (c) 2026 mspoeri",
			"SPDX-License-Identifier: AGPL-3.0-only",
			"https://github.com/mspoeri/fireflyiii-cli",
			"https://github.com/firefly-iii/api-docs",
			"GNU AFFERO GENERAL PUBLIC LICENSE",
			"Copyright 2009 The Go Authors.",
			"\nthird_party/github.com/apapsch/go-jsonmerge/v2/LICENSE\n",
			"\nthird_party/github.com/google/uuid/LICENSE\n",
			// The generator is no module of the program, so only this test misses its license.
			"\nthird_party/github.com/oapi-codegen/oapi-codegen/v2/LICENSE\n",
			"\nthird_party/github.com/oapi-codegen/runtime/LICENSE\n",
			"\nthird_party/go.yaml.in/yaml/v3/LICENSE\n",
		} {
			s.Contains(out, text)
		}
	})

	s.Run("invalid log level is a usage error", func() {
		_, err := s.run([]string{"--log-level", "loud", "version"}, nil, nil)

		s.Require().ErrorIs(err, apperror.ErrInvalidValue)
	})
}

// TestOperations covers what every enabled operation of the Firefly III API has in common.
func (s *RunCLISuite) TestOperations() {
	operations := compose.FireflyAdapter(slog.New(slog.DiscardHandler), config.Firefly{}).Operations()
	s.Require().NotEmpty(operations)
	specs := append(handler.FireflySpecs(operations), handler.ToolSpecs()...)
	for i := range specs {
		spec := &specs[i]
		s.Run(spec.Group+" "+spec.Verb, func() {
			help, err := s.run([]string{"help", spec.Group, spec.Verb}, nil, nil)
			s.Require().NoError(err)
			s.Contains(help, "Usage: ff3 [global flags] "+spec.Group+" "+spec.Verb+" [flags]")
			s.Contains(help, "\n\n"+spec.Summary+"\n")

			viaFlag, err := s.run([]string{spec.Group, spec.Verb, "-h"}, nil, nil)
			s.Require().NoError(err)
			s.Equal(help, viaFlag)

			group, err := s.run([]string{"help", spec.Group}, nil, nil)
			s.Require().NoError(err)
			s.Contains(group, "\n  "+spec.Verb+" ")

			_, err = s.run([]string{spec.Group, spec.Verb, "--no-such-flag"}, nil, nil)
			s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
		})
	}
}

// TestBadJSON covers JSON that must not be sent, through all layers: the mistakes of the JSON text are reported before
// those that depend on the type of the body, for a single call and for the body of a batch line alike.
func (s *RunCLISuite) TestBadJSON() {
	for name, in := range map[string]struct {
		args []string
		path string // the arguments, for the batch line
		body string
		want string
	}{
		"duplicate before unknown field": {
			[]string{"accounts", "update", "1"}, `{"id":1}`, `{"foo":1,"foo":2,"bar":1}`, "duplicate fields: foo",
		},
		"duplicate before missing field": {
			[]string{"users", "update", "1"}, `{"id":1}`, `{"email":"a","email":"b"}`, "duplicate fields: email",
		},
		"duplicate before wrong type": {
			[]string{"accounts", "update", "1"}, `{"id":1}`, `{"name":1,"name":"x"}`, "duplicate fields: name",
		},
		"duplicate before wrong type of the body": {
			[]string{"accounts", "update", "1"}, `{"id":1}`, `[{"a":1,"a":2}]`, "duplicate fields: [0].a",
		},
		"duplicate before invalid enum value": {
			[]string{"accounts", "update", "1"},
			`{"id":1}`, `{"account_role":"x","account_role":"x"}`,
			"duplicate fields: account_role",
		},
		"duplicate in a value of several types": {
			[]string{"preferences", "store"}, `{}`, `{"name":"x","data":{"a":1,"a":2}}`, "duplicate fields: data.a",
		},
		"duplicate key of a map": {
			[]string{"exchange-rates", "store-by-pair", "EUR", "USD"},
			`{"from":"EUR","to":"USD"}`,
			`{"2026-04-01":"1","2026-04-01":"2"}`, "duplicate fields: 2026-04-01",
		},
		"unknown field": {[]string{"accounts", "update", "1"}, `{"id":1}`, `{"foo":1}`, "unknown fields: foo"},
		"wrong type": {
			[]string{"accounts", "update", "1"}, `{"id":1}`, " {\"name\":1}\t", "name: expected string, got number",
		},
		"null": {[]string{"accounts", "update", "1"}, `{"id":1}`, `null`, "expected object, got null"},
	} {
		s.Run(name, func() {
			_, err := s.runBody(in.body, in.args...)
			s.Require().ErrorIs(err, apperror.ErrUsage)
			s.Require().EqualError(err, "usage error: -: invalid request: "+in.want)

			out, err := s.runBody(`{"path":`+in.path+`,"body":`+in.body+`}`, in.args[0], in.args[1], "--batch")
			s.Require().Error(err)
			s.Equal(`{"input":"-","line":1,"result":"invalid","kind":"invalid-request","error":"`+in.want+"\"}\n", out)
		})
	}

	for name, in := range map[string]struct{ verb, line, want string }{
		"no body for a command that needs one": {"store", `{}`, "no JSON value"},
		"a body for a command that takes none": {"list", `{"body":{"a":1,"a":2}}`, "the operation takes no body"},
	} {
		s.Run("a batch line with "+name, func() {
			out, err := s.runBody(in.line, "accounts", in.verb, "--batch")

			s.Require().Error(err)
			s.Equal(`{"input":"-","line":1,"result":"invalid","kind":"invalid-request","error":"`+in.want+"\"}\n", out)
		})
	}
}

// runBody runs a command with the given standard input and returns stdout. Nothing listens at the address.
func (s *RunCLISuite) runBody(stdin string, args ...string) (string, error) {
	s.T().Helper()
	settings := map[string]string{"FIREFLY_URL": "http://127.0.0.1:1", "FIREFLY_TOKEN": "t"}
	stdout, _, err := s.runIO(args, settings, nil, stdin)

	return stdout, err
}

func (s *RunCLISuite) TestUnusableSettings() {
	const address, token = "http://firefly.test", "t"
	for name, in := range map[string]struct {
		vars map[string]string
		want string
	}{
		"nothing set": {nil, "token is empty; run 'ff3 init', or set FIREFLY_TOKEN or --token"},
		"no address": {
			map[string]string{"FIREFLY_TOKEN": token}, "url is empty; run 'ff3 init', or set FIREFLY_URL or --url",
		},
		"line break in the token": {
			map[string]string{"FIREFLY_URL": address, "FIREFLY_TOKEN": token + "\n"},
			"token contains a line break or another invalid character",
		},
		"negative timeout": {
			map[string]string{"FIREFLY_URL": address, "FIREFLY_TOKEN": token, "FIREFLY_TIMEOUT": "-1s"},
			"timeout is negative; set FIREFLY_TIMEOUT or --timeout (0 for no limit)",
		},
		"another scheme": {
			map[string]string{"FIREFLY_URL": "ftp://firefly.test", "FIREFLY_TOKEN": token},
			"url is not an http or https URL; set FIREFLY_URL or --url",
		},
		"query in the address": {
			map[string]string{"FIREFLY_URL": address + "?a=b", "FIREFLY_TOKEN": token},
			"url contains a query or a fragment; set FIREFLY_URL or --url without it",
		},
	} {
		_, err := s.run([]string{"about", "get"}, in.vars, nil)

		s.Require().ErrorIs(err, apperror.ErrConfig, name)
		s.Require().EqualError(err, "invalid configuration: firefly not configured: "+in.want, name)
	}
}

func TestRun(t *testing.T) {
	suite.Run(t, new(RunCLISuite))
}
