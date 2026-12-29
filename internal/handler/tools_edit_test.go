//go:build unit

package handler_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// editAPI is a Firefly III with the transaction 12 of one split.
type editAPI struct {
	fakeAPI

	// category is the one in the answer to the update.
	category string
	// notUpdatable is that of the transaction.
	notUpdatable error
	queryErr     error
	// names are those of all tags and all categories.
	names []string
	// errs holds errors by the name of the method.
	errs map[string]error
	got  []string
}

func (*editAPI) Operations() []port.FireflyOperation {
	return []port.FireflyOperation{{ID: "getTransaction"}, {ID: "updateTransaction", Changes: true}}
}

func (*editAPI) StoredText(_ port.TextField, text string) string { return strings.TrimSpace(text) }

func (*editAPI) MaxLength(port.TextField) int { return 6 }

func (a *editAPI) CheckQuery(string) error { return a.queryErr }

// called records the call of a method and returns its error.
func (a *editAPI) called(method string) error {
	a.got = append(a.got, method)

	return a.errs[method]
}

func (a *editAPI) Names(context.Context, port.TextField) ([]string, error) {
	return a.names, a.called("Names")
}

// editedSplit has a description with characters that HTML escapes.
func editedSplit() port.Split {
	return port.Split{JournalID: "14", Description: "a <b>", Date: "2026-07-03T00:00:00+02:00", Amount: "1.00"}
}

func (a *editAPI) SearchTransactions(context.Context, string) ([]port.FoundTransaction, error) {
	return []port.FoundTransaction{{ID: "12", Splits: []port.Split{editedSplit()}}}, a.called("SearchTransactions")
}

func (a *editAPI) Transaction(context.Context, string) (port.Transaction, error) {
	notes := "n"
	split := port.StoredSplit{Split: editedSplit(), Tags: []string{"x"}, Notes: &notes}

	return port.Transaction{ID: "12", Splits: []port.StoredSplit{split}, NotUpdatable: a.notUpdatable},
		a.called("Transaction")
}

func (a *editAPI) UpdateTransaction(
	context.Context, *port.Transaction, []port.SplitChange,
) (port.Transaction, error) {
	notes := "n\n\nm"
	split := port.StoredSplit{Split: editedSplit(), Tags: []string{"y"}, Category: &a.category, Notes: &notes}

	return port.Transaction{ID: "12", Splits: []port.StoredSplit{split}}, a.called("UpdateTransaction")
}

type ToolsEditSuite struct {
	suite.Suite

	api      *editAPI
	readOnly bool
	out      strings.Builder
	log      strings.Builder
}

func TestToolsEdit(t *testing.T) {
	suite.Run(t, new(ToolsEditSuite))
}

func (s *ToolsEditSuite) SetupTest() { s.SetupSubTest() }

func (s *ToolsEditSuite) SetupSubTest() {
	s.api = &editAPI{category: "Food", errs: map[string]error{}}
	s.readOnly = false
	s.out.Reset()
	s.log.Reset()
}

func edit(dryRun bool, query map[string][]string) cli.Invocation {
	return cli.Invocation{Group: "tools", Verb: "edit-transactions", Query: query, DryRun: dryRun}
}

func fullEdit(dryRun bool) cli.Invocation {
	return edit(dryRun, map[string][]string{
		"query": {"q"}, "add-tag": {"y"}, "remove-tag": {"x"}, "category": {"Food"}, "append-note": {"m"},
	})
}

func (s *ToolsEditSuite) runTo(out io.Writer, inv cli.Invocation) error {
	s.T().Helper()
	svc := domain.NewFirefly(s.api, domain.FireflyOptions{ReadOnly: s.readOnly})
	commands := handler.NewFireflyCommands(
		cli.IO{Out: out}, slog.New(slog.NewTextHandler(&s.log, nil)), svc, handler.ToolSpecs(), inv)
	s.Require().Len(commands, 1)

	return commands[0].Run(s.T().Context(), nil)
}

func (s *ToolsEditSuite) run(inv cli.Invocation) error {
	s.T().Helper()

	return s.runTo(&s.out, inv)
}

// line returns the output for the split with the changes of [fullEdit] and further members in front of the ID.
func line(result, failure string) string {
	return `{"amount":"1.00","changes":{"category":{"new":"Food","old":null},"notes":{"new":"n\n\nm","old":"n"},` +
		`"tags":{"new":["y"],"old":["x"]}},"command":"tools edit-transactions","date":"2026-07-03T00:00:00+02:00",` +
		`"description":"a <b>",` + failure +
		`"result":"` + result + `"}` + "\n"
}

