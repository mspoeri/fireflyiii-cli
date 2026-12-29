//go:build unit

package config_test

import (
	"bytes"
	"flag"
	"slices"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

// operationSpecs has one operation per shape of a command line.
func operationSpecs() []cli.OperationSpec {
	return []cli.OperationSpec{
		{
			Group: "accounts", Verb: "list", Summary: "List all accounts.",
			Params: []cli.ParamSpec{
				{Flag: "limit", Name: "limit", Kind: cli.ParamString, Type: "integer", Usage: "Items per page."},
				{Flag: "active", Name: "active", Kind: cli.ParamBool, Type: "boolean"},
				{Flag: "type", Name: "type", Kind: cli.ParamString, Type: "string", Enum: []string{"all", "asset"}},
			},
			BatchExample: `{"query":{"limit":10}}`,
		},
		{
			Group: "accounts", Verb: "update", Summary: "Update existing account.",
			Args: []cli.ArgSpec{{Name: "id", Usage: "The ID of the account."}},
			Body: cli.BodyJSON, BodyFields: []string{"active", "name"},
			BodyRequired: []string{"name"}, BatchExample: `{"path":{"id":"1"},"body":{"name":"x"}}`,
			Changes: true,
		},
		{
			Group: "accounts", Verb: "write", Summary: "No real operation: a JSON body, a flag and bytes as its answer.",
			Params: []cli.ParamSpec{{Flag: "limit", Name: "limit", Type: "integer", Required: true}},
			Body:   cli.BodyJSON, BytesOnly: true,
		},
		{
			Group: "attachments", Verb: "upload", Summary: "Upload an attachment.",
			Args: []cli.ArgSpec{{Name: "id"}}, Body: cli.BodyBinary,
			Changes: true,
		},
		{
			Group: "insight", Verb: "asset", Summary: "Insight.",
			Params: []cli.ParamSpec{
				{Flag: "start", Name: "start", Type: "string", Required: true, Usage: "First day."},
				{Flag: "end", Name: "end", Type: "string", Required: true},
				{Flag: "accounts", Name: "accounts[]", Kind: cli.ParamList, Type: "integer", Usage: "The accounts."},
				{Flag: "search-limit", Name: "search_limit", Type: "string", Enum: []string{"a", "b"}},
			},
			BatchExample: `{"query":{"start":"a<b","end":"c"}}`,
		},
		{
			Group: "tags", Verb: "list", Summary: "List all tags.", Args: []cli.ArgSpec{{Name: "id"}},
			Params: []cli.ParamSpec{
				{Flag: "limit", Name: "limit", Type: "integer"}, {Flag: "page", Name: "page", Type: "integer"},
			},
			Paged: true,
		},
		{
			Group: "data", Verb: "destroy", Summary: "Destroy data.",
			Params: []cli.ParamSpec{{
				Flag: "objects", Name: "objects", Type: "string", Required: true, Usage: "What.",
			}},
			BatchExample: `{"query":{"objects":"tags"}}`,
			Changes:      true, Confirm: true,
		},
		{
			Group: "tools", Verb: "join", Summary: "Join two things.",
			Args:   []cli.ArgSpec{{Name: "id", Usage: "The first."}, {Name: "id", Usage: "The second."}},
			Params: []cli.ParamSpec{{Flag: "type", Name: "type", Type: "string", Required: true, Usage: "How."}},
			Tool:   true, Changes: true, Example: "--type 'a b' 1 2",
		},
	}
}

type OperationSuite struct {
	suite.Suite
}

func (s *OperationSuite) load(args ...string) (cli.Invocation, error) {
	s.T().Helper()

	return config.LoadOperation(args[0], args[1:], operationSpecs())
}

func (s *OperationSuite) TestInvocation() {
	none := map[string][]string{}
	for name, in := range map[string]struct {
		args []string
		want cli.Invocation
	}{
		"no command group": {[]string{"version", "--bogus"}, cli.Invocation{}},
		"nothing given":    {[]string{"accounts", "list"}, cli.Invocation{Group: "accounts", Verb: "list", Query: none}},
		"a bool needs no value": {
			[]string{"accounts", "list", "--limit=2", "--active"},
			cli.Invocation{Group: "accounts", Verb: "list", Query: map[string][]string{"limit": {"2"}, "active": {"true"}}},
		},
		"a bool passes its text": {
			[]string{"accounts", "list", "--active=false"},
			cli.Invocation{Group: "accounts", Verb: "list", Query: map[string][]string{"active": {"false"}}},
		},
		"a list collects under the API name": {
			[]string{"insight", "asset", "--accounts", "1", "--start", "a", "--accounts", "2", "--end", "b"},
			cli.Invocation{Group: "insight", Verb: "asset", Query: map[string][]string{
				"accounts[]": {"1", "2"}, "start": {"a"}, "end": {"b"},
			}},
		},
		"arguments before inputs": {
			[]string{"accounts", "update", "42", "a.json", "-"},
			cli.Invocation{
				Group: "accounts", Verb: "update", Query: none, Args: []string{"42"}, Inputs: []string{"a.json", "-"},
			},
		},
		"flags after and between the arguments": {
			[]string{"accounts", "update", "42", "--print-fields=false", "b.json", "--dry-run", "a.json"},
			cli.Invocation{
				Group: "accounts", Verb: "update", Query: none, Args: []string{"42"}, Inputs: []string{"b.json", "a.json"},
				DryRun: true,
			},
		},
		"a list keeps the order of its values": {
			[]string{"insight", "asset", "--batch=false", "--accounts", "2", "--start", "a", "--end", "-", "--accounts=1"},
			cli.Invocation{Group: "insight", Verb: "asset", Query: map[string][]string{
				"accounts[]": {"2", "1"}, "start": {"a"}, "end": {"-"},
			}},
		},
		"the value of a flag after an argument": {
			[]string{"accounts", "write", "a", "--limit=--print-fields", "-"},
			cli.Invocation{
				Group: "accounts", Verb: "write", Query: map[string][]string{"limit": {"--print-fields"}},
				Inputs: []string{"a", "-"},
			},
		},
		"stdin before a flag": {
			[]string{"accounts", "update", "42", "-", "--dry-run"},
			cli.Invocation{
				Group: "accounts", Verb: "update", Query: none, Args: []string{"42"}, Inputs: []string{"-"}, DryRun: true,
			},
		},
		"literal after an argument and --": {
			[]string{"accounts", "update", "42", "--dry-run", "--", "--batch", "--", "-"},
			cli.Invocation{
				Group: "accounts", Verb: "update", Query: none, Args: []string{"42"},
				Inputs: []string{"--batch", "--", "-"}, DryRun: true,
			},
		},
		"nothing after --": {
			[]string{"accounts", "update", "42", "--"},
			cli.Invocation{Group: "accounts", Verb: "update", Query: none, Args: []string{"42"}},
		},
		"batch after the file": {
			[]string{"data", "destroy", "a.ndjson", "--batch", "--yes"},
			cli.Invocation{
				Group: "data", Verb: "destroy", Query: none, Inputs: []string{"a.ndjson"}, Batch: true, Yes: true,
			},
		},
		"batch takes an ID for a file": {
			[]string{"accounts", "update", "42", "--batch"},
			cli.Invocation{Group: "accounts", Verb: "update", Query: none, Inputs: []string{"42"}, Batch: true},
		},
		"literal after --": {
			[]string{"accounts", "update", "--", "-x", "--y"},
			cli.Invocation{Group: "accounts", Verb: "update", Query: none, Args: []string{"-x"}, Inputs: []string{"--y"}},
		},
		"batch takes inputs only": {
			[]string{"accounts", "update", "--batch", "a.ndjson"},
			cli.Invocation{Group: "accounts", Verb: "update", Query: none, Inputs: []string{"a.ndjson"}, Batch: true},
		},
		"the fields need no argument and no required flag": {
			[]string{"accounts", "write", "--print-fields"},
			cli.Invocation{Group: "accounts", Verb: "write", Query: none, PrintFields: true},
		},
		"the fields are not asked for": {
			[]string{"accounts", "update", "--print-fields=false", "42"},
			cli.Invocation{Group: "accounts", Verb: "update", Query: none, Args: []string{"42"}},
		},
		"a dry run": {
			[]string{"accounts", "update", "--dry-run", "42"},
			cli.Invocation{Group: "accounts", Verb: "update", Query: none, Args: []string{"42"}, DryRun: true},
		},
		"a dry run of a batch": {
			[]string{"accounts", "update", "--dry-run", "--batch"},
			cli.Invocation{Group: "accounts", Verb: "update", Query: none, Batch: true, DryRun: true},
		},
		"a confirmed command": {
			[]string{"data", "destroy", "--yes", "--objects", "tags"},
			cli.Invocation{Group: "data", Verb: "destroy", Query: map[string][]string{"objects": {"tags"}}, Yes: true},
		},
		"a confirmed batch": {
			[]string{"data", "destroy", "--yes", "--batch"},
			cli.Invocation{Group: "data", Verb: "destroy", Query: none, Batch: true, Yes: true},
		},
		"a dry run needs no confirmation": {
			[]string{"data", "destroy", "--dry-run", "--batch"},
			cli.Invocation{Group: "data", Verb: "destroy", Query: none, Batch: true, DryRun: true},
		},
		"a tool with two arguments of the same name": {
			[]string{"tools", "join", "--dry-run", "--type", "x", "--", "-12", "7"},
			cli.Invocation{
				Group: "tools", Verb: "join", Query: map[string][]string{"type": {"x"}}, Args: []string{"-12", "7"},
				DryRun: true,
			},
		},
		"batch needs no required flag": {
			[]string{"insight", "asset", "--batch"},
			cli.Invocation{Group: "insight", Verb: "asset", Query: none, Batch: true},
		},
	} {
		s.Run(name, func() {
			got, err := s.load(in.args...)

			s.Require().NoError(err)
			if len(got.Args) == 0 {
				got.Args = nil
			}
			if len(got.Inputs) == 0 {
				got.Inputs = nil
			}
			s.Equal(in.want, got)
		})
	}
}

func (s *OperationSuite) TestErrors() {
	for want, args := range map[string][]string{
		"no command given, see 'ff3 help accounts'": {"accounts"},
		"unknown command \"accounts frob\", see 'ff3 help accounts'": {
			"accounts", "frob", "--x",
		},
		"unknown command \"accounts --token=\", see 'ff3 help accounts'": {
			"accounts", "--token=SECRET", "get", "42",
		},
		"unknown command \"accounts --token\", see 'ff3 help accounts'": {
			"accounts", "--token SECRET", "get", "42",
		},
		"accounts update: missing argument <id>, see 'ff3 help accounts update'": {
			"accounts", "update",
		},
		"accounts list: unexpected argument \"x\", see 'ff3 help accounts list'": {
			"accounts", "list", "x",
		},
		"accounts update: unexpected argument \"--token=\"; global flags go before the command, see 'ff3 help'": {
			"accounts", "update", "42", "--token=a",
		},
		"attachments upload: unexpected argument \"b\", see 'ff3 help attachments upload'": {
			"attachments", "upload", "1", "a", "b",
		},
		"attachments upload: --batch not supported, see 'ff3 help attachments upload'": {
			"attachments", "upload", "--batch",
		},
		"tools join: --batch not supported, see 'ff3 help tools join'": {
			"tools", "join", "--batch",
		},
		"insight asset: missing flags --start, --end, see 'ff3 help insight asset'": {
			"insight", "asset",
		},
		"insight asset: missing flag --end, see 'ff3 help insight asset'": {
			"insight", "asset", "--start", "a",
		},
		"insight asset: unexpected argument \"x\", see 'ff3 help insight asset'": {
			"insight", "asset", "x",
		},
		"insight asset: --accounts not supported with --batch, see 'ff3 help insight asset'": {
			"insight", "asset", "--batch", "a", "--accounts", "1",
		},
		"insight asset: --start, --accounts not supported with --batch, see 'ff3 help insight asset'": {
			"insight", "asset", "--batch", "--accounts", "1", "--start", "a",
		},
	} {
		s.Run(want, func() {
			_, err := s.load(args...)

			s.Require().ErrorIs(err, apperror.ErrUsage)
			s.Require().EqualError(err, "usage error: "+want)
		})
	}

	s.Run("a flag value -- does not end the flags", func() {
		_, err := s.load("accounts", "list", "--limit", "--", "-x")
		s.Require().ErrorIs(err, apperror.ErrInvalidFlag)

		inv, err := s.load("accounts", "update", "-", "--dry-run", "--", "--batch")
		s.Require().NoError(err)
		s.Equal([]string{"-"}, inv.Args)
		s.Equal([]string{"--batch"}, inv.Inputs)
		s.False(inv.Batch)

		inv, err = s.load("insight", "asset", "--start", "--", "--end", "b", "--accounts", "1")
		s.Require().NoError(err)
		s.Equal([]string{"--"}, inv.Query["start"])

		inv, err = s.load("tools", "join", "--type", "--", "1", "--dry-run", "2")
		s.Require().NoError(err)
		s.Equal([]string{"--"}, inv.Query["type"])
		s.Equal([]string{"1", "2"}, inv.Args)
		s.True(inv.DryRun)
	})

	s.Run("the name of a switch or a global flag behind a flag is no value", func() {
		for _, value := range []string{
			"--dry-run", "-dry-run", "--yes", "--batch", "--all", "--print-fields", "--token", "-url",
			"--read-only", "--all=true",
			"--dry-run=true", "--dry-run=true x", "-yes=", "--token=SECRET", "-token=SECRET=a", "--token=SECRET a",
			"--help", "-help", "-h", "--h",
		} {
			for _, args := range [][]string{
				{"accounts", "list", "--limit", value, "SECRET"},
				{"accounts", "list", "--type", "all", "--limit", value, "SECRET"},
				{"accounts", "list", "in", "--type", "all", "--limit", value, "SECRET"},
			} {
				_, err := s.load(args...)

				s.Require().ErrorIs(err, apperror.ErrInvalidFlag, args)
				s.Require().EqualError(err, "invalid flag: flag needs an argument: -limit, or write --limit=<value>", args)
			}
		}
		_, err := s.load("insight", "asset", "--accounts", "1", "--accounts", "--batch")
		s.Require().EqualError(err, "invalid flag: flag needs an argument: -accounts, or write --accounts=<value>")
	})

	s.Run("a flag at the end of the line has no value", func() {
		for _, args := range [][]string{
			{"accounts", "list", "--limit"},
			{"accounts", "list", "--type", "all", "--limit"},
			{"tags", "list", "7", "--limit"},
			{"accounts", "write", "a", "--print-fields=false", "b", "--limit"},
		} {
			_, err := s.load(args...)

			s.Require().ErrorIs(err, apperror.ErrInvalidFlag, args)
			s.Require().EqualError(err, "invalid flag: flag needs an argument: -limit", args)
		}
	})

	s.Run("any other text behind a flag is its value", func() {
		for _, value := range []string{
			"dry-run", "---dry-run", "--dry-run-x", "--dry-run-x=true", "---token=a", "--type", "-1", "-", "--", "",
		} {
			inv, err := s.load("accounts", "list", "--limit", value)

			s.Require().NoError(err, value)
			s.Equal([]string{value}, inv.Query["limit"])
		}
		inv, err := s.load("accounts", "list", "--limit=--dry-run")
		s.Require().NoError(err)
		s.Equal([]string{"--dry-run"}, inv.Query["limit"])
	})

	s.Run("a switch or a global flag inside the value of a changing operation is refused", func() {
		for value, name := range map[string]string{
			"tags --dry-run": "--dry-run", "tags\t-yes=true": "-yes", " --help": "--help", "tags --token=SECRET": "--token",
			"--dry-run tags": "--dry-run", "-dry-run\ttags": "-dry-run", "--dry-run\ntags": "--dry-run",
			"--dry-run\u00a0tags": "--dry-run", "--dry-run ": "--dry-run", " --dry-run tags": "--dry-run",
			"\t-dry-run tags": "-dry-run", "\n--yes tags": "--yes", " --dry-run=true tags": "--dry-run",
			"--yes tags": "--yes", "--read-only tags": "--read-only", "--token SECRET": "--token",
			" -token=SECRET tags": "-token", "--dry-run --yes": "--dry-run",
		} {
			for _, before := range [][]string{nil, {"--yes"}, {"--dry-run"}} {
				_, err := s.load(slices.Concat([]string{"data", "destroy"}, before, []string{"--objects", value})...)

				s.Require().EqualError(err, "usage error: data destroy: the flag "+name+" is part of the value of --objects; "+
					"give it separately, or write --objects=<value>, see 'ff3 help data destroy'")
			}

			inv, err := s.load("data", "destroy", "--yes", "--objects="+value)
			s.Require().NoError(err)
			s.Equal([]string{value}, inv.Query["objects"])
		}
	})

	s.Run("a changing operation takes any other text", func() {
		for _, value := range []string{"--dry-run-x tags", "---dry-run tags", "--tags --x", "-- tags", "dry-run tags"} {
			inv, err := s.load("data", "destroy", "--yes", "--objects", value)

			s.Require().NoError(err, value)
			s.Equal([]string{value}, inv.Query["objects"])
		}
	})

	s.Run("a reading operation takes such a value", func() {
		for _, value := range []string{"pay --yes now", "--dry-run cost", "-tag:x foo"} {
			inv, err := s.load("accounts", "list", "--limit", value)

			s.Require().NoError(err)
			s.Equal([]string{value}, inv.Query["limit"])
		}
	})

	s.Run("a switch or a global flag inside an argument is refused", func() {
		for arg, name := range map[string]string{
			"42 --dry-run":         "--dry-run",
			"42 --batch":           "--batch",
			"42 -batch":            "-batch",
			"42\t--print-fields":   "--print-fields",
			"42\u00a0--batch=true": "--batch",
			" --batch":             "--batch",
			"42 --token=SECRET":    "--token",
			"42 --url SECRET":      "--url",
			"42 x --help --batch":  "--help",
			"42 -h":                "-h",
		} {
			for _, args := range [][]string{{arg}, {"42", arg}, {"--batch", arg}} {
				_, err := s.load(append([]string{"accounts", "update"}, args...)...)

				s.Require().ErrorIs(err, apperror.ErrUsage, args)
				s.Require().EqualError(err, "usage error: accounts update: the flag "+name+" is part of another argument; "+
					`give it separately, or write "--" before the arguments, see 'ff3 help accounts update'`)
			}
		}
	})

	s.Run("any other text in an argument is its value", func() {
		for _, args := range [][]string{
			{"42--batch"}, {"a --b"}, {"a - b"}, {"a -- b"}, {"a batch"}, {"a ---batch"}, {"a --batch-x"}, {"--", "42 --batch"},
		} {
			inv, err := s.load(append([]string{"accounts", "update"}, args...)...)

			s.Require().NoError(err, args)
			s.Equal(args[len(args)-1:], inv.Args)
		}
	})

	s.Run("a flag with a bad syntax is shown without its value", func() {
		for _, args := range [][]string{
			{"accounts", "update", "---token=a", "42"},
			{"accounts", "list", "--batch", "--limit", "1", "--limit", "2", "---token=a"},
			{"accounts", "update", "42", "--dry-run", "---token=a", "b"},
		} {
			_, err := s.load(args...)

			s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
			s.Require().EqualError(err, "invalid flag: bad flag syntax: ---token=")
		}

		inv, err := s.load("accounts", "update", "--", "---token=a")
		s.Require().NoError(err)
		s.Equal([]string{"---token=a"}, inv.Args, "after -- it is an argument")
	})

	s.Run("a global flag behind the command gets a hint at its place and is shown without its value", func() {
		for _, in := range []struct {
			args  []string
			shown string
		}{
			{[]string{"--timeout"}, "--timeout"},
			{[]string{"--timeout=SECRET"}, "--timeout="},
			{[]string{"-url", "SECRET"}, "-url"},
			{[]string{"--token", "SECRET", "in"}, "--token"},
			{[]string{"in", "--token", "SECRET"}, "--token"},
			{[]string{"in", "-token=SECRET", "in"}, "-token="},
			{[]string{"in", "--limit", "1", "--token", "SECRET", "in", "--limit", "2"}, "--token"},
			{[]string{"--batch", "in", "--token", "SECRET"}, "--token"},
			{[]string{"in", "--read-only"}, "--read-only"},
		} {
			_, err := s.load(append([]string{"accounts", "list"}, in.args...)...)

			s.Require().ErrorIs(err, apperror.ErrUsage, in.args)
			s.Require().EqualError(err, `usage error: accounts list: unexpected argument "`+in.shown+
				`"; global flags go before the command, see 'ff3 help'`, in.args)
		}
	})

	s.Run("behind -- a flag is an argument, shown without its value", func() {
		_, err := s.load("accounts", "list", "--", "--token=SECRET")

		s.Require().EqualError(err,
			`usage error: accounts list: unexpected argument "--token=", see 'ff3 help accounts list'`)
	})

	s.Run("--print-fields stands alone", func() {
		for name, args := range map[string][]string{
			"an argument":           {"update", "--print-fields", "42"},
			"an argument before it": {"update", "42", "--print-fields"},
			"stdin":                 {"update", "--print-fields", "-"},
			"an argument after --":  {"update", "--print-fields", "--", "-x"},
			"--batch":               {"update", "--print-fields", "--batch"},
			"--batch before it":     {"update", "--batch", "--print-fields"},
			"--dry-run":             {"update", "--print-fields", "--dry-run"},
			"a query flag":          {"write", "--limit", "1", "--print-fields"},
			"a repeated flag":       {"write", "--limit", "1", "--limit", "2", "--print-fields"},
		} {
			_, err := s.load(append([]string{"accounts"}, args...)...)

			s.Require().ErrorIs(err, apperror.ErrUsage, name)
			s.Require().EqualError(err, "usage error: accounts "+args[0]+": --print-fields takes no other flags or "+
				"arguments, see 'ff3 help accounts "+args[0]+"'", name)
		}
	})

	s.Run("--dry-run is unknown if the operation changes nothing", func() {
		_, err := s.load("accounts", "list", "--dry-run")
		s.Require().EqualError(err, "invalid flag: flag provided but not defined: -dry-run")

		_, err = s.load("accounts", "list", "x", "--dry-run")
		s.Require().EqualError(err, "invalid flag: flag provided but not defined: -dry-run")
	})

	s.Run("--all takes the size of the pages, but no page", func() {
		for _, args := range [][]string{{"7", "--all", "--limit", "5"}, {"--limit", "5", "--all", "7"}} {
			inv, err := s.load(append([]string{"tags", "list"}, args...)...)

			s.Require().NoError(err)
			s.Equal(cli.Invocation{
				Group: "tags", Verb: "list", Args: []string{"7"}, Inputs: []string{}, All: true,
				Query: map[string][]string{"limit": {"5"}},
			}, inv)
		}
		for want, args := range map[string][]string{
			"--page not supported with --all":           {"--all", "--page", "1", "7"},
			"--all not supported with --batch":          {"--batch", "--all"},
			"--limit, --all not supported with --batch": {"--all", "--batch", "--limit", "5"},
			"--all given more than once":                {"--all", "--all", "--page", "1"},
		} {
			_, err := s.load(append([]string{"tags", "list"}, args...)...)

			s.Require().ErrorIs(err, apperror.ErrUsage)
			s.Require().EqualError(err, "usage error: tags list: "+want+", see 'ff3 help tags list'")
		}
		inv, err := s.load("tags", "list", "--all=false", "--page", "1", "7")
		s.Require().NoError(err)
		s.False(inv.All)
	})

	s.Run("--all is unknown if the operation has no pages", func() {
		_, err := s.load("accounts", "list", "--all")

		s.Require().EqualError(err, "invalid flag: flag provided but not defined: -all")
	})

	s.Run("--yes is missed last, in both modes", func() {
		for _, args := range [][]string{
			{"--objects", "tags"}, {"--yes=false", "--objects", "tags"}, {"--batch"}, {"in.ndjson", "--batch"},
		} {
			_, err := s.load(slices.Concat([]string{"data", "destroy"}, args)...)

			s.Require().ErrorIs(err, apperror.ErrUsage, args)
			s.Require().EqualError(err, "usage error: data destroy: needs --yes, because it deletes data in bulk, "+
				"see 'ff3 help data destroy'", args)
		}
		for want, args := range map[string][]string{
			"missing flag --objects":            {},
			`unexpected argument "x"`:           {"--objects", "tags", "x"},
			"--objects given more than once":    {"--objects", "tags", "--objects", "bills"},
			"--objects not supported with --ba": {"--batch", "--objects", "tags"},
		} {
			_, err := s.load(slices.Concat([]string{"data", "destroy"}, args)...)

			s.Require().ErrorContains(err, "data destroy: "+want)
		}
	})

	s.Run("--yes is unknown if the operation needs no confirmation", func() {
		_, err := s.load("accounts", "update", "--yes", "42")

		s.Require().EqualError(err, "invalid flag: flag provided but not defined: -yes")
	})

	s.Run("--print-fields is unknown without a JSON body", func() {
		for _, args := range [][]string{{"accounts", "list"}, {"attachments", "upload"}, {"tools", "join"}} {
			_, err := s.load(append(args, "--print-fields")...)

			s.Require().EqualError(err, "invalid flag: flag provided but not defined: -print-fields")
		}
	})

	s.Run("a flag of a single value is given once, whatever its values", func() {
		for name, in := range map[string]struct {
			args []string
			flag string
		}{
			"values":              {[]string{"--limit", "1", "--limit=2"}, "--limit"},
			"the same value":      {[]string{"--type", "all", "--type", "all"}, "--type"},
			"bool":                {[]string{"--active", "--active"}, "--active"},
			"bool, then false":    {[]string{"--active", "--active=false"}, "--active"},
			"before --batch":      {[]string{"--batch", "--limit", "1", "--limit", "2"}, "--limit"},
			"before the argument": {[]string{"--limit", "1", "--limit", "2", "extra"}, "--limit"},
			"around the argument": {[]string{"--limit", "1", "extra", "--limit", "2"}, "--limit"},
			"the first of two":    {[]string{"--active", "--limit=1", "--limit=2", "--active"}, "--limit"},
		} {
			_, err := s.load(append([]string{"accounts", "list"}, in.args...)...)

			s.Require().ErrorIs(err, apperror.ErrUsage, name)
			s.Require().EqualError(err, "usage error: accounts list: "+in.flag+
				" given more than once, see 'ff3 help accounts list'", name)
		}

		_, err := s.load("insight", "asset", "--start", "a", "--start", "b")
		s.Require().EqualError(err,
			"usage error: insight asset: --start given more than once, see 'ff3 help insight asset'",
			"before the missing flag --end")
	})

	s.Run("a switch is given once, whatever its values", func() {
		for _, name := range []string{"--dry-run", "--batch", "--print-fields"} {
			for _, values := range [][]string{{"", "=false"}, {"=false", "=false"}} {
				_, err := s.load("accounts", "update", name+values[0], name+values[1], "42")

				s.Require().ErrorIs(err, apperror.ErrUsage)
				s.Require().EqualError(err, "usage error: accounts update: "+name+
					" given more than once, see 'ff3 help accounts update'")
			}
		}
		_, err := s.load("accounts", "update", "--dry-run", "--dry-run", "42")
		s.Require().ErrorContains(err, "--dry-run given more than once")

		_, err = s.load("data", "destroy", "--yes=false", "--yes", "--objects", "tags")
		s.Require().EqualError(err,
			"usage error: data destroy: --yes given more than once, see 'ff3 help data destroy'")
	})

	s.Run("a switch takes only true or false", func() {
		for _, args := range [][]string{{"--dry-run=SECRET", "42"}, {"42", "--dry-run=SECRET"}, {"42", "-dry-run=", "a"}} {
			_, err := s.load(append([]string{"accounts", "update"}, args...)...)

			s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
			s.Require().EqualError(err, "invalid flag: --dry-run: expected true or false")
		}
	})

	s.Run("an unknown flag is an invalid flag", func() {
		for _, args := range [][]string{{"--bogus"}, {"--bogus=SECRET", "in"}, {"in", "--bogus", "SECRET"}} {
			_, err := s.load(append([]string{"accounts", "list"}, args...)...)

			s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
			s.Require().EqualError(err, "invalid flag: flag provided but not defined: -bogus")
		}
	})

	s.Run("an unknown flag is shown without what follows it in the same argument", func() {
		for _, white := range []string{" ", "\t", "\n", "\u00a0"} {
			for _, args := range [][]string{{"--token" + white + "SECRET"}, {"42", "--token" + white + "SECRET", "in"}} {
				_, err := s.load(append([]string{"accounts", "update"}, args...)...)

				s.Require().EqualError(err, "invalid flag: flag provided but not defined: -token")
			}
			_, err := s.load("accounts", "update", "42", "--dry-run"+white+"--token=SECRET")
			s.Require().EqualError(err, "invalid flag: flag provided but not defined: -dry-run")
		}
	})

	s.Run("asking for help names the verb", func() {
		for _, args := range [][]string{{"-h"}, {"--help"}, {"42", "--help"}, {"42", "--dry-run", "-h", "--batch"}} {
			inv, err := s.load(append([]string{"accounts", "update"}, args...)...)

			s.Require().ErrorIs(err, flag.ErrHelp)
			s.Equal("accounts", inv.Group)
			s.Equal("update", inv.Verb)
		}
	})
}

func (s *OperationSuite) TestGuardInsideValueRefusedOnlyByItsOperation() {
	specs := []cli.OperationSpec{
		{Group: "g", Verb: "with", Changes: true, Params: []cli.ParamSpec{
			{Flag: "note", Name: "note"}, {Flag: "expect", Name: "expect", Guard: true},
		}},
		{Group: "g", Verb: "without", Changes: true, Params: []cli.ParamSpec{{Flag: "note", Name: "note"}}},
	}
	for _, value := range []string{"a --expect 5", "--expect 5", "--expect=5", "--expect"} {
		s.Run(value, func() {
			_, err := config.LoadOperation("g", []string{"with", "--note", value}, specs)

			s.Require().EqualError(err, "usage error: g with: the flag --expect is part of the value of --note; "+
				"give it separately, or write --note=<value>, see 'ff3 help g with'")

			for _, args := range [][]string{{"with", "--note=" + value}, {"without", "--note", value}} {
				inv, err := config.LoadOperation("g", args, specs)

				s.Require().NoError(err, args)
				s.Equal(map[string][]string{"note": {value}}, inv.Query)
			}
		})
	}
}

func (s *OperationSuite) usage(command, verb string) string {
	s.T().Helper()
	var out bytes.Buffer
	config.CLIUsage(operationSpecs())(&out, command, verb)

	return out.String()
}

func (s *OperationSuite) TestUsage() {
	const (
		printFields = "  --print-fields\n        print the fields the body accepts as JSON, send nothing and exit\n"
		dryRun      = "  --dry-run\n        check the input and print the request as JSON, send nothing and exit\n"
	)
	const entry = "  --batch\n        read NDJSON request envelopes from the inputs, one request per line\n        example"
	batch := func(example string) string { return entry + ": " + example + "\n" }
	bodyBatch := func(example string) string {
		return entry + ", Firefly III can require more fields: " + example + "\n"
	}

	s.Run("a group lists its verbs", func() {
		s.Equal("\nVerbs:\n  list   List all accounts.\n  update Update existing account.\n"+
			"  write  No real operation: a JSON body, a flag and bytes as its answer.\n", s.usage("accounts", ""))
		s.Empty(s.usage("nope", ""))
		s.Empty(s.usage("accounts", "nope"))
	})

	s.Run("a verb shows its flags", func() {
		s.Equal("Usage: ff3 [global flags] accounts list [flags]\n\nList all accounts.\n\nFlags:\n"+
			"  --limit integer\n        Items per page.\n  --active\n        \n"+
			"  --type string\n        \n        one of: all, asset\n"+
			batch(`{"query":{"limit":10}}`), s.usage("accounts", "list"))
	})

	s.Run("--all is in front of --batch", func() {
		s.Contains(s.usage("tags", "list"), "\n  --page integer\n        \n  --all\n"+
			"        read all pages and print them as one list; --limit is the size of the pages it reads\n  --batch\n")
	})

	s.Run("a verb shows required and repeatable flags", func() {
		s.Equal("Usage: ff3 [global flags] insight asset [flags]\n\nInsight.\n\nFlags:\n"+
			"  --start string\n        First day. (required)\n  --end string\n        (required)\n"+
			"  --accounts integer (repeatable)\n        The accounts.\n        batch query key: accounts[]\n"+
			"  --search-limit string\n        \n        one of: a, b\n        batch query key: search_limit\n"+
			batch(`{"query":{"start":"a<b","end":"c"}}`),
			s.usage("insight", "asset"))
	})

	s.Run("a verb shows its arguments and body fields, with the reason at a required one", func() {
		s.Equal("Usage: ff3 [global flags] accounts update [flags] <id> [input...]\n\nUpdate existing account.\n\n"+
			"Arguments:\n  <id>\n        The ID of the account.\n\nFlags:\n"+
			bodyBatch(`{"path":{"id":"1"},"body":{"name":"x"}}`)+printFields+dryRun+
			"\nBody fields (JSON from stdin or files):\n  active\n"+
			"  name (required: without it Firefly III loses the current value, which 'get' shows)\n",
			s.usage("accounts", "update"))
	})

	s.Run("a verb with a JSON body and no batch mode shows --print-fields only", func() {
		usage := s.usage("accounts", "write")

		s.Contains(usage, "\n        (required)\n"+printFields)
		s.NotContains(usage, "--batch")
	})

	s.Run("--yes is the last flag", func() {
		s.Equal("Usage: ff3 [global flags] data destroy [flags]\n\nDestroy data.\n\nFlags:\n"+
			"  --objects string\n        What. (required)\n"+batch(`{"query":{"objects":"tags"}}`)+dryRun+
			"  --yes\n        confirm that data is deleted in bulk; without it, nothing is sent\n",
			s.usage("data", "destroy"))
	})

	s.Run("a tool shows no --batch, what its dry run does, and its example with --dry-run first", func() {
		s.Equal("Usage: ff3 [global flags] tools join [flags] <id> <id>\n\nJoin two things.\n\n"+
			"Arguments:\n  <id>\n        The first.\n  <id>\n        The second.\n\n"+
			"Flags:\n  --type string\n        How. (required)\n"+
			"  --dry-run\n        read and check everything, print the planned change as JSON, change nothing and exit\n"+
			"\nExamples:\n  ff3 tools join --dry-run --type 'a b' 1 2\n  ff3 tools join --type 'a b' 1 2\n",
			s.usage("tools", "join"))
	})

	s.Run("an upload shows --dry-run only", func() {
		s.Equal("Usage: ff3 [global flags] attachments upload [flags] <id> [input]\n\nUpload an attachment.\n\n"+
			"Arguments:\n  <id>\n        \n\nFlags:\n"+dryRun+"\nBody: raw bytes from stdin or one file\n",
			s.usage("attachments", "upload"))
	})
}

func TestOperation(t *testing.T) {
	suite.Run(t, new(OperationSuite))
}
