//go:build unit

package firefly

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// single returns the transaction 12 with one split.
func single(journal string) string {
	return `{"data":{"type":"transactions","id":"12","attributes":{"transactions":[{"transaction_journal_id":"` +
		journal + `","description":"text 12"}]}}}`
}

func linkTypeEntry(id, name, inward, outward string) string {
	return `{"type":"link_types","id":"` + id + `","attributes":{"name":"` + name + `","inward":"` + inward +
		`","outward":"` + outward + `"}}`
}

func linkEntry(id, typeID, inward, outward string) string {
	return `{"type":"transaction_links","id":"` + id + `","attributes":{"link_type_id":"` + typeID + `","inward_id":"` +
		inward + `","outward_id":"` + outward + `"}}`
}

// fullAPI returns an API with the generated table that calls transport.
func fullAPI(transport http.RoundTripper) *API {
	return newAPI(slog.New(slog.DiscardHandler), Options{URL: testURL, Token: testToken}, transport, client.Bindings())
}

type LinksSuite struct {
	suite.Suite
}

func (s *LinksSuite) TestSplits() {
	server := answers(strings.Replace(single("14"), `}]`, `},{"transaction_journal_id":"15","description":""}]`, 1))

	splits, err := fullAPI(server).Splits(s.T().Context(), "12")

	s.Require().NoError(err)
	s.Equal([]port.Split{{JournalID: "14", Description: "text 12"}, {JournalID: "15"}}, splits)
}

func (s *LinksSuite) TestLinkTypes() {
	server := answers(
		pageOf(1, 2, 2, linkTypeEntry("1", "Related", "relates to", "relates to")),
		pageOf(2, 2, 2, linkTypeEntry("4", "Refund", "is refunded by", "refunds")),
	)

	types, err := fullAPI(server).LinkTypes(s.T().Context())

	s.Require().NoError(err)
	s.Equal([]port.LinkType{
		{ID: "1", Name: "Related", Forward: "relates to", Backward: "relates to"},
		{ID: "4", Name: "Refund", Forward: "refunds", Backward: "is refunded by"},
	}, types)
}

func (s *LinksSuite) TestLinks() {
	server := answers(
		pageOf(1, 2, 2, linkEntry("20", "4", "14", "99")), pageOf(2, 2, 2, linkEntry("21", "2", "8", "14")),
	)

	links, err := fullAPI(server).Links(s.T().Context(), "14")

	s.Require().NoError(err)
	s.Equal([]port.Link{{ID: "20", TypeID: "4", From: "14", To: "99"}, {ID: "21", TypeID: "2", From: "8", To: "14"}},
		links)
}

func (s *LinksSuite) TestStoreLink() {
	var body string
	a := fullAPI(roundTrip(func(req *http.Request) (*http.Response, error) {
		data, err := io.ReadAll(req.Body)
		s.Require().NoError(err)
		body = string(data)

		return answer(http.StatusOK, typeJSON, `{"data":{"id":"31"}}`), nil
	}))

	id, err := a.StoreLink(s.T().Context(), port.Link{ID: "ignored", TypeID: "4", From: "14", To: "8"})

	s.Require().NoError(err)
	s.Equal("31", id)
	s.JSONEq(`{"link_type_id":"4","inward_id":"14","outward_id":"8"}`, body)
}

// The calls of the methods that read, without their results.
func readSplits(ctx context.Context, a *API) error {
	_, err := a.Splits(ctx, "12")

	return err
}

func readLinkTypes(ctx context.Context, a *API) error {
	_, err := a.LinkTypes(ctx)

	return err
}

func readLinks(ctx context.Context, a *API) error {
	_, err := a.Links(ctx, "14")

	return err
}

