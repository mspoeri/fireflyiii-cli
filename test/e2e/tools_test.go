//go:build e2e

package e2e_test

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
)

const (
	// linkCommand is the command `tools link-transactions` as it appears in messages.
	linkCommand = "tools link-transactions"
	// refund and refunds are the name and the outward text of a link type that every Firefly III has.
	refund  = "Refund"
	refunds = "(partially) refunds"
)

// ToolsSuite covers the tools group, the commands that need several requests. All suites share the links of the owner,
// so every test links only transactions it booked itself, in December 2026 on its own accounts.
type ToolsSuite struct {
	groupSuite
}

// ownTransaction is a transaction of one split that a test booked.
type ownTransaction struct {
	// id is the id of the transaction group, which the command takes; journal is the id of its split, which a link has.
	id, journal string
	description string
	// date and amount are as the server writes them. Only the tests of `tools edit-transactions` set them.
	date, amount string
}

// newPair books two transactions on f. Their ids differ from their journal ids, so that a mix-up of the two is noticed.
func (s *ToolsSuite) newPair(f *firefly) (ownTransaction, ownTransaction) {
	s.T().Helper()

	// Each further split takes a journal id but no group id, so from here on the journal ids are ahead.
	s.storeSplit(f)
	from, to := s.newTransaction(f), s.newTransaction(f)
	s.Require().NotEqual(from.id, from.journal)
	s.Require().NotEqual(to.id, to.journal)

	return from, to
}

// newTransaction books a transaction of one split on f, with characters in its description that JSON or HTML escapes.
func (s *ToolsSuite) newTransaction(f *firefly) ownTransaction {
	s.T().Helper()

	description := `e2e "linked" <ü> & ` + randomSuffix()
	id, journal := s.storeTransaction(f, withdrawal(s.storeAccount(f), description, "2026-12-07", "1"))

	return ownTransaction{id: id, journal: journal, description: description}
}

// storeSplit books a transaction of two splits on f and returns its id and the journal ids of the splits.
func (s *ToolsSuite) storeSplit(f *firefly) (string, []string) {
	s.T().Helper()

	account, title := s.storeAccount(f), "e2e split "+randomSuffix()
	splits := make([]any, 0, 2)
	for _, part := range []string{" one", " two"} {
		splits = append(splits, map[string]any{
			"type": "withdrawal", "description": title + part, "date": "2026-12-07", "amount": "1",
			"source_id": account, "destination_name": title + " shop",
		})
	}
	group := s.apiStore(f, "/v1/transactions", s.jsonBody(map[string]any{"group_title": title, "transactions": splits}))
	stored := s.items(group, "attributes", "transactions")
	journals := make([]string, 0, len(stored))
	for _, split := range stored {
		journals = append(journals, s.str(split, "transaction_journal_id"))
	}
	s.Require().Len(journals, 2)

	return s.str(group, "id"), journals
}

// storeLink links from and to with the type typeName on f through the API, not the CLI, so that from is the subject of
// the sentence, and returns the id of the link. The subject is the inward transaction, see
// [TransactionLinksSuite.TestWebInterface].
func (s *ToolsSuite) storeLink(f *firefly, typeName string, from, to ownTransaction) string {
	s.T().Helper()

	return s.str(s.apiStore(f, "/v1/transaction-links",
		s.jsonBody(linkBody(s.linkTypes(f)[typeName], from.journal, to.journal))), "id")
}

// linkTypes returns the ids of all link types on f by name, read through the API.
func (s *ToolsSuite) linkTypes(f *firefly) map[string]string {
	s.T().Helper()

	types := map[string]string{}
	for _, item := range s.apiAll(f, "/v1/link-types", nil) {
		types[s.str(item, "attributes", "name")] = s.str(item, "id")
	}

	return types
}

// link runs `ff3 tools link-transactions --type typeName flags... from to` against f.
func (s *ToolsSuite) link(f *firefly, typeName, from, to string, flags ...string) dockerResult {
	s.T().Helper()

	return s.run(f, slices.Concat([]string{"tools", "link-transactions", "--type", typeName}, flags,
		[]string{from, to})...)
}