func (s *ToolsEditSuite) TestOutput() {
	const ids = `"id":"12","journal_id":"14",`

	s.Run("prints the change", func() {
		s.Require().NoError(s.run(fullEdit(false)))

		s.Equal(line("ok", ids), s.out.String())
	})

	s.Run("a dry run prints it as planned, also in read-only mode", func() {
		s.readOnly = true

		s.Require().NoError(s.run(fullEdit(true)))

		s.Equal(line("planned", ids), s.out.String())
		s.NotContains(s.api.got, "UpdateTransaction")
	})

	s.Run("a refused change has the keys of a batch line, and the run fails", func() {
		s.api.errs["UpdateTransaction"] = &port.ResponseError{
			Kind: port.ErrRejected, Message: "Too long.", Fields: map[string][]string{"transactions.0.notes": {"Too long."}},
		}

		err := s.run(fullEdit(false))

		s.Require().EqualError(err, "not every transaction was changed as planned, see the output")
		s.Require().NotErrorIs(err, apperror.ErrUsage)
		s.Equal(line("failed", `"error":"Too long.","fields":{"transactions.0.notes":["Too long."]},"id":"12",`+
			`"journal_id":"14","kind":"rejected",`), s.out.String())
	})

	s.Run("a lost answer is unknown", func() {
		s.api.errs["UpdateTransaction"] = &port.TransportError{Cause: errBroken}

		s.Require().EqualError(s.run(fullEdit(false)), "stopped (transactions left: 0), changes may have been made, "+
			"see the output: transaction 12: transport: broken")
		s.Equal(line("unknown", `"error":"broken","id":"12","journal_id":"14","kind":"transport",`), s.out.String())
	})

	s.Run("after a server error and an unexpected answer, the change is unknown", func() {
		for kind, err := range map[string]error{"server": port.ErrServer, "unexpected": port.ErrUnexpected} {
			s.out.Reset()
			s.api.errs["UpdateTransaction"] = &port.ResponseError{Kind: err, Message: "m"}

			s.Require().ErrorIs(s.run(fullEdit(false)), domain.ErrEditStopped)

			s.Equal(line("unknown", `"error":"m",`+ids+`"kind":"`+kind+`",`), s.out.String())
		}
	})

	s.Run("another stored value is shown", func() {
		s.api.category = "Fööd"

		s.Require().ErrorIs(s.run(fullEdit(false)), domain.ErrStoredOtherwise)

		s.Equal(line("failed", `"error":"the change was made, but Firefly III stored something else: category \"Fööd\"",`+
			`"id":"12","journal_id":"14","kind":"stored-otherwise",`), s.out.String())
	})

	s.Run("a value that was not to change is shown", func() {
		inv := fullEdit(false)
		delete(inv.Query, "append-note")

		s.Require().ErrorIs(s.run(inv), domain.ErrOtherValues)

		s.Contains(s.out.String(), `"error":"the change was made, but the transaction has other values than before: `+
			`notes \"n\\n\\nm\"; somebody else may have changed it"`)
		s.Contains(s.out.String(), `"kind":"stored-otherwise","result":"failed"`)
	})

	s.Run("a transaction that cannot be read has no changes", func() {
		s.api.errs["Transaction"] = &port.ResponseError{Kind: port.ErrNotFound}

		s.Require().ErrorIs(s.run(fullEdit(true)), domain.ErrEditFailed)

		s.JSONEq(`{"command":"tools edit-transactions","result":"failed","kind":"not-found","error":"not found",`+
			`"id":"12","journal_id":"14","description":"a <b>",`+
			`"date":"2026-07-03T00:00:00+02:00","amount":"1.00","changes":{}}`, s.out.String())
	})

	s.Run("a change that was not tried has a kind of its own", func() {
		for _, reason := range []error{port.ErrOtherAccounts, port.ErrNoTitle} {
			s.out.Reset()
			s.api.notUpdatable = reason

			s.Require().ErrorIs(s.run(fullEdit(false)), domain.ErrEditFailed)

			s.Equal(line("failed", `"error":"not changed: `+reason.Error()+`",`+ids+`"kind":"not-changed",`), s.out.String())
		}
	})

	s.Run("an output that fails ends the run", func() {
		err := s.runTo(brokenWriter{}, fullEdit(false))

		s.Require().ErrorIs(err, errBroken)
		s.Require().ErrorContains(err, "stopped (transactions left: 0), changes may have been made")
	})
}