func (s *LinksSuite) TestUnusableAnswers() {
	type row struct {
		call   func(context.Context, *API) error
		answer string
		text   string
	}
	const split, entry = "unusable answer: incomplete split", "unusable answer: incomplete entry"
	rows := map[string]row{
		"a transaction that is no JSON":      {readSplits, `<html>`, "unusable answer: no JSON object"},
		"text behind a transaction":          {readSplits, single("14") + "<b>", "unusable answer: no JSON object"},
		"a transaction without splits":       {readSplits, `{}`, "unusable answer: no split"},
		"a transaction without a journal ID": {readSplits, `{"data":{"attributes":{"transactions":[{}]}}}`, split},
		"a journal ID that is no number":     {readSplits, single("14/.."), split},
		"a link type ID that is no number":   {readLinkTypes, pageOf(1, 1, 1, linkTypeEntry("x", "a", "b", "c")), entry},
		"a split without a description": {
			readSplits, `{"data":{"attributes":{"transactions":[{"transaction_journal_id":"8","description":null}]}}}`, split,
		},
		"links that are no objects":  {readLinks, pageOf(1, 1, 1, "1"), entry},
		"a link without an ID":       {readLinks, pageOf(1, 1, 1, `{"attributes":{}}`), entry},
		"a link type without a name": {readLinkTypes, pageOf(1, 1, 1, `{"id":"1","attributes":{"name":null}}`), entry},
	}
	for _, id := range []string{"", "0", "2147483647"} {
		rows["a split with the ID '"+id+"'"] = row{readSplits, single(id), split}
		rows["a link type with the ID '"+id+"'"] = row{
			readLinkTypes, pageOf(1, 1, 1, linkTypeEntry(id, "a", "b", "c")), entry,
		}
		rows["a link with the ID '"+id+"'"] = row{readLinks, pageOf(1, 1, 1, linkEntry(id, "4", "14", "8")), entry}
	}
	for _, id := range []string{"", "0", "2147483647", "x"} {
		for name, link := range map[string]string{
			"type":  linkEntry("20", id, "14", "8"),
			"first": linkEntry("20", "4", id, "8"),
			"last":  linkEntry("20", "4", "14", id),
		} {
			rows["a link with the "+name+" ID '"+id+"'"] = row{readLinks, pageOf(1, 1, 1, link), entry}
		}
	}
	for name, tc := range rows {
		s.Run(name, func() {
			err := tc.call(s.T().Context(), fullAPI(answers(tc.answer)))

			s.Require().ErrorIs(err, port.ErrAnswer)
			s.Require().NotErrorIs(err, port.ErrInvalidRequest, "it would look like a mistake in the command line")
			s.Require().EqualError(err, tc.text)
		})
	}

	s.Run("the highest ID passes", func() {
		s.Require().NoError(readSplits(s.T().Context(), fullAPI(answers(single("2147483646")))))
	})

	s.Run("a list that lacks its entries", func() {
		for _, text := range []string{pageOf(1, 1, 1), `{"data":null,` + strings.SplitN(pageOf(1, 1, 1), ",", 2)[1]} {
			s.Require().ErrorIs(readLinks(s.T().Context(), fullAPI(answers(text))), port.ErrListChanged, text)
		}
	})

	s.Run("a list without page numbers", func() {
		for _, call := range []func(context.Context, *API) error{readLinkTypes, readLinks} {
			for _, text := range []string{`{}`, `[]`, `{"data":[]}`} {
				s.Require().ErrorIs(call(s.T().Context(), fullAPI(answers(text))), port.ErrNoList)
			}
		}
	})

	s.Run("a transaction that breaks off is closed", func() {
		body := &pageBody{Reader: io.MultiReader(strings.NewReader("{"), failingReader{})}

		err := readSplits(s.T().Context(), fullAPI(&pagedServer{bodies: []*pageBody{body}}))

		s.Require().ErrorIs(err, errRead)
		s.Require().ErrorIs(err, port.ErrAnswer)
		s.Equal(1, body.closed)
	})
}

// TestLostCreation covers the answers after which the link may exist: each of them matches [port.ErrAnswer].
func (s *LinksSuite) TestLostCreation() {
	for name, body := range map[string]*pageBody{
		"an answer that breaks off": {Reader: io.MultiReader(strings.NewReader("{"), failingReader{})},
		"no JSON":                   {Reader: strings.NewReader("<html>")},
		"no ID":                     {Reader: strings.NewReader("{}")},
		"an empty ID":               {Reader: strings.NewReader(`{"data":{"id":""}}`)},
		"an answer that cannot be closed": {
			Reader: strings.NewReader(`{"data":{"id":"31"}}`), closeErr: errClose,
		},
	} {
		s.Run(name, func() {
			id, err := fullAPI(&pagedServer{bodies: []*pageBody{body}}).StoreLink(s.T().Context(), port.Link{
				TypeID: "4", From: "14", To: "8",
			})

			s.Require().ErrorIs(err, port.ErrAnswer)
			s.Empty(id)
			s.Equal(1, body.closed)
		})
	}
}

func (s *LinksSuite) TestFailedCalls() {
	for name, call := range map[string]func(context.Context, *API) error{
		"splits": readSplits, "link types": readLinkTypes, "links": readLinks,
		"creation": func(ctx context.Context, a *API) error {
			_, err := a.StoreLink(ctx, port.Link{TypeID: "4", From: "14", To: "8"})

			return err
		},
	} {
		s.Run(name, func() {
			err := call(s.T().Context(), fullAPI(answers()))

			s.Require().ErrorIs(err, port.ErrTransport)
			s.Require().ErrorIs(err, errNoAnswer)
			s.Require().NotErrorIs(err, port.ErrAnswer)
		})
	}
}

func TestLinks(t *testing.T) {
	suite.Run(t, new(LinksSuite))
}
