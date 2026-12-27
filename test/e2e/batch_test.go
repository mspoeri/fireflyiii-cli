//go:build e2e

package e2e_test

// BatchSuite covers the batch group. `batch finish` processes every uncompleted journal of the owner, so every test of
// the group runs on a fresh instance (docs/development.md, "Writing end-to-end tests"), the usage errors included.
//
// A journal is uncompleted when its transaction was stored with batch_submission, a field that the server reads but
// the spec's TransactionStore lacks; the fixture therefore stores it through the API, not the CLI. Until the batch is
// finished, the server keeps the running balance of the journal dirty.
type BatchSuite struct {
	groupSuite
}

// storeUncompleted stores a withdrawal with the description on an own asset account of f as part of a batch, through
// the API, and returns a function that reads the first split of its transaction group through the API.
func (s *BatchSuite) storeUncompleted(f *firefly, description string) func() any {
	s.T().Helper()

	body := withdrawal(s.storeAccount(f), description, "2026-05-03", "5")
	body["batch_submission"] = true
	group, _ := s.storeTransaction(f, body)

	return func() any {
		data := s.apiData(f, "/v1/transactions/"+group)
		s.Require().NotNil(data, "transaction %s", group)

		return s.items(data, "attributes", "transactions")[0]
	}
}

// storeRenameRule creates a rule group and in it a rule that sets the description of a stored journal whose
// description contains marker to renamed, on f through the API, not the CLI. The server defers the rules of a batch
// submission until `batch finish --apply-rules`.
func (s *BatchSuite) storeRenameRule(f *firefly, marker, renamed string) {
	s.T().Helper()

	group := s.str(s.apiStore(f, "/v1/rule-groups", `{"title":"e2e rule group `+randomSuffix()+`"}`), "id")
	s.apiStore(f, "/v1/rules", s.jsonBody(map[string]any{
		"title":         "e2e rule " + randomSuffix(),
		"rule_group_id": group,
		"trigger":       "store-journal",
		"triggers":      []any{map[string]string{"type": "description_contains", "value": marker}},
		"actions":       []any{map[string]string{"type": "set_description", "value": renamed}},
	}))
}

// TestFinish uses a fresh instance, because `batch finish` processes all uncompleted journals of the owner.
func (s *BatchSuite) TestFinish() {
	fresh := s.env.fresh(s.T())

	s.Run("finish processes the uncompleted journal, prints nothing, and its running balance is computed", func() {
		split := s.storeUncompleted(fresh, "e2e batch "+randomSuffix())
		s.Require().Equal(true, s.field(split(), "source_balance_dirty"), "precondition: the batch is not finished")

		res := s.run(fresh, "batch", "finish")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Equal(false, s.field(split(), "source_balance_dirty"))
		s.equalDecimal("-5", s.str(split(), "source_balance_after"))
	})

	s.Run("finish without --apply-rules completes the journal and does not run the rules", func() {
		marker := "e2e marker " + randomSuffix()
		description := marker + " kept"
		s.storeRenameRule(fresh, marker, "e2e renamed "+randomSuffix())
		split := s.storeUncompleted(fresh, description)
		s.Require().Equal(description, s.str(split(), "description"), "precondition: the rule has not run")

		res := s.run(fresh, "batch", "finish")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Equal(false, s.field(split(), "source_balance_dirty"))
		s.Equal(description, s.str(split(), "description"), "the rule must not run")
	})

	s.Run("finish --apply-rules runs the rules on the uncompleted journal", func() {
		marker := "e2e marker " + randomSuffix()
		renamed := "e2e renamed " + randomSuffix()
		s.storeRenameRule(fresh, marker, renamed)
		split := s.storeUncompleted(fresh, marker+" renamed")
		s.Require().Equal(marker+" renamed", s.str(split(), "description"), "precondition: the rule has not run")

		res := s.run(fresh, "batch", "finish", "--apply-rules")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Equal(false, s.field(split(), "source_balance_dirty"))
		s.Equal(renamed, s.str(split(), "description"), "the rule must rename the journal")
	})

	s.Run("finish without uncompleted journals prints nothing", func() {
		res := s.run(fresh, "batch", "finish")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
	})

	s.Run("finish --batch sends one request per envelope and reports empty results", func() {
		res := s.runWith(fresh, cliInput{stdin: "{}\n{}\n"}, "batch", "finish", "--batch")

		s.Require().Zero(res.exitCode, res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 2, res.stdout)
		for i, line := range lines {
			s.Equal("-", line.Input)
			s.Equal(i+1, line.Line)
			s.Equal("ok", line.Result)
			s.Equal("empty", line.Kind)
			s.Equal("null", string(line.Body))
			s.Empty(line.Error)
		}
	})

	s.Run("finish with a positional argument is a usage error", func() {
		s.requireUsage(s.run(fresh, "batch", "finish", "extra"),
			`error: usage error: batch finish: unexpected argument "extra", see 'ff3 help batch finish'`)
	})

	s.Run("finish with an unknown flag is an invalid flag", func() {
		s.requireUsage(s.run(fresh, "batch", "finish", "--bogus"),
			"error: invalid flag: flag provided but not defined: -bogus")
	})

	s.Run("help batch lists the verb of the group", func() {
		res := s.run(fresh, "help", "batch")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Contains(res.stdout, "finish")
	})

	s.Run("help batch finish lists the flag with its batch query key", func() {
		s.requireOperationHelp(s.run(fresh, "help", "batch", "finish"), operationHelp{
			usage:   "Usage: ff3 [global flags] batch finish [flags]",
			flags:   []helpFlag{{entry: "--apply-rules", key: "apply_rules"}, batchFlag()},
			changes: true,
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(fresh, "batch", "start"),
			`error: usage error: unknown command "batch start", see 'ff3 help batch'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(fresh, "batch"), "error: usage error: no command given, see 'ff3 help batch'")
	})
}