// linkLine returns the output line of the command for the result, the link type with its outward text and the two
// transactions. linkID is empty if there is no link.
func (s *ToolsSuite) linkLine(result, typeName, outward string, from, to ownTransaction, linkID string) string {
	s.T().Helper()

	line := map[string]any{
		"command": linkCommand,
		"result":  result,
		"type":    typeName,
		"from":    map[string]string{"id": from.id, "journal_id": from.journal, "description": from.description},
		"to":      map[string]string{"id": to.id, "journal_id": to.journal, "description": to.description},
		"text":    from.id + " " + outward + " " + to.id,
	}
	if linkID != "" {
		line["link_id"] = linkID
	}

	return s.jsonBody(line)
}

// requireLine requires exit code 0 and exactly the line want on stdout. The order of the keys does not matter.
func (s *ToolsSuite) requireLine(res dockerResult, want string) {
	s.T().Helper()

	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
	s.Require().Equal(1, strings.Count(res.stdout, "\n"), "lines on stdout:\n%s", res.stdout)
	s.Require().True(strings.HasSuffix(res.stdout, "\n"), "end of the line: %q", res.stdout)
	s.Require().JSONEq(want, res.stdout)
}

// requireLinked requires that res reports the new link of the type typeName with the subject from, and that on f this
// link is the only one of to and has from as its inward side. It returns the id of the link.
func (s *ToolsSuite) requireLinked(f *firefly, res dockerResult, typeName, outward string, from, to ownTransaction,
) string {
	s.T().Helper()

	id := s.str(s.requireJSON(res), "link_id")
	s.requireLine(res, s.linkLine("ok", typeName, outward, from, to, id))
	s.Require().Equal([]string{id}, s.journalLinks(f, to.journal))
	s.Require().Contains(s.journalLinks(f, from.journal), id)
	attributes := s.linkAttributes(f, id)
	s.Require().Equal(from.journal, s.str(attributes, "inward_id"), "the first transaction is the inward one")
	s.Require().Equal(to.journal, s.str(attributes, "outward_id"))
	s.Require().Equal(s.linkTypes(f)[typeName], s.str(attributes, "link_type_id"))

	return id
}

// requireNoLink requires that none of the journals has a link on f.
func (s *ToolsSuite) requireNoLink(f *firefly, journals ...string) {
	s.T().Helper()

	for _, journal := range journals {
		s.Require().Empty(s.journalLinks(f, journal), "links of the journal %s", journal)
	}
}

// requireRefused requires that the command fails with exit code 1 and an error that matches every one of patterns,
// both in a real run and with `--dry-run`.
func (s *ToolsSuite) requireRefused(f *firefly, typeName, from, to string, patterns ...string) {
	s.T().Helper()

	for _, flags := range [][]string{{dryRun}, nil} {
		res := s.link(f, typeName, from, to, flags...)
		s.requireFailure(res, 1, `(?m)^error: `)
		for _, pattern := range patterns {
			s.Require().Regexp(pattern, res.stderr, "flags %v", flags)
		}
	}
}

// word returns a regular expression that finds text only if no letter or digit is next to it, so that the id 12 is not
// found in 112.
func word(text string) string {
	return `(^|[^\pL\pN])` + regexp.QuoteMeta(text) + `($|[^\pL\pN])`
}

func (s *ToolsSuite) TestLink() {
	shared := s.env.shared

	s.Run("the first transaction is the subject, in the output, in the link and in the web interface", func() {
		from, to := s.newPair(shared)

		s.requireLinked(shared, s.link(shared, refund, from.id, to.id), refund, refunds, from, to)

		s.Equal([]string{refunds + " " + to.id}, s.shownLinks(shared, from.id))
		s.Equal([]string{"is (partially) refunded by " + from.id}, s.shownLinks(shared, to.id))
	})

	s.Run("the order of the arguments counts, not that of the ids", func() {
		older, newer := s.newPair(shared)

		s.requireLinked(shared, s.link(shared, refund, newer.id, older.id), refund, refunds, newer, older)
	})

	s.Run("a type that the user created gives the sentence its outward text", func() {
		from, to := s.newPair(shared)
		name := newLinkTypeName()
		s.apiStore(shared, "/v1/link-types", linkType(name))

		s.requireLinked(shared, s.link(shared, name, from.id, to.id), name, name+" outward", from, to)
	})

	s.Run("the type ignores case, and the output has the name of the server", func() {
		from, to := s.newPair(shared)

		s.requireLinked(shared, s.link(shared, "rEFUND", from.id, to.id), refund, refunds, from, to)
	})

	s.Run("a link to another transaction does not count as this link", func() {
		from, to := s.newPair(shared)
		other := s.newTransaction(shared)
		s.storeLink(shared, refund, from, other)

		s.requireLinked(shared, s.link(shared, refund, from.id, to.id), refund, refunds, from, to)
	})
}

