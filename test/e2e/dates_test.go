//go:build e2e

package e2e_test

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// DatesSuite covers the dates in flags and arguments: ff3 takes only YYYY-MM-DD and refuses everything else before it
// sends a request. Firefly III would take each of [otherDates] differently from command to command: refuse it, fail,
// ignore it, or read it as another day. Dates in bodies have their own, looser rule.
//
// A day that does not exist has an error of its own: TestMissingDays of the group transactions and TestOnDate of
// exchange-rates.
type DatesSuite struct {
	groupSuite
}

// datedCommand is a command with one date, the flag named date or the argument <date>.
type datedCommand struct {
	command []string
	// date is the flag, with its dashes, or empty for the argument.
	date string
	// args are the other flags and arguments.
	args []string
	// envelope is the input line of `--batch` with %DATE% in place of the JSON value of the date.
	envelope string
}

// name returns the command as the errors of ff3 name it.
func (c datedCommand) name() string { return strings.Join(c.command, " ") }

// field returns the name of the date in the errors of a single run.
func (c datedCommand) field() string {
	if c.date == "" {
		return "<date>"
	}

	return c.date
}

// batchField returns the name of the date in the errors of a batch line.
func (c datedCommand) batchField() string {
	if c.date == "" {
		return "path date"
	}

	return "query " + strings.TrimPrefix(c.date, "--")
}

// single returns the arguments of a run with the date value. The argument comes last, behind "--", so that ff3 does not
// take a value such as "--dry-run " for a flag.
func (c datedCommand) single(value string) []string {
	if c.date == "" {
		return slices.Concat(c.command, []string{"--"}, c.args, []string{value})
	}

	return slices.Concat(c.command, []string{c.date + "=" + value}, c.args)
}

// line returns the input line of `--batch` with value, which is JSON, as the date.
func (c datedCommand) line(value string) string {
	return strings.ReplaceAll(c.envelope, "%DATE%", value) + "\n"
}

// datedCommands returns one command for each way in which Firefly III 6.7.23 treats a date that is not YYYY-MM-DD.
func datedCommands() []datedCommand {
	return []datedCommand{
		// Refuses relative dates, reads other notations.
		{
			command: []string{"insight", "expense-total"}, date: "--start", args: []string{"--end=2034-12-31"},
			envelope: `{"query":{"start":%DATE%,"end":"2034-12-31"}}`,
		},
		// The same, but the API description does not say that the value is a date.
		{
			command: []string{"autocomplete", "get-accounts"}, date: "--date",
			envelope: `{"query":{"date":%DATE%}}`,
		},
		// Fails on 31.01.2026 and moves a time with an offset to the day before.
		{
			command: []string{"chart", "get-balance"}, date: "--end", args: []string{"--start=2020-01-01"},
			envelope: `{"query":{"start":"2020-01-01","end":%DATE%}}`,
		},
		// Fails on 31.01.2026 and 20260131.
		{
			command: []string{"rules", "fire"}, date: "--start", args: []string{unknownID},
			envelope: `{"path":{"id":` + unknownID + `},"query":{"start":%DATE%}}`,
		},
		// Reports success for a time with an offset, but books nothing.
		{
			command: []string{"recurrences", "trigger"}, date: "--date", args: []string{unknownID},
			envelope: `{"path":{"id":` + unknownID + `},"query":{"date":%DATE%}}`,
		},
		// Ignores nonsense, reads 2026-01-0x as 2025-12-31 and 2026 as today.
		{
			command: []string{"transactions", "list"}, date: "--end",
			envelope: `{"query":{"end":%DATE%}}`,
		},
		// Reads 2026-01-0x and 2026 in the same way.
		{
			command: []string{"exchange-rates", "delete-on-date"}, args: []string{"EUR", "USD"},
			envelope: `{"path":{"from":"EUR","to":"USD","date":%DATE%}}`,
		},
	}
}

// otherDates returns values that are not in the form YYYY-MM-DD, by what they are.
func otherDates() map[string]string {
	return map[string]string{
		"a relative word":             "tomorrow",
		"a relative distance":         "-1 month",
		"no date at all":              "nonsense",
		"a typo in the day":           "2026-01-0x",
		"a year":                      "2026",
		"day, month and year":         "31.01.2026",
		"a day without zeros":         "2026-1-31",
		"a date without dashes":       "20260131",
		"a date with a time":          "2026-01-31T00:00:00+01:00",
		"a space before the date":     " 2026-01-31",
		"a space after the date":      "2026-01-31 ",
		"a switch with a space":       "--dry-run ",
		"a switch behind the date":    "2026-01-01 --dry-run",
		"a line break after the date": "2026-01-31\n",
	}
}

