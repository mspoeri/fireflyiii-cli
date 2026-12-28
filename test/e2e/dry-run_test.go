//go:build e2e

package e2e_test

import (
	"encoding/json"
	"slices"
	"strings"
)

// DryRunSuite covers `--dry-run`, the flag of every operation that changes something: it checks the input and prints
// the request instead of sending it. Every test works on objects it created itself. The dry runs of commands that
// change the whole instance are tested with their groups, on a fresh instance: `data destroy`, `data purge`,
// `cron get` and `rules fire`, which also has a repeatable flag.
type DryRunSuite struct {
	groupSuite
}

// categories returns the names of all categories on the shared instance, read through the API.
func (s *DryRunSuite) categories() []string {
	s.T().Helper()

	categories := s.apiAll(s.env.shared, "/v1/categories", nil)
	names := make([]string, 0, len(categories))
	for _, category := range categories {
		names = append(names, s.str(category, "attributes", "name"))
	}

	return names
}

// plannedCategory returns the line that `categories store --dry-run` prints for a category with only a name.
func plannedCategory(name string) string {
	return `{"command":"categories store","result":"planned","path":{},"query":{},"body":{"name":"` + name + `"}}`
}

func (s *DryRunSuite) TestSingle() {
	shared := s.env.shared

	s.Run("an update prints the argument and the body as compact JSON, and changes nothing", func() {
		id := s.storeAccount(shared)
		before := s.str(s.apiData(shared, "/v1/accounts/"+id), "attributes", "name")
		body := "{\n  \"name\": \"e2e renamed\",\n  \"notes\": \"two words\"\n}\n"

		res := s.runWith(shared, cliInput{stdin: body}, "accounts", "update", dryRun, id)

		s.requirePlanned(res, `{"command":"accounts update","result":"planned","path":{"id":"`+id+`"},"query":{},`+
			`"body":{"name":"e2e renamed","notes":"two words"}}`)
		s.Equal(before, s.str(s.apiData(shared, "/v1/accounts/"+id), "attributes", "name"))
	})

	s.Run("an operation without a body prints none, and deletes nothing", func() {
		id := s.str(s.apiStore(shared, "/v1/categories", `{"name":"`+newCategoryName()+`"}`), "id")

		res := s.run(shared, "categories", "delete", dryRun, id)

		s.requirePlanned(res, `{"command":"categories delete","result":"planned","path":{"id":"`+id+`"},"query":{}}`)
		s.NotNil(s.apiData(shared, "/v1/categories/"+id), "the category must still exist")
	})

	s.Run("a query flag is printed as a string, and nothing is booked", func() {
		account := s.storeAccount(shared)
		body := recurrence("e2e recurrence "+randomSuffix(), account, s.storeExpenseAccount(shared))
		id := s.str(s.apiStore(shared, "/v1/recurrences", s.jsonBody(body)), "id")

		res := s.run(shared, "recurrences", "trigger", dryRun, "--date", "2030-02-01", id)

		s.requirePlanned(res, `{"command":"recurrences trigger","result":"planned","path":{"id":"`+id+`"},`+
			`"query":{"date":"2030-02-01"}}`)
		// The transactions of the recurrence would not do: if it has none, 6.7.23 returns those of all recurrences.
		s.Empty(s.apiAll(shared, "/v1/accounts/"+account+"/transactions", nil), "nothing may be booked")
	})

	s.Run("an upload prints no body and sends nothing", func() {
		id := s.storeAttachment(shared, "Account", s.storeAccount(shared))
		in := cliInput{files: map[string]string{"payload.txt": "content"}}

		res := s.runWith(shared, in, "attachments", "upload", dryRun, id, inputPath("payload.txt"))

		s.requirePlanned(res, `{"command":"attachments upload","result":"planned","path":{"id":"`+id+`"},"query":{}}`)
		s.Equal(json.Number("0"), s.field(s.apiData(shared, "/v1/attachments/"+id), "attributes", "size"))
	})

	s.Run("an upload does not open the file", func() {
		res := s.run(shared, "attachments", "upload", dryRun, "1", inputPath("missing.txt"))

		s.requirePlanned(res, `{"command":"attachments upload","result":"planned","path":{"id":"1"},"query":{}}`)
	})
}