func (s *ToolsSuite) TestDryRun() {
	shared := s.env.shared

	s.Run("--dry-run prints the planned link and creates nothing", func() {
		from, to := s.newPair(shared)

		res := s.link(shared, refund, from.id, to.id, dryRun)

		s.requireLine(res, s.linkLine("planned", refund, refunds, from, to, ""))
		s.requireNoLink(shared, from.journal, to.journal)
	})

	s.Run("--dry-run needs the address and the token, because it reads the transactions", func() {
		res := runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{},
			"tools", "link-transactions", "--type", refund, dryRun, "1", "2")

		s.requireFailure(res, 2, `(?m)^error: invalid configuration: firefly not configured: `)
	})
}

func (s *ToolsSuite) TestUnchanged() {
	shared := s.env.shared

	s.Run("a second run reports the link of the first one and creates nothing", func() {
		from, to := s.newPair(shared)
		id := s.requireLinked(shared, s.link(shared, refund, from.id, to.id), refund, refunds, from, to)

		res := s.link(shared, refund, from.id, to.id)

		s.requireLine(res, s.linkLine("unchanged", refund, refunds, from, to, id))
		s.Equal([]string{id}, s.journalLinks(shared, from.journal))
		s.Equal([]string{id}, s.journalLinks(shared, to.journal))
	})

	s.Run("a link that did not come from the command is found too and keeps its notes, also with --dry-run", func() {
		from, to := s.newPair(shared)
		id := s.storeLink(shared, refund, from, to)
		before := s.linkAttributes(shared, id)

		for _, flags := range [][]string{{dryRun}, nil} {
			res := s.link(shared, "refund", from.id, to.id, flags...)

			s.requireLine(res, s.linkLine("unchanged", refund, refunds, from, to, id))
		}
		s.Equal(before, s.linkAttributes(shared, id))
		s.Equal([]string{id}, s.journalLinks(shared, from.journal))
	})

	// The two texts of Related are the same, so its sentence is true in both directions.
	s.Run("a link of a type with one text for both directions is found in the opposite direction too", func() {
		from, to := s.newPair(shared)
		id := s.storeLink(shared, "Related", to, from)
		before := s.linkAttributes(shared, id)

		for _, flags := range [][]string{{dryRun}, nil} {
			res := s.link(shared, "Related", from.id, to.id, flags...)

			s.requireLine(res, s.linkLine("unchanged", "Related", "relates to", from, to, id))
		}
		s.Equal(before, s.linkAttributes(shared, id))
		s.Equal([]string{id}, s.journalLinks(shared, from.journal))
		s.Equal([]string{id}, s.journalLinks(shared, to.journal))
	})
}