func (s *ToolsEditSuite) TestExpect() {
	expect := func(dryRun bool, count string) cli.Invocation {
		inv := fullEdit(dryRun)
		inv.Query["expect"] = []string{count}

		return inv
	}

	s.Run("only a dry run logs the number of splits", func() {
		s.Require().NoError(s.run(expect(false, "1")))
		s.Empty(s.log.String())

		s.Require().NoError(s.run(expect(true, "1")))
		s.Regexp(`^time=\S+ level=INFO msg="splits found" count=1\n$`, s.log.String())
	})

	s.Run("another number is no usage error, and nothing is printed or logged", func() {
		for _, dryRun := range []bool{false, true} {
			err := s.run(expect(dryRun, "0"))

			s.Require().EqualError(err,
				"no change was made, the search finds another number of splits: found 1, expected 0")
			s.Require().NotErrorIs(err, apperror.ErrUsage)
			s.Empty(s.out.String())
			s.Empty(s.log.String())
		}
		s.NotContains(s.api.got, "Transaction")
	})

	s.Run("anything but a whole number from 0 is a usage error", func() {
		for _, count := range []string{"-1", "1.5", "two", "", "a\xff"} {
			err := s.run(expect(false, count))

			s.Require().ErrorIs(err, apperror.ErrUsage)
			s.Require().EqualError(err,
				"usage error: tools edit-transactions: --expect: not a whole number from 0")
		}
		s.Empty(s.api.got)
	})
}

func (s *ToolsEditSuite) TestErrors() {
	for name, tc := range map[string]struct {
		query map[string][]string
		text  string
	}{
		"no change": {
			map[string][]string{"query": {"q"}},
			"no change given, expected --add-tag, --remove-tag, --category or --append-note",
		},
		"an empty query": {
			map[string][]string{"query": {" "}, "category": {"a"}}, "--query: empty value",
		},
		"an empty tag": {
			map[string][]string{"query": {"q"}, "add-tag": {" "}}, "--add-tag: empty value",
		},
		"an empty note": {
			map[string][]string{"query": {"q"}, "append-note": {" "}}, "--append-note: empty value",
		},
		"a long tag to remove": {
			map[string][]string{"query": {"q"}, "remove-tag": {"longest"}}, "--remove-tag: longer than 6 characters",
		},
		"a long category": {
			map[string][]string{"query": {"q"}, "category": {"longest"}}, "--category: longer than 6 characters",
		},
		"a tag to add and to remove": {
			map[string][]string{"query": {"q"}, "add-tag": {"a"}, "remove-tag": {"a"}},
			`--add-tag: "a" is also to be removed`,
		},
		"tags that differ in case": {
			map[string][]string{"query": {"q"}, "add-tag": {"a", "A"}},
			`--add-tag: "a" and "A" differ only in case, which is the same tag for some databases; use one call for each`,
		},
	} {
		s.Run(name+" is a usage error", func() {
			err := s.run(edit(false, tc.query))

			s.Require().ErrorIs(err, apperror.ErrUsage)
			s.Require().EqualError(err, "usage error: tools edit-transactions: "+tc.text)
			s.Empty(s.api.got)
		})
	}

	s.Run("invalid UTF-8 is a usage error, and the first flag is named", func() {
		flags := []string{"query", "add-tag", "remove-tag", "category", "append-note"}
		for i, name := range flags {
			query := map[string][]string{"query": {"q"}}
			for _, broken := range flags[i:] {
				query[broken] = []string{"a\xff"}
			}

			err := s.run(edit(false, query))

			s.Require().ErrorIs(err, apperror.ErrUsage)
			s.Require().EqualError(err, "usage error: tools edit-transactions: --"+name+": invalid UTF-8")
		}
		s.Empty(s.api.got)
	})

	s.Run("one or two changes are enough, whichever they are", func() {
		flags := []string{"add-tag", "remove-tag", "category", "append-note"}
		for i, first := range flags {
			for _, second := range flags[i:] {
				query := map[string][]string{"query": {"q"}, first: {"a"}, second: {"b"}}

				s.Require().NoError(s.run(edit(true, query)), "%s %s", first, second)
			}
		}
	})

	s.Run("a refused query is a usage error", func() {
		s.api.queryErr = &port.QueryError{Reason: "x"}

		err := s.run(fullEdit(false))

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Require().ErrorIs(err, s.api.queryErr)
		s.Require().EqualError(err, "usage error: tools edit-transactions: query refused: x")
		s.Empty(s.api.got)
	})

	s.Run("an answer that cannot be used stops the run without a change", func() {
		s.api.errs["Transaction"] = port.ErrAnswer

		s.Require().EqualError(s.run(fullEdit(false)),
			"stopped (transactions left: 0), no change was made: transaction 12: unusable answer")
	})

	s.Run("a server error after a change gets its prefix", func() {
		s.api.errs["UpdateTransaction"] = &port.ResponseError{Kind: port.ErrServer, Message: "Oops."}

		s.Require().EqualError(s.run(fullEdit(false)), "firefly api: stopped (transactions left: 0), "+
			"changes may have been made, see the output: transaction 12: server error: Oops.")
	})

	s.Run("a request that the adapter refuses during the run is no usage error", func() {
		s.api.errs["UpdateTransaction"] = &port.InvalidRequestError{Reason: "x"}

		err := s.run(fullEdit(false))

		s.Require().NotErrorIs(err, apperror.ErrUsage)
		s.Require().ErrorIs(err, domain.ErrEditStopped)
	})

	s.Run("a search that finds too much says what to do", func() {
		s.api.errs["SearchTransactions"] = port.ErrListTooLarge

		s.Require().EqualError(s.run(fullEdit(true)), "search: the list is larger than 64 MiB, make the query narrower")
	})

	s.Run("a list that changed", func() {
		s.api.errs["SearchTransactions"] = port.ErrListChanged

		s.Require().EqualError(s.run(fullEdit(true)),
			"search: the list changed while its pages were read, repeat the call")
	})

	s.Run("an error answer gets its hint", func() {
		s.api.errs["Names"] = &port.ResponseError{
			Kind: port.ErrUnauthorized, Message: "Unauthenticated.", Unauthenticated: true,
		}

		s.Require().EqualError(s.run(fullEdit(true)),
			"firefly api: tag names: unauthorized: Unauthenticated.; check the access token")
	})

	s.Run("a name that is there in another case is no usage error", func() {
		s.api.names = []string{"Y"}

		err := s.run(fullEdit(false))

		s.Require().NotErrorIs(err, apperror.ErrUsage)
		s.Require().EqualError(err, `exists in another case: the tag "y" is there as "Y", use this spelling`)
		s.Empty(s.out.String())
	})

	s.Run("read-only mode reads nothing, and comes before missing settings", func() {
		s.readOnly = true
		s.api.checkErr = port.ErrNotConfigured

		s.Require().EqualError(s.run(fullEdit(false)), "usage error: tools edit-transactions: not allowed with "+
			"--read-only, because it changes data, see 'ff3 help'")
		s.Empty(s.api.got)
	})

	s.Run("nothing is read without the settings, also in a dry run", func() {
		s.api.checkErr = port.ErrNotConfigured
		for _, dryRun := range []bool{true, false} {
			s.Require().ErrorIs(s.run(fullEdit(dryRun)), apperror.ErrConfig)
		}
		s.Empty(s.api.got)
	})
}