func (s *DryRunSuite) TestInputs() {
	shared := s.env.shared

	s.Run("several input files print one line each in their order, and create nothing", func() {
		first, second := newCategoryName(), newCategoryName()
		in := cliInput{files: map[string]string{
			"b.json": `{"name":"` + first + `"}`, "a.json": `{"name":"` + second + `"}`,
		}}

		res := s.runWith(shared, in, "categories", "store", dryRun, inputPath("b.json"), inputPath("a.json"))

		s.requirePlanned(res, plannedCategory(first), plannedCategory(second))
		names := s.categories()
		s.NotContains(names, first)
		s.NotContains(names, second)
	})

	s.Run("one invalid file of several gives the error of a real run and prints no line", func() {
		valid := newCategoryName()
		in := cliInput{files: map[string]string{
			"valid.json": `{"name":"` + valid + `"}`, "invalid.json": `{"bogus":1}`,
		}}
		inputs := []string{inputPath("valid.json"), inputPath("invalid.json")}
		line := "error: usage error: /in/invalid.json: invalid request: unknown fields: bogus"

		s.requireUsage(s.runWith(shared, in, append([]string{"categories", "store"}, inputs...)...), line)
		s.requireUsage(s.runWith(shared, in, append([]string{"categories", "store", dryRun}, inputs...)...), line)
		s.NotContains(s.categories(), valid)
	})

	s.Run("--batch marks the valid lines as planned, reports the invalid one, and creates nothing", func() {
		first, invalid, last := newCategoryName(), newCategoryName(), newCategoryName()
		stdin := `{"body":{"name":"` + first + `"}}` + "\n" +
			`{"body":{"name":"` + invalid + `","bogus":1}}` + "\n" +
			`{"body":{"name":"` + last + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "categories", "store", dryRun, "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		s.Equal([]batchLine{plannedLine(1), {
			Input: "-", Line: 2, Result: "invalid", Kind: "invalid-request", Error: "unknown fields: bogus",
		}, plannedLine(3)}, s.batch(res))
		names := s.categories()
		for _, name := range []string{first, invalid, last} {
			s.NotContains(names, name)
		}
	})

	s.Run("--batch with only valid lines exits 0", func() {
		name := newCategoryName()

		res := s.runWith(shared, cliInput{stdin: `{"body":{"name":"` + name + `"}}` + "\n"},
			"categories", "store", dryRun, "--batch")

		s.requirePlanned(res, `{"input":"-","line":1,"result":"planned","kind":"dry-run"}`)
		s.NotContains(s.categories(), name)
	})
}

// TestRefused covers input that ff3 refuses although Firefly III would accept it and lose or misplace data. A dry run
// must not announce such a request.
func (s *DryRunSuite) TestRefused() {
	shared := s.env.shared
	name := "e2e-" + randomSuffix()

	for title, tc := range map[string]struct {
		command        []string
		args           []string
		body, envelope string
		message        string
	}{
		"text that is not UTF-8": {
			command: []string{"categories", "store"},
			body:    "{\"name\":\"K\xfcche\"}", envelope: "{\"body\":{\"name\":\"K\xfcche\"}}",
			message: "invalid JSON: not valid UTF-8; save the input as UTF-8 without a byte order mark",
		},
		"a user without role and blocked": {
			command: []string{"users", "update"}, args: []string{unknownID},
			body:     `{"email":"e2e@example.com"}`,
			envelope: `{"path":{"id":` + unknownID + `},"body":{"email":"e2e@example.com"}}`,
			message:  missingFields(userRequiredFields()...),
		},
		"a preference without data": {
			command: []string{"preferences", "store"},
			body:    `{"name":"` + name + `"}`, envelope: `{"body":{"name":"` + name + `"}}`,
			message: missingFields("data"),
		},
		"a day that does not exist": {
			command: []string{"exchange-rates", "store-by-pair"}, args: []string{"EUR", "USD"},
			body:     `{"2026-02-30":"2.75"}`,
			envelope: `{"path":{"from":"EUR","to":"USD"},"body":{"2026-02-30":"2.75"}}`,
			message:  `2026-02-30: invalid value "2026-02-30", this day does not exist`,
		},
	} {
		s.Run(title+" is refused as in a real run", func() {
			for _, flags := range [][]string{nil, {dryRun}} {
				single := slices.Concat(tc.command, flags, tc.args)
				s.requireUsage(s.runWith(shared, cliInput{stdin: tc.body}, single...),
					"error: usage error: -: invalid request: "+tc.message)

				batch := slices.Concat(tc.command, flags, []string{"--batch"})
				res := s.runWith(shared, cliInput{stdin: tc.envelope + "\n"}, batch...)
				s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
				s.Equal([]batchLine{{
					Input: "-", Line: 1, Result: "invalid", Kind: "invalid-request", Error: tc.message,
				}}, s.batch(res))
			}
		})
	}
}

