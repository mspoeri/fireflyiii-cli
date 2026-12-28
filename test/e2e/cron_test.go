//go:build e2e

package e2e_test

import "strings"

// CronSuite covers the cron group. `cron get` runs the jobs of every user, books recurring transactions and records
// when it ran, so it runs only on a fresh instance (docs/development.md, "Writing end-to-end tests"); only the help is
// read on the shared one.
type CronSuite struct {
	groupSuite
}

// cronJobs returns the jobs in the answer of `cron get`, each a list with one result per user. exchange_rates is
// left out: it stays empty because a new instance does not download exchange rates.
func cronJobs() []string {
	return []string{"recurring_transactions", "auto_budgets", "bill_notifications", "webhooks"}
}

// requireFired requires that in the answer cron of `cron get` every job of [cronJobs] ran for the only user, the
// owner, exactly if fired is true, and that none reports an error.
func (s *CronSuite) requireFired(cron any, fired bool) {
	s.T().Helper()

	for _, job := range cronJobs() {
		results := s.items(cron, job)
		s.Require().Len(results, 1, "results of %s", job)
		s.Require().Equal(fired, s.field(results[0], "job_fired"), "job_fired of %s: %v", job, results[0])
		s.Require().Equal(false, s.field(results[0], "job_errored"), "job_errored of %s: %v", job, results[0])
	}
}

// recurrenceDates returns the days (YYYY-MM-DD) of the transactions that the recurrence id on f created, read through
// the API.
func (s *CronSuite) recurrenceDates(f *firefly, id string) []string {
	s.T().Helper()

	dates := []string{}
	for _, group := range s.apiAll(f, "/v1/recurrences/"+id+"/transactions", nil) {
		for _, split := range s.items(group, "attributes", "transactions") {
			day, _, _ := strings.Cut(s.str(split, "date"), "T")
			dates = append(dates, day)
		}
	}

	return dates
}

// TestGet uses one fresh instance. Its subtests run in written order: whether a job fires depends on the run before.
func (s *CronSuite) TestGet() {
	fresh := s.env.fresh(s.T())
	token := fresh.cronToken

	s.Run("a wrong token is unauthorized, and the token is not in the output", func() {
		wrong := strings.Repeat("x", len(token))

		res := s.run(fresh, "cron", "get", wrong)

		s.requireFailure(res, 1, `(?m)^error: firefly api: unauthorized: Unauthenticated\.; check FIREFLY_TOKEN, `+
			`or <cliToken> if FIREFLY_TOKEN is right$`)
		s.NotContains(res.stderr, wrong)
	})

	// That "get runs every job on a new instance" passes after these two subtests proves that they sent nothing: the
	// jobs do not run twice on a day.
	s.Run("get with --read-only or FIREFLY_READ_ONLY is a usage error", func() {
		s.requireUsage(s.run(fresh, readOnlyFlag, "cron", "get", token), readOnlyLine("cron get"))
		s.requireUsage(s.runWith(fresh, cliInput{env: map[string]string{envReadOnly: "true"}}, "cron", "get", token),
			readOnlyLine("cron get"))
	})

	s.Run("get --dry-run plans the request, and the token is not in the output", func() {
		res := s.run(fresh, "cron", "get", dryRun, "--force", token)

		s.requirePlanned(res, `{"command":"cron get","result":"planned","path":{"cliToken":"[cron token]"},`+
			`"query":{"force":"true"}}`)
		s.NotContains(res.stdout+res.stderr, token)
	})

	s.Run("get runs every job on a new instance", func() {
		s.requireFired(s.requireJSON(s.run(fresh, "cron", "get", token)), true)
	})

	s.Run("get does not run the jobs again on the same day", func() {
		s.requireFired(s.requireJSON(s.run(fresh, "cron", "get", token)), false)
	})

	s.Run("get --force runs the jobs again", func() {
		s.requireFired(s.requireJSON(s.run(fresh, "cron", "get", "--force", token)), true)
	})

	s.Run("get --force --date books the recurrence that is due on that day, and only then", func() {
		id, _ := s.storeRecurrence(fresh)

		s.requireFired(s.requireJSON(s.run(fresh, "cron", "get", "--force", "--date", "2030-02-02", token)), true)
		s.Require().Empty(s.recurrenceDates(fresh, id), "the recurrence is not due on 2030-02-02")

		s.requireFired(s.requireJSON(s.run(fresh, "cron", "get", "--force", "--date", "2030-02-01", token)), true)
		s.Equal([]string{"2030-02-01"}, s.recurrenceDates(fresh, id))
	})

	s.Run("a date that is no date is a usage error, and the token is not in the output", func() {
		for _, date := range []string{"nonsense", "tomorrow", "2026-01-31T00:00:00+01:00", "2026-01-01 " + dryRun} {
			res := s.run(fresh, "cron", "get", "--date="+date, token)

			s.requireFailure(res, 2, `(?m)^error: usage error: cron get: --date: `)
			s.NotContains(res.stderr, token)
		}
	})

	s.Run("a date that is too early is rejected with the field message, and the token is not in the output", func() {
		res := s.run(fresh, "cron", "get", "--date", "1970-01-01", token)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The date must be a date after 1970-01-02\.\n`+
			`  date: The date must be a date after 1970-01-02\.$`)
		s.NotContains(res.stderr, token)
	})

	s.Run("get --batch takes the token from the path and the flags from the query of each envelope", func() {
		stdin := `{"path":{"cliToken":"` + token + `"},"query":{"force":true}}` + "\n" +
			`{"path":{"cliToken":"` + strings.Repeat("x", len(token)) + `"}}` + "\n" +
			`{"path":{"cliToken":"` + token + `"}}` + "\n"

		res := s.runWith(fresh, cliInput{stdin: stdin}, "cron", "get", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		s.Equal("ok", lines[0].Result)
		s.requireFired(s.decodeJSON(lines[0].Body), true)
		s.Equal("failed", lines[1].Result)
		s.Equal("unauthorized", lines[1].Kind)
		s.Equal("Unauthenticated.", lines[1].Error)
		s.Equal("ok", lines[2].Result)
		s.requireFired(s.decodeJSON(lines[2].Body), false)
	})

	s.Run("get without the token is a usage error", func() {
		s.requireUsage(s.run(fresh, "cron", "get"),
			"error: usage error: cron get: missing argument <cliToken>, see 'ff3 help cron get'")
	})

	s.Run("get with an extra argument is a usage error", func() {
		s.requireUsage(s.run(fresh, "cron", "get", token, "x"),
			`error: usage error: cron get: unexpected argument "x", see 'ff3 help cron get'`)
	})
}

func (s *CronSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help cron lists the verb of the group", func() {
		res := s.run(shared, "help", "cron")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Contains(res.stdout, "get")
	})

	s.Run("help cron get prints the argument and the flags, the boolean without a type word", func() {
		s.requireOperationHelp(s.run(shared, "help", "cron", "get"), operationHelp{
			usage:   "Usage: ff3 [global flags] cron get [flags] <cliToken>",
			args:    []string{"<cliToken>"},
			flags:   []helpFlag{{entry: "--date string"}, {entry: "--force"}, batchFlag()},
			changes: true,
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "cron", "run"),
			`error: usage error: unknown command "cron run", see 'ff3 help cron'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "cron"), "error: usage error: no command given, see 'ff3 help cron'")
	})
}
