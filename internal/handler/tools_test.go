//go:build unit

package handler_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// toolsAPI is a Firefly III with the transactions 12 and 7 of one split each, 9 of two splits and one link type.
type toolsAPI struct {
	fakeAPI

	links []port.Link
	// errs holds errors by the name of the method.
	errs map[string]error
	got  []string
}

func (*toolsAPI) Operations() []port.FireflyOperation {
	return []port.FireflyOperation{{ID: "getTransaction"}, {ID: "storeTransactionLink", Changes: true}}
}

// called records the call of a method and returns its error.
func (a *toolsAPI) called(method string) error {
	a.got = append(a.got, method)

	return a.errs[method]
}

func (a *toolsAPI) Splits(_ context.Context, id string) ([]port.Split, error) {
	return map[string][]port.Split{
		"12": {{JournalID: "14", Description: "a <b>"}},
		"7":  {{JournalID: "8", Description: "c"}},
		"9":  {{JournalID: "10", Description: "d"}, {JournalID: "11", Description: "e"}},
	}[id], a.called("Splits")
}

func (a *toolsAPI) LinkTypes(context.Context) ([]port.LinkType, error) {
	refund := port.LinkType{ID: "4", Name: "Refund", Forward: "refunds", Backward: "is refunded by"}

	return []port.LinkType{refund}, a.called("LinkTypes")
}

func (a *toolsAPI) Links(context.Context, string) ([]port.Link, error) {
	return a.links, a.called("Links")
}

func (a *toolsAPI) StoreLink(context.Context, port.Link) (string, error) {
	return "31", a.called("StoreLink")
}

type ToolsSuite struct {
	suite.Suite

	api      *toolsAPI
	readOnly bool
	out      bytes.Buffer
}

func (s *ToolsSuite) SetupTest() { s.SetupSubTest() }

func (s *ToolsSuite) SetupSubTest() {
	s.api = &toolsAPI{errs: map[string]error{}}
	s.readOnly = false
	s.out.Reset()
}

func link(from, to string, dryRun bool) cli.Invocation {
	return cli.Invocation{
		Group: "tools", Verb: "link-transactions", Args: []string{from, to}, DryRun: dryRun,
		Query: map[string][]string{"type": {"refund"}},
	}
}

func (s *ToolsSuite) runTo(out io.Writer, inv cli.Invocation) error {
	s.T().Helper()
	svc := domain.NewFirefly(s.api, domain.FireflyOptions{ReadOnly: s.readOnly})
	commands := handler.NewFireflyCommands(
		cli.IO{Out: out}, slog.New(slog.DiscardHandler), svc, handler.ToolSpecs(), inv)
	s.Require().Len(commands, 1)
	s.Equal("tools", commands[0].Name)
	s.Equal("Commands that combine several requests", commands[0].Summary)

	return commands[0].Run(s.T().Context(), nil)
}

func (s *ToolsSuite) run(inv cli.Invocation) error {
	s.T().Helper()

	return s.runTo(&s.out, inv)
}

func (s *ToolsSuite) TestLinkTransactions() {
	line := func(result, rest string) string {
		return `{"command":"tools link-transactions","from":{"description":"a <b>","id":"12","journal_id":"14"},` + rest +
			`"result":"` + result + `","text":"12 refunds 7","to":{"description":"c","id":"7","journal_id":"8"},` +
			`"type":"Refund"}` + "\n"
	}

	s.Run("prints the new link", func() {
		s.Require().NoError(s.run(link("12", "7", false)))

		s.Equal(line("ok", `"link_id":"31",`), s.out.String())
		s.Contains(s.api.got, "StoreLink")
	})

	s.Run("prints the link that is there", func() {
		for _, dryRun := range []bool{true, false} {
			s.out.Reset()
			s.api.links = []port.Link{{ID: "5", TypeID: "4", From: "14", To: "8"}}

			s.Require().NoError(s.run(link("12", "7", dryRun)))

			s.Equal(line("unchanged", `"link_id":"5",`), s.out.String())
		}
		s.NotContains(s.api.got, "StoreLink")
	})

	s.Run("a dry run prints the planned link, also in read-only mode", func() {
		s.readOnly = true

		s.Require().NoError(s.run(link("12", "7", true)))

		s.Equal(line("planned", ""), s.out.String())
		s.NotContains(s.api.got, "StoreLink")
	})
}