// requireRefused requires that ff3 refused a run because of the date called field: exit code 2, no output, and an error
// that names both. The rest of the error is open.
func (s *DatesSuite) requireRefused(res dockerResult, command, field string) {
	s.T().Helper()

	s.requireFailure(res, 2, `(?m)^error: usage error: `+regexp.QuoteMeta(command+": "+field+": "))
}

// TestRefused runs against an instance that does not exist, so a run that sent something would exit with 1.
func (s *DatesSuite) TestRefused() {
	for _, c := range datedCommands() {
		for title, value := range otherDates() {
			s.Run(c.name()+" "+c.field()+" refuses "+title, func() {
				s.requireRefused(s.run(unreachable(), c.single(value)...), c.name(), c.field())
			})
		}

		s.Run(c.name()+" --batch refuses each of them as an invalid line", func() {
			dates := otherDates()
			sent := make([]string, 0, len(dates)+1)
			sent = append(sent, c.line("2026")) // the year as a number, which a script could write
			for _, value := range dates {
				sent = append(sent, c.line(s.jsonBody(value)))
			}

			in := cliInput{stdin: strings.Join(sent, "")}

			res := s.runWith(unreachable(), in, append(slices.Clone(c.command), "--batch")...)

			s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
			lines := s.batch(res)
			s.Require().Len(lines, len(sent), res.stdout)
			for i, line := range lines {
				s.Equal("invalid", line.Result, sent[i])
				s.Equal("invalid-request", line.Kind, sent[i])
				s.True(strings.HasPrefix(line.Error, c.batchField()+": "), "%s: %s", sent[i], line.Error)
			}
		})
	}
}

// TestRefusedEverywhere covers the other commands that ignore a date that Firefly III cannot read and answer as if it
// had not been given.
func (s *DatesSuite) TestRefusedEverywhere() {
	for _, args := range [][]string{
		{"budgets", "list"},
		{"budgets", "get", unknownID},
		{"budgets", "list-limit", unknownID},
		{"budgets", "list-transaction", unknownID},
		{"budgets", "list-transaction-without-budget"},
		{"categories", "get", unknownID},
		{"categories", "list-transaction", unknownID},
		{"currencies", "list-budget-limit", "EUR"},
		{"currencies", "list-transaction", "EUR"},
		{"link-types", "list-transaction", "1"},
		{"recurrences", "list-transaction", unknownID},
		{"tags", "list-transaction", unknownID},
	} {
		command := args[0] + " " + args[1]
		s.Run(command+" refuses a date that is none in --start and --end", func() {
			for _, dates := range [][2]string{{"--start=nonsense", "--start"}, {"--end=tomorrow", "--end"}} {
				res := s.run(unreachable(), slices.Concat(args[:2], []string{dates[0]}, args[2:])...)

				s.requireRefused(res, command, dates[1])
			}
		})
	}

	s.Run("currencies list-account refuses a date that is none", func() {
		s.requireRefused(s.run(unreachable(), "currencies", "list-account", "--date=nonsense", "EUR"),
			"currencies list-account", "--date")
	})
}

// TestDryRun covers `--dry-run`, which must not announce a request that a real run refuses.
func (s *DatesSuite) TestDryRun() {
	for _, c := range datedCommands() {
		if !slices.Contains([]string{"rules", "recurrences", "exchange-rates"}, c.command[0]) {
			continue // only reads
		}
		s.Run(c.name()+" --dry-run refuses a date that is none", func() {
			args := c.single("nonsense")

			res := s.run(unreachable(), slices.Insert(args, len(c.command), dryRun)...)

			s.requireRefused(res, c.name(), c.field())
		})
	}
}

// TestBatchGoesOn covers the lines around one with a wrong date.
func (s *DatesSuite) TestBatchGoesOn() {
	shared := s.env.shared
	account := s.storeAccount(shared)
	group, _ := s.storeTransaction(shared, withdrawal(account, "e2e date "+randomSuffix(), "2026-08-14", "1"))

	s.Run("transactions list --batch reports the date and sends the other lines", func() {
		good := `{"query":{"start":"2026-08-14","end":"2026-08-14","limit":1000}}` + "\n"
		stdin := good + `{"query":{"start":"2026-08-1x","end":"2026-08-14","limit":1000}}` + "\n" + good

		res := s.runWith(shared, cliInput{stdin: stdin}, "transactions", "list", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		s.Equal("invalid", lines[1].Result)
		s.True(strings.HasPrefix(lines[1].Error, "query start: "), lines[1].Error)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Contains(s.ids(s.items(s.decodeJSON(lines[i].Body), "data")), group)
		}
	})
}