// TestForgottenValue covers a flag whose value has been forgotten, or comes from an empty variable of the shell, in
// front of `--dry-run`. If the flag took it for its value, the request would be sent.
func (s *DryRunSuite) TestForgottenValue() {
	for _, tc := range []struct {
		command []string
		flag    string
		args    []string
	}{
		{[]string{"rules", "fire"}, "start", []string{unknownID}},
		{[]string{"rule-groups", "fire"}, "end", []string{unknownID}},
		{[]string{"recurrences", "trigger"}, "date", []string{unknownID}},
		{[]string{"cron", "get"}, "date", []string{"abc"}},
		{[]string{"data", "bulk-update-transactions"}, "query", nil},
	} {
		s.Run(strings.Join(tc.command, " ")+" --"+tc.flag+" does not take --dry-run for its value", func() {
			res := s.run(s.env.shared, slices.Concat(tc.command, []string{"--" + tc.flag, dryRun}, tc.args)...)

			s.requireUsage(res, "error: invalid flag: flag needs an argument: -"+tc.flag+
				", or write --"+tc.flag+"=<value>")
		})
	}
}

// TestQuotedValue covers `--dry-run` inside the value of another flag. If the value was sent, so would be the request.
func (s *DryRunSuite) TestQuotedValue() {
	s.Run("rules fire refuses --dry-run inside the value of --start", func() {
		res := s.run(s.env.shared, "rules", "fire", "--start", "2026-01-01 "+dryRun, unknownID)

		s.requireUsage(res, "error: usage error: rules fire: the flag --dry-run is part of the value of --start; "+
			"give it separately, or write --start=<value>, see 'ff3 help rules fire'")
	})

	for title, tc := range map[string]struct{ value, flag string }{
		"behind the text":            {"{} " + dryRun, dryRun},
		"in front of the text":       {dryRun + " {}", dryRun},
		"behind a space":             {" " + dryRun + " {}", dryRun},
		"in front of a tab":          {dryRun + "\t{}", dryRun},
		"in front of a line break":   {dryRun + "\n{}", dryRun},
		"in front of a space":        {dryRun + " ", dryRun},
		"with one dash":              {"-dry-run {}", "-dry-run"},
		"another switch":             {confirmFlag + " {}", confirmFlag},
		"a global flag":              {"--read-only {}", "--read-only"},
		"a global flag with a value": {"--token SECRET", "--token"},
	} {
		s.Run("data bulk-update-transactions refuses a flag inside the value of --query, "+title, func() {
			res := s.run(unreachable(), "data", "bulk-update-transactions", "--query", tc.value)

			s.requireUsage(res, "error: usage error: data bulk-update-transactions: the flag "+tc.flag+
				" is part of the value of --query; give it separately, or write --query=<value>, "+
				"see 'ff3 help data bulk-update-transactions'")
			s.NotContains(res.stderr, "SECRET")
		})
	}

	s.Run("data bulk-update-transactions takes --dry-run=true in front of a text for a flag of its own", func() {
		res := s.run(unreachable(), "data", "bulk-update-transactions", "--query", dryRun+"=true {}")

		s.requireUsage(res, "error: invalid flag: flag needs an argument: -query, or write --query=<value>")
	})

	s.Run("data bulk-update-transactions takes such a text behind --query=", func() {
		res := s.run(unreachable(), "data", "bulk-update-transactions", dryRun, "--query="+dryRun+" {}")

		s.requirePlanned(res, `{"command":"data bulk-update-transactions","result":"planned","path":{},`+
			`"query":{"query":"`+dryRun+` {}"}}`)
	})

	s.Run("search transactions takes such a text", func() {
		s.requireJSON(s.run(s.env.shared, "search", "transactions", "--query", "e2e "+dryRun+" "+randomSuffix()))
		s.requireJSON(s.run(s.env.shared, "search", "transactions", "--query", dryRun+" "+randomSuffix()))
	})
}

func (s *DryRunSuite) TestWithoutSettings() {
	ref := image(s.T(), envCLIImage)

	s.Run("a dry run needs neither address nor token", func() {
		res := runContainer(s.T(), ref, containerOptions{stdin: `{"name":"e2e"}`}, "categories", "store", dryRun)

		s.requirePlanned(res, plannedCategory("e2e"))
	})

	s.Run("a dry run with --batch needs neither address nor token", func() {
		res := runContainer(s.T(), ref, containerOptions{stdin: `{"body":{"name":"e2e"}}` + "\n"},
			"categories", "store", dryRun, "--batch")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Equal([]batchLine{plannedLine(1)}, s.batch(res))
	})
}

func (s *DryRunSuite) TestReadingCommand() {
	s.Run("a command that only reads does not have the flag", func() {
		s.requireUsage(s.run(s.env.shared, "accounts", "list", dryRun),
			"error: invalid flag: flag provided but not defined: -dry-run")
	})
}