func (s *ToolsSuite) TestRefusedBeforeReading() {
	s.Run("read-only mode, before missing settings", func() {
		s.readOnly = true
		s.api.checkErr = port.ErrNotConfigured

		err := s.run(link("12", "7", false))

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Require().EqualError(err, "usage error: tools link-transactions: not allowed with --read-only, "+
			"because it changes data, see 'ff3 help'")
		s.Empty(s.api.got)
	})

	s.Run("missing settings, also in a dry run", func() {
		for _, dryRun := range []bool{true, false} {
			s.api.checkErr = port.ErrNotConfigured

			err := s.run(link("12", "7", dryRun))

			s.Require().ErrorIs(err, apperror.ErrConfig)
			s.Empty(s.api.got)
		}
	})

	s.Run("an invalid value", func() {
		typed := func(from, to, linkType string) cli.Invocation {
			inv := link(from, to, false)
			inv.Query["type"] = []string{linkType}

			return inv
		}
		for name, tc := range map[string]struct {
			inv  cli.Invocation
			want string
		}{
			"first ID":              {link("x", "7", true), "<from-id>: no id"},
			"second ID":             {link("7", "x", true), "<to-id>: no id"},
			"an ID before the type": {typed("7", "x", ""), "<to-id>: no id"},
			"the same ID": {
				link("007", "7", false), "<to-id>: 7 given twice, a transaction cannot be linked to itself",
			},
			"no type":                 {typed("12", "7", ""), "--type: empty value"},
			"spaces as the type":      {typed("12", "7", " \t"), "--type: empty value"},
			"broken text as the type": {typed("12", "7", "Refund\xff"), "--type: invalid UTF-8"},
		} {
			err := s.run(tc.inv)

			s.Require().ErrorIs(err, apperror.ErrUsage, name)
			s.Require().EqualError(err, "usage error: tools link-transactions: "+tc.want, name)
		}
		s.Empty(s.api.got)
	})
}

func (s *ToolsSuite) TestErrors() {
	s.Run("several splits name the command for one split", func() {
		err := s.run(link("12", "9", false))

		s.Require().NotErrorIs(err, apperror.ErrUsage)
		s.Require().EqualError(err, "transaction 9 has several splits, with the journal IDs 10, 11; "+
			"link one of its splits with 'ff3 transaction-links store'")
	})

	s.Run("a link whose type was deleted names the command that removes it", func() {
		s.api.links = []port.Link{{ID: "5", TypeID: "9", From: "14", To: "8"}}

		s.Require().EqualError(s.run(link("12", "7", true)), "already linked: link 5, whose type no longer exists; "+
			"delete it with 'ff3 transaction-links delete'")
	})

	s.Run("an error answer gets its hint, which names no argument", func() {
		s.api.errs["Splits"] = &port.ResponseError{
			Kind: port.ErrUnauthorized, Message: "Unauthenticated.", Unauthenticated: true,
		}

		s.Require().EqualError(s.run(link("12", "7", true)),
			"firefly api: transaction 12: unauthorized: Unauthenticated.; check the access token")
	})

	s.Run("a list that changed", func() {
		s.api.errs["LinkTypes"] = port.ErrListChanged

		s.Require().EqualError(s.run(link("12", "7", true)),
			"link types: the list changed while its pages were read, repeat the call")
	})

	s.Run("a list that is not divided into pages gets no hint at flags that the command does not have", func() {
		s.api.errs["LinkTypes"] = port.ErrPageIgnored

		s.Require().EqualError(s.run(link("12", "7", true)), "link types: "+port.ErrPageIgnored.Error())
	})

	s.Run("a list that is too large gets no hint at single pages, which the command cannot read", func() {
		s.api.errs["LinkTypes"] = port.ErrListTooLarge

		s.Require().EqualError(s.run(link("12", "7", true)), "link types: the list is larger than 64 MiB")
	})

	s.Run("a lost answer to the creation says what to do", func() {
		s.api.errs["StoreLink"] = &port.TransportError{Cause: errBroken}

		s.Require().EqualError(s.run(link("12", "7", false)),
			"the link may have been created, running the command again is safe: transport: broken")
		s.Empty(s.out.String())
	})

	s.Run("so does a server error, with the prefix of every other one", func() {
		s.api.errs["StoreLink"] = &port.ResponseError{Kind: port.ErrServer, Message: "boom"}

		s.Require().EqualError(s.run(link("12", "7", false)), "firefly api: the link may have been created, "+
			"running the command again is safe: server error: boom")
	})

	s.Run("so does an output that fails after the creation, but not in a dry run", func() {
		err := s.runTo(brokenWriter{}, link("12", "7", false))
		s.Require().ErrorIs(err, domain.ErrMaybeLinked)
		s.Require().EqualError(err,
			"the link may have been created, running the command again is safe: write output: broken")

		err = s.runTo(brokenWriter{}, link("12", "7", true))
		s.Require().NotErrorIs(err, domain.ErrMaybeLinked)
		s.Require().ErrorIs(err, errBroken)
	})
}

func (s *ToolsSuite) TestUnknownVerb() {
	specs := []cli.OperationSpec{{Group: "tools", Verb: "frob", Tool: true}}
	svc := domain.NewFirefly(s.api, domain.FireflyOptions{})
	commands := handler.NewFireflyCommands(cli.IO{}, slog.New(slog.DiscardHandler), svc, specs,
		cli.Invocation{Group: "tools", Verb: "frob"})

	s.Require().ErrorIs(commands[0].Run(s.T().Context(), nil), apperror.ErrUsage)
}

func TestTools(t *testing.T) {
	suite.Run(t, new(ToolsSuite))
}