func (s *ToolsSuite) TestRefused() {
	shared := s.env.shared

	s.Run("an unknown type lists the names of all types", func() {
		from, to := s.newPair(shared)
		own, unknown := newLinkTypeName(), newLinkTypeName()
		s.apiStore(shared, "/v1/link-types", linkType(own))
		types := s.linkTypes(shared)
		s.Require().Contains(types, own)
		patterns := make([]string, 0, len(types)+1)
		patterns = append(patterns, word(unknown))
		for name := range types {
			patterns = append(patterns, word(name))
		}

		s.requireRefused(shared, unknown, from.id, to.id, patterns...)
		s.requireNoLink(shared, from.journal, to.journal)
	})

	// Firefly III accepts names that differ only in case. The command must not choose one of them.
	s.Run("a type that fits several names only without their case is refused, the exact name works", func() {
		from, to := s.newPair(shared)
		lower := newLinkTypeName()
		upper := strings.ToUpper(lower)
		s.apiStore(shared, "/v1/link-types", linkType(lower))
		s.apiStore(shared, "/v1/link-types", linkType(upper))

		s.requireRefused(shared, "E2E"+strings.TrimPrefix(lower, "e2e"), from.id, to.id, word(lower), word(upper))
		s.requireNoLink(shared, from.journal, to.journal)

		s.requireLinked(shared, s.link(shared, upper, from.id, to.id), upper, upper+" outward", from, to)
	})

	s.Run("a link in the opposite direction is an error that shows its sentence, if the type has two texts", func() {
		from, to := s.newPair(shared)
		id := s.storeLink(shared, refund, to, from)

		s.requireRefused(shared, refund, from.id, to.id, word(to.id+" "+refunds+" "+from.id))
		s.Equal([]string{id}, s.journalLinks(shared, from.journal))
	})

	// Firefly III allows only one link between two transactions, whatever its type. A dry run must not promise a second.
	s.Run("a link of another type between the two is an error that shows its sentence", func() {
		from, to := s.newPair(shared)
		id := s.storeLink(shared, refund, from, to)

		s.requireRefused(shared, "Paid", from.id, to.id, word(from.id+" "+refunds+" "+to.id))
		s.Equal([]string{id}, s.journalLinks(shared, from.journal))
	})

	// Firefly III keeps the links of a deleted link type, and they still block the pair.
	s.Run("a link whose type is deleted is an error with its id, and the pair can be linked after its deletion", func() {
		from, to := s.newPair(shared)
		name := newLinkTypeName()
		linkTypeID := s.str(s.apiStore(shared, "/v1/link-types", linkType(name)), "id")
		id := s.storeLink(shared, name, from, to)
		status, _ := s.api(shared, http.MethodDelete, "/v1/link-types/"+linkTypeID, "")
		s.Require().Equal(http.StatusNoContent, status, "delete the link type")

		s.requireRefused(shared, refund, from.id, to.id, `(?m)^error: already linked: link `+id+
			`, whose type no longer exists; delete it with 'ff3 transaction-links delete'$`)
		s.Equal([]string{id}, s.journalLinks(shared, from.journal))

		deleted := s.run(shared, "transaction-links", "delete", id)
		s.Require().Zero(deleted.exitCode, deleted.stderr)
		s.requireLinked(shared, s.link(shared, refund, from.id, to.id), refund, refunds, from, to)
	})

	s.Run("a transaction with several splits is refused with its journal ids and the command for one split", func() {
		single := s.newTransaction(shared)
		split, journals := s.storeSplit(shared)
		patterns := []string{word(split), word(journals[0]), word(journals[1]), "ff3 transaction-links store"}

		s.requireRefused(shared, refund, split, single.id, patterns...)
		s.requireRefused(shared, refund, single.id, split, patterns...)
		s.requireNoLink(shared, single.journal, journals[0], journals[1])
	})

	s.Run("a transaction that does not exist is an error that names its id", func() {
		single := s.newTransaction(shared)

		s.requireRefused(shared, refund, unknownID, single.id, "not found", word(unknownID))
		s.requireRefused(shared, refund, single.id, unknownID, "not found", word(unknownID))
		s.requireNoLink(shared, single.journal)
	})
}