// TestSpecs has everything that decides about the command line and the sections of the help. Texts must only be there.
func (s *ToolsEditSuite) TestSpecs() {
	flag := func(name string, kind cli.ParamKind, required bool) cli.ParamSpec {
		return cli.ParamSpec{Flag: name, Name: name, Type: "string", Kind: kind, Required: required}
	}
	want := []cli.OperationSpec{
		{
			Group: "tools", Verb: "edit-transactions", OperationID: "updateTransaction", Changes: true, Tool: true,
			Params: []cli.ParamSpec{
				flag("query", cli.ParamString, true), flag("add-tag", cli.ParamList, false),
				flag("remove-tag", cli.ParamList, false), flag("category", cli.ParamString, false),
				flag("append-note", cli.ParamString, false),
				{Flag: "expect", Name: "expect", Type: "integer", Kind: cli.ParamString, Guard: true},
			},
		},
		{
			Group: "tools", Verb: "link-transactions", OperationID: "storeTransactionLink", Changes: true, Tool: true,
			Args:   []cli.ArgSpec{{Name: "from-id"}, {Name: "to-id"}},
			Params: []cli.ParamSpec{flag("type", cli.ParamString, true)},
		},
	}

	specs := handler.ToolSpecs()

	for i := range specs {
		spec := &specs[i]
		s.NotEmpty(spec.Summary, spec.Verb)
		s.Equal(spec.Verb == "edit-transactions", spec.Example != "", "the example of %s", spec.Verb)
		spec.Summary, spec.Example = "", ""
		for j := range spec.Args {
			s.NotEmpty(spec.Args[j].Usage, spec.Args[j].Name)
			spec.Args[j].Usage = ""
		}
		for j := range spec.Params {
			s.NotEmpty(spec.Params[j].Usage, spec.Params[j].Name)
			spec.Params[j].Usage = ""
		}
	}
	s.Equal(want, specs)
}