// TestAccepted covers the one form that ff3 takes, with a leap day.
func (s *DatesSuite) TestAccepted() {
	shared := s.env.shared
	const day = "2028-02-29"
	account := s.storeAccount(shared)
	group, _ := s.storeTransaction(shared, withdrawal(account, "e2e leap day "+randomSuffix(), day, "1"))

	for _, args := range [][]string{
		{"insight", "expense-total", "--start", day, "--end", day},
		{"autocomplete", "get-accounts", "--date", day},
		{"chart", "get-balance", "--start", day, "--end", "2028-03-01"},
		{"rules", "test", "--start", day, "--end", day, s.storeRule(shared, s.storeRuleGroup(shared), "e2e", "e2e")},
		{"currencies", "list-account", "--date", day, "EUR"},
	} {
		s.Run(args[0]+" "+args[1]+" takes a leap day", func() {
			s.requireJSON(s.run(shared, args...))
		})
	}

	s.Run("transactions list takes a leap day and filters by it", func() {
		s.Contains(s.ids(s.allPages(shared, "transactions", "list", "--start", day, "--end", day)), group)
		s.NotContains(s.ids(s.allPages(shared, "transactions", "list", "--start", "2028-03-01")), group)
	})

	s.Run("recurrences trigger takes a day", func() {
		id, title := s.storeRecurrence(shared)

		created := s.items(s.requireJSON(s.run(shared, "recurrences", "trigger", "--date", "2030-03-01", id)), "data")

		s.Require().Len(created, 1)
		s.Equal(title+" transaction", s.str(s.items(created[0], "attributes", "transactions")[0], "description"))
	})

	s.Run("rules fire --dry-run plans the days", func() {
		res := s.run(shared, "rules", "fire", dryRun, "--start", day, "--end", "2028-12-31", unknownID)

		s.requirePlanned(res, `{"command":"rules fire","result":"planned","path":{"id":"`+unknownID+`"},`+
			`"query":{"start":"`+day+`","end":"2028-12-31"}}`)
	})
}

// TestBody covers dates in bodies, which keep their looser rule: the dates that `get` prints, many with a time, must do
// for `update`, and a transaction has a time.
func (s *DatesSuite) TestBody() {
	shared := s.env.shared
	account := s.storeAccount(shared)
	budget := s.storeBudget(shared)
	recurrence, _ := s.storeRecurrence(shared)
	bill, _ := s.storeBill(shared, "bills", "2026-01-31")
	tag := s.str(s.apiStore(shared, "/v1/tags", `{"tag":"e2e tag `+randomSuffix()+`","date":"2026-01-31"}`), "id")

	s.Run("transactions store takes a time with an offset, and Firefly III books it in its own time zone", func() {
		for date, want := range map[string]string{
			"2026-01-31T23:30:00-05:00": "2026-02-01T04:30:00+00:00",
			"2026-01-31T10:00:00+01:00": "2026-01-31T09:00:00+00:00",
		} {
			body := s.jsonBody(withdrawal(account, "e2e time "+randomSuffix(), date, "1"))

			stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "store"))

			s.Equal(want, s.str(s.items(stored, "data", "attributes", "transactions")[0], "date"))
		}
	})

	for _, tc := range []struct {
		group, id string
		fields    []string
	}{
		{"tags", tag, []string{"date"}},
		{"bills", bill, []string{"date"}},
		{"piggy-banks", s.storePiggyBank(shared, account), []string{"start_date"}},
		{"recurrences", recurrence, []string{"first_date", "repeat_until"}},
	} {
		s.Run(tc.group+" update takes the dates that get prints", func() {
			attributes := s.field(s.requireJSON(s.run(shared, tc.group, "get", tc.id)), "data", "attributes")
			body := map[string]any{}
			for _, field := range tc.fields {
				body[field] = s.str(attributes, field)
			}
			if tc.group == "recurrences" { // an update needs the transactions
				kept := s.str(s.items(attributes, "transactions")[0], "id")
				body["transactions"] = []any{map[string]string{"id": kept}}
			}

			res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, tc.group, "update", tc.id)

			updated := s.field(s.requireJSON(res), "data", "attributes")
			for _, field := range tc.fields {
				s.Equal(body[field], s.str(updated, field), field)
			}
		})
	}

	s.Run("transactions update takes the date that get prints", func() {
		id, journal := s.storeTransaction(shared,
			withdrawal(account, "e2e time "+randomSuffix(), "2026-01-31T10:00:00+00:00", "1"))
		split := func(res dockerResult) any {
			return s.items(s.requireJSON(res), "data", "attributes", "transactions")[0]
		}
		date := s.str(split(s.run(shared, "transactions", "get", id)), "date")
		body := s.jsonBody(map[string]any{"transactions": []any{
			map[string]any{"transaction_journal_id": journal, "date": date},
		}})

		res := s.runWith(shared, cliInput{stdin: body}, "transactions", "update", id)

		s.Equal(date, s.str(split(res), "date"))
	})

	s.Run("budgets update-limit takes the dates that list-limit prints", func() {
		limit := s.storeBudgetLimit(shared, budget, "2026-01-01", "2026-01-31", "5")
		listed := s.items(s.requireJSON(s.run(shared, "budgets", "list-limit", budget)), "data")
		s.Require().Len(listed, 1)
		dates := map[string]string{
			"start": s.str(listed[0], "attributes", "start"), "end": s.str(listed[0], "attributes", "end"),
		}

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(dates)}, "budgets", "update-limit", budget, limit)

		updated := s.field(s.requireJSON(res), "data", "attributes")
		s.Equal(dates["start"], s.str(updated, "start"))
		s.Equal(dates["end"], s.str(updated, "end"))
	})
}

