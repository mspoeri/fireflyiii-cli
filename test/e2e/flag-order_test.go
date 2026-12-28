//go:build e2e

package e2e_test

import "encoding/json"

// FlagOrderSuite covers the place of the flags of a command: they may stand anywhere after the verb, until `--`. The
// tests of the command groups give the flags first, so this suite puts them behind and between the arguments. What
// needs no answer of the server runs as a dry run without address and token, see [FlagOrderSuite.offline].
type FlagOrderSuite struct {
	groupSuite
}

// offline runs `ff3 args...` with stdin as standard input and without network settings, address and token, so that a
// command line that is wrongly accepted cannot change anything.
func (s *FlagOrderSuite) offline(stdin string, args ...string) dockerResult {
	s.T().Helper()

	return runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{stdin: stdin}, args...)
}

// TestRequests uses an own account with three transactions, so that a page of one transaction differs from the list.
func (s *FlagOrderSuite) TestRequests() {
	shared := s.env.shared
	account := s.storeAccount(shared)
	for _, date := range []string{"2026-05-01", "2026-05-02", "2026-05-03"} {
		s.storeTransaction(shared, withdrawal(account, "e2e flag order "+randomSuffix(), date, "1"))
	}

	s.Run("a flag after the argument does the same as before it", func() {
		before := s.requireJSON(s.run(shared, "accounts", "list-transaction", "--limit", "1", account))
		after := s.requireJSON(s.run(shared, "accounts", "list-transaction", account, "--limit", "1"))

		s.Len(s.items(after, "data"), 1)
		s.Equal(s.ids(s.items(before, "data")), s.ids(s.items(after, "data")))
		s.Equal(json.Number("1"), s.field(after, "meta", "pagination", "per_page"))
	})

	s.Run("flags on both sides of the argument are all used", func() {
		want := s.requireJSON(s.run(shared, "accounts", "list-transaction", "--limit", "1", "--page", "2", account))
		got := s.requireJSON(s.run(shared, "accounts", "list-transaction", "--limit", "1", account, "--page=2"))

		s.Equal(s.ids(s.items(want, "data")), s.ids(s.items(got, "data")))
		s.Equal(json.Number("1"), s.field(got, "meta", "pagination", "per_page"))
		s.Equal(json.Number("2"), s.field(got, "meta", "pagination", "current_page"))
	})

	s.Run("--dry-run after the argument sends nothing", func() {
		id := s.str(s.apiStore(shared, "/v1/categories", `{"name":"`+newCategoryName()+`"}`), "id")

		res := s.run(shared, "categories", "delete", id, dryRun)

		s.requirePlanned(res, `{"command":"categories delete","result":"planned","path":{"id":"`+id+`"},"query":{}}`)
		s.NotNil(s.apiData(shared, "/v1/categories/"+id), "the category must still exist")
	})

	s.Run("after --, --dry-run is an argument and nothing is sent", func() {
		id := s.str(s.apiStore(shared, "/v1/categories", `{"name":"`+newCategoryName()+`"}`), "id")

		s.requireUsage(s.run(shared, "categories", "delete", "--", id, dryRun),
			`error: usage error: categories delete: unexpected argument "--dry-run", see 'ff3 help categories delete'`)
		s.NotNil(s.apiData(shared, "/v1/categories/"+id), "the category must still exist")
	})
}