func (s *ToolsSuite) TestUsage() {
	shared := s.env.shared
	from, to := s.newPair(shared)
	seeHelp := ", see 'ff3 help " + linkCommand + "'"

	for name, tc := range map[string]struct {
		args []string
		line string
	}{
		"no argument": {
			args: []string{"--type", refund},
			line: "error: usage error: " + linkCommand + ": missing argument <from-id>" + seeHelp,
		},
		"one argument": {
			args: []string{"--type", refund, from.id},
			line: "error: usage error: " + linkCommand + ": missing argument <to-id>" + seeHelp,
		},
		"three arguments": {
			args: []string{"--type", refund, from.id, to.id, "3"},
			line: "error: usage error: " + linkCommand + `: unexpected argument "3"` + seeHelp,
		},
		"no type": {
			args: []string{from.id, to.id},
			line: missingFlagsLine(linkCommand, "flag --type"),
		},
		"the type twice": {
			args: []string{"--type", refund, "--type", "Paid", from.id, to.id},
			line: "error: usage error: " + linkCommand + ": --type given more than once" + seeHelp,
		},
	} {
		s.Run(name+" is a usage error", func() {
			s.requireUsage(s.run(shared, append([]string{"tools", "link-transactions"}, tc.args...)...), tc.line)
			s.requireNoLink(shared, from.journal, to.journal)
		})
	}

	s.Run("the same id twice is a usage error, also with --dry-run", func() {
		for _, flags := range [][]string{{dryRun}, nil} {
			// Zeros at the start have no meaning.
			for _, again := range []string{from.id, "0" + from.id} {
				res := s.link(shared, refund, from.id, again, flags...)

				s.requireFailure(res, 2, `(?m)^error: usage error: `+linkCommand+`: .*`+word(from.id))
			}
		}
		s.requireNoLink(shared, from.journal)
	})

	// The last one would name an own transaction if it was read as a number.
	for _, id := range []string{"abc", "0", "2147483647", "+" + from.id} {
		s.Run("the id "+id+" is a usage error, in both places and with --dry-run", func() {
			pattern := func(argument string) string {
				return `(?m)^error: usage error: ` + linkCommand + `: <` + argument + `>: ` + notAnID + `$`
			}

			for _, flags := range [][]string{{dryRun}, nil} {
				s.requireFailure(s.link(shared, refund, id, to.id, flags...), 2, pattern("from-id"))
				s.requireFailure(s.link(shared, refund, to.id, id, flags...), 2, pattern("to-id"))
			}
			s.requireNoLink(shared, from.journal, to.journal)
		})
	}

	s.Run("an empty type is a usage error", func() {
		s.requireFailure(s.link(shared, "", from.id, to.id), 2,
			`(?m)^error: usage error: `+linkCommand+`: --type: empty value`)
		s.requireNoLink(shared, from.journal, to.journal)
	})

	for _, flag := range []string{"--batch", printFields} {
		s.Run("the command has no "+flag, func() {
			s.requireFailure(s.link(shared, refund, from.id, to.id, flag), 2, `(?m)^error: .*`+flag[1:]+`\b`)
			s.requireNoLink(shared, from.journal, to.journal)
		})
	}
}

func (s *ToolsSuite) TestReadOnly() {
	shared := s.env.shared

	s.Run("--read-only refuses the command, and nothing is created", func() {
		from, to := s.newPair(shared)

		res := s.run(shared, readOnlyFlag, "tools", "link-transactions", "--type", refund, from.id, to.id)

		s.requireUsage(res, readOnlyLine(linkCommand))
		s.requireNoLink(shared, from.journal, to.journal)
	})

	s.Run("it is reported before missing settings", func() {
		res := runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{},
			readOnlyFlag, "tools", "link-transactions", "--type", refund, "1", "2")

		s.requireUsage(res, readOnlyLine(linkCommand))
	})

	s.Run("--read-only allows the dry run, which creates nothing", func() {
		from, to := s.newPair(shared)

		res := s.run(shared, readOnlyFlag, "tools", "link-transactions", "--type", refund, dryRun, from.id, to.id)

		s.requireLine(res, s.linkLine("planned", refund, refunds, from, to, ""))
		s.requireNoLink(shared, from.journal, to.journal)
	})
}

func (s *ToolsSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help lists the group", func() {
		res := s.run(shared, "help")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Regexp(`(?m)^  tools +\S`, res.stdout)
	})

	s.Run("help tools lists the verb", func() {
		res := s.run(shared, "help", "tools")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Contains(res.stdout, "Usage: ff3 [global flags] tools <verb> [flags] [args]\n")
		s.Regexp(`(?m)^  link-transactions +\S`, res.stdout)
	})

	s.Run("help tools link-transactions lists both arguments, --type and --dry-run, and no other flag", func() {
		s.requireOperationHelp(s.run(shared, "help", "tools", "link-transactions"), operationHelp{
			usage:   "Usage: ff3 [global flags] tools link-transactions [flags] <from-id> <to-id>",
			args:    []string{"<from-id>", "<to-id>"},
			flags:   []helpFlag{{entry: "--type string", required: true}},
			changes: true,
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "tools", "frob"),
			`error: usage error: unknown command "tools frob", see 'ff3 help tools'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "tools"), "error: usage error: no command given, see 'ff3 help tools'")
	})
}