// TestExchangeRates covers the commands that would change the rate of another day: 6.7.23 reads 2026-01-0x as
// 2025-12-31 and 2026 as the current day.
func (s *DatesSuite) TestExchangeRates() {
	shared := s.env.shared
	from, to := s.storeOwnCurrency(shared).code, s.storeOwnCurrency(shared).code
	path := "/v1/exchange-rates/" + from + "/" + to
	rates := func() map[string]string {
		status, res := s.api(shared, http.MethodGet, path+"?limit=100", "")
		s.Require().Equal(http.StatusOK, status, "list exchange rates: %v", res)
		byDay := map[string]string{}
		for _, rate := range s.items(res, "data") {
			byDay[s.str(rate, "attributes", "date")[:len(time.DateOnly)]] = s.decimal(s.str(rate, "attributes", "rate"))
		}

		return byDay
	}
	// The days around the current one too, in case midnight passes during the test.
	days := []string{"2025-12-31"}
	for offset := -1; offset <= 1; offset++ {
		days = append(days, time.Now().UTC().AddDate(0, 0, offset).Format(time.DateOnly))
	}
	// store creates the rates, or sets them again after a test that changed them, and returns them.
	store := func() map[string]string {
		for i, day := range days {
			status, res := s.api(shared, http.MethodPost, "/v1/exchange-rates", s.jsonBody(map[string]string{
				"from": from, "to": to, "date": day, "rate": strconv.Itoa(i + 2),
			}))
			s.Require().Equal(http.StatusOK, status, "store exchange rate: %v", res)
		}
		stored := rates()
		s.Require().Len(stored, len(days))

		return stored
	}

	for verb, body := range map[string]string{"update-on-date": `{"rate":"9"}`, "delete-on-date": ""} {
		for _, date := range []string{"2026-01-0x", "2026"} {
			s.Run(verb+" "+date+" changes no rate", func() {
				before := store()

				res := s.runWith(shared, cliInput{stdin: body}, "exchange-rates", verb, from, to, date)

				// First the rates, because they are what must not be lost.
				s.Equal(before, rates())
				s.requireRefused(res, "exchange-rates "+verb, "<date>")
			})

			s.Run(verb+" --batch with "+date+" changes no rate", func() {
				before := store()
				envelope := map[string]any{"path": map[string]string{"from": from, "to": to, "date": date}}
				if body != "" {
					envelope["body"] = json.RawMessage(body)
				}

				res := s.runWith(shared, cliInput{stdin: s.jsonBody(envelope) + "\n"}, "exchange-rates", verb, "--batch")

				s.Equal(before, rates())
				lines := s.batch(res)
				s.Require().Len(lines, 1, res.stdout)
				s.Equal("invalid", lines[0].Result)
				s.True(strings.HasPrefix(lines[0].Error, "path date: "), lines[0].Error)
			})
		}
	}
}