func (s *FlagOrderSuite) TestPlanned() {
	const (
		update  = `{"command":"accounts update","result":"planned","path":{"id":"1"},"query":{},"body":{"notes":"x"}}`
		pairOf  = `{"command":"exchange-rates delete-pair","result":"planned","query":{},"path":{"from":"EUR","to":`
		trigger = `{"command":"recurrences trigger","result":"planned","path":{"id":"1"},"query":{"date":`
		bulk    = `{"command":"data bulk-update-transactions","result":"planned","path":{},"query":{"query":`
	)

	for name, tc := range map[string]struct {
		stdin string
		args  []string
		want  string
	}{
		"a flag between two arguments": {
			args: []string{"exchange-rates", "delete-pair", "EUR", dryRun, "USD"}, want: pairOf + `"USD"}}`,
		},
		"- stays standard input in front of a flag": {
			stdin: `{"notes":"x"}`, args: []string{"accounts", "update", "1", "-", dryRun}, want: update,
		},
		"- stays standard input behind a flag": {
			stdin: `{"notes":"x"}`, args: []string{"accounts", "update", "1", dryRun, "-"}, want: update,
		},
		"a repeatable flag on both sides keeps the order of its values": {
			args: []string{"rules", "fire", "--accounts", "2", "7", "--accounts", "1", dryRun},
			want: `{"command":"rules fire","result":"planned","path":{"id":"7"},"query":{"accounts[]":["2","1"]}}`,
		},
		"the value of a flag is not an argument": {
			args: []string{"recurrences", "trigger", dryRun, "--date", "2026-01-31", "1"},
			want: trigger + `"2026-01-31"}}`,
		},
		"the name of a switch behind = is the value of a flag": {
			args: []string{"data", "bulk-update-transactions", "--query=--dry-run", dryRun}, want: bulk + `"--dry-run"}}`,
		},
		"-- as the value of a flag does not end the flags": {
			args: []string{"data", "bulk-update-transactions", "--query", "--", dryRun}, want: bulk + `"--"}}`,
		},
		"an argument that starts with a dash after --": {
			args: []string{"tags", "delete", dryRun, "--", "-x"},
			want: `{"command":"tags delete","result":"planned","path":{"tag":"-x"},"query":{}}`,
		},
		"an argument that has the name of a flag after --": {
			args: []string{"tags", "delete", dryRun, "--", "--dry-run"},
			want: `{"command":"tags delete","result":"planned","path":{"tag":"--dry-run"},"query":{}}`,
		},
		"an argument that contains the name of a flag after --": {
			args: []string{"tags", "delete", dryRun, "--", "a --dry-run"},
			want: `{"command":"tags delete","result":"planned","path":{"tag":"a --dry-run"},"query":{}}`,
		},
		"-- between two arguments": {
			args: []string{"exchange-rates", "delete-pair", "EUR", dryRun, "--", "-x"}, want: pairOf + `"-x"}}`,
		},
		"-- after the last argument": {
			args: []string{"exchange-rates", "delete-pair", "EUR", "USD", dryRun, "--"}, want: pairOf + `"USD"}}`,
		},
	} {
		s.Run(name, func() {
			s.requirePlanned(s.offline(tc.stdin, tc.args...), tc.want)
		})
	}

	s.Run("a flag between two input files keeps their order", func() {
		in := cliInput{files: map[string]string{"b.json": `{"name":"first"}`, "a.json": `{"name":"second"}`}}

		res := s.runWith(s.env.shared, in, "categories", "store", inputPath("b.json"), dryRun, inputPath("a.json"))

		s.requirePlanned(res, plannedCategory("first"), plannedCategory("second"))
	})

	s.Run("--batch after the file reads its lines", func() {
		in := cliInput{files: map[string]string{"in.ndjson": `{"body":{"name":"e2e"}}` + "\n"}}

		res := s.runWith(s.env.shared, in, "categories", "store", inputPath("in.ndjson"), "--batch", dryRun)

		s.requirePlanned(res, `{"input":"/in/in.ndjson","line":1,"result":"planned","kind":"dry-run"}`)
	})

	s.Run("--help after an argument prints the help of the command", func() {
		want := s.offline("", "help", "accounts", "get")
		s.Require().Zero(want.exitCode, want.stderr)

		res := s.offline("", "accounts", "get", "1", "--help")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Equal(want.stdout, res.stdout)
	})
}

// TestErrors gives the mistakes behind an argument. No message may show the value of a flag, which can be a token.
func (s *FlagOrderSuite) TestErrors() {
	for name, tc := range map[string]struct {
		args []string
		line string
	}{
		"an unknown flag": {
			args: []string{"accounts", "get", "1", "--bogus"},
			line: "invalid flag: flag provided but not defined: -bogus",
		},
		"an unknown flag with a value": {
			args: []string{"accounts", "get", "1", "--bogus=SECRET"},
			line: "invalid flag: flag provided but not defined: -bogus",
		},
		"an unknown flag with a value of its own": {
			args: []string{"accounts", "get", "1", "--bogus", "SECRET"},
			line: "invalid flag: flag provided but not defined: -bogus",
		},
		"--dry-run of a command that only reads": {
			args: []string{"accounts", "get", "1", dryRun},
			line: "invalid flag: flag provided but not defined: -dry-run",
		},
		"a flag with three dashes": {
			args: []string{"accounts", "get", "1", "---token=SECRET"},
			line: "invalid flag: bad flag syntax: ---token=",
		},
		"a flag without its value": {
			args: []string{"accounts", "get", "1", "--date"},
			line: "invalid flag: flag needs an argument: -date",
		},
		"a flag without its value in front of --dry-run": {
			args: []string{"recurrences", "trigger", "1", "--date", dryRun},
			line: "invalid flag: flag needs an argument: -date, or write --date=<value>",
		},
		"a flag without its value in front of a token": {
			args: []string{"accounts", "get", "1", "--date", "--token", "SECRET"},
			line: "invalid flag: flag needs an argument: -date, or write --date=<value>",
		},
		"a flag without its value in front of --dry-run=true": {
			args: []string{"recurrences", "trigger", "1", "--date", dryRun + "=true"},
			line: "invalid flag: flag needs an argument: -date, or write --date=<value>",
		},
		"a flag without its value in front of a token behind =": {
			args: []string{"accounts", "get", "1", "--date", "--token=SECRET"},
			line: "invalid flag: flag needs an argument: -date, or write --date=<value>",
		},
		"a flag without its value in front of --help": {
			args: []string{"recurrences", "trigger", "1", "--date", "--help"},
			line: "invalid flag: flag needs an argument: -date, or write --date=<value>",
		},
		"an argument too many in front of a flag": {
			args: []string{"accounts", "get", "1", "extra", "--date", "2026-01-31"},
			line: `usage error: accounts get: unexpected argument "extra", see 'ff3 help accounts get'`,
		},
		"an argument too many behind a flag": {
			args: []string{"accounts", "get", "1", "--date", "2026-01-31", "extra"},
			line: `usage error: accounts get: unexpected argument "extra", see 'ff3 help accounts get'`,
		},
		"a missing argument": {
			args: []string{"exchange-rates", "delete-pair", "EUR", dryRun},
			line: `usage error: exchange-rates delete-pair: missing argument <to>, see 'ff3 help exchange-rates delete-pair'`,
		},
		"a flag given on both sides": {
			args: []string{"accounts", "list-transaction", "--limit", "1", "1", "--limit", "2"},
			line: "usage error: accounts list-transaction: --limit given more than once, " +
				"see 'ff3 help accounts list-transaction'",
		},
		"a flag of the API behind the file of --batch": {
			args: []string{"accounts", "list", "--batch", "in.ndjson", "--limit", "5"},
			line: "usage error: accounts list: --limit not supported with --batch, see 'ff3 help accounts list'",
		},
		"--dry-run inside an argument in front of a flag": {
			args: []string{"recurrences", "trigger", "1 " + dryRun, "--date", "2026-01-31"},
			line: "usage error: recurrences trigger: the flag --dry-run is part of another argument; " +
				`give it separately, or write "--" before the arguments, see 'ff3 help recurrences trigger'`,
		},
		"--dry-run inside the value of a flag behind an argument": {
			args: []string{"recurrences", "trigger", "1", "--date", "2026-01-31 " + dryRun},
			line: "usage error: recurrences trigger: the flag --dry-run is part of the value of --date; " +
				"give it separately, or write --date=<value>, see 'ff3 help recurrences trigger'",
		},
		"--dry-run inside a file name in front of --batch": {
			args: []string{"accounts", "delete", "in.ndjson " + dryRun, "--batch"},
			line: "usage error: accounts delete: the flag --dry-run is part of another argument; " +
				`give it separately, or write "--" before the arguments, see 'ff3 help accounts delete'`,
		},
		"a token inside an argument behind a flag": {
			args: []string{"accounts", "get", "--date", "2026-01-31", "1 --token=SECRET"},
			line: "usage error: accounts get: the flag --token is part of another argument; " +
				`give it separately, or write "--" before the arguments, see 'ff3 help accounts get'`,
		},
		"a token in one argument with its flag": {
			args: []string{"accounts", "delete", "42", "--token SECRET"},
			line: "invalid flag: flag provided but not defined: -token",
		},
		"a token after --": {
			args: []string{"accounts", "get", "1", "--", "--token=SECRET"},
			line: `usage error: accounts get: unexpected argument "--token=", see 'ff3 help accounts get'`,
		},
		"a token with one dash": {
			args: []string{"accounts", "get", "1", "-token=SECRET"},
			line: `usage error: accounts get: unexpected argument "-token="; global flags go before the command, ` +
				`see 'ff3 help'`,
		},
		"a token between two arguments": {
			args: []string{"exchange-rates", "get-on-date", "EUR", "--token", "SECRET", "USD"},
			line: `usage error: exchange-rates get-on-date: unexpected argument "--token"; ` +
				`global flags go before the command, see 'ff3 help'`,
		},
		"a token behind the file of --batch": {
			args: []string{"accounts", "list", "--batch", "in.ndjson", "--token", "SECRET"},
			line: `usage error: accounts list: unexpected argument "--token"; global flags go before the command, ` +
				`see 'ff3 help'`,
		},
	} {
		s.Run(name, func() {
			res := s.offline("", tc.args...)

			s.requireUsage(res, "error: "+tc.line)
			s.NotContains(res.stderr, "SECRET")
		})
	}

	// Two mistakes at once: which one is reported does not matter, but the token must not show.
	s.Run("a token behind an argument too many", func() {
		res := s.offline("", "accounts", "get", "1", "extra", "--token", "SECRET")

		s.requireFailure(res, 2, `(?m)^error: usage error: accounts get: unexpected argument "(extra|--token)"`)
		s.NotContains(res.stderr, "SECRET")
	})
}
