//go:build unit

package firefly

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

var (
	errNoAnswer = errors.New("no answer")
	errClose    = errors.New("close")
)

// pagedServer answers the requests one after the other with its bodies, and after the last one with errNoAnswer.
type pagedServer struct {
	bodies  []*pageBody
	queries []map[string][]string
	// onCall runs at the start of every request.
	onCall func()
}

func (p *pagedServer) RoundTrip(req *http.Request) (*http.Response, error) {
	if p.onCall != nil {
		p.onCall()
	}
	p.queries = append(p.queries, req.URL.Query())
	if len(p.queries) > len(p.bodies) {
		return nil, errNoAnswer
	}
	resp := answer(http.StatusOK, typeJSON, "")
	resp.Body = p.bodies[len(p.queries)-1]

	return resp, nil
}

// api returns an API with the sample operations that calls the server.
func (p *pagedServer) api() *API {
	return newAPI(slog.New(slog.DiscardHandler), Options{URL: testURL, Token: testToken}, p, sampleBindings())
}

type pageBody struct {
	io.Reader

	closeErr error
	closed   int
}

func (b *pageBody) Close() error {
	b.closed++

	return b.closeErr
}

// answers returns a server that answers with the texts.
func answers(texts ...string) *pagedServer {
	server := &pagedServer{}
	for _, text := range texts {
		server.bodies = append(server.bodies, &pageBody{Reader: strings.NewReader(text)})
	}

	return server
}

// pageOf returns a page in the form of Firefly III.
func pageOf(current, pages, total int, entries ...string) string {
	return fmt.Sprintf(`{"data":[%s],"meta":{"pagination":{"total":%d,"count":%d,"per_page":2,"current_page":%d,`+
		`"total_pages":%d}},"links":{"self":"x"}}`, strings.Join(entries, ","), total, len(entries), current, pages)
}

func account(id string) string { return `{"type":"accounts","id":"` + id + `"}` }

// transaction returns a transaction with one split per journal ID.
func transaction(id string, journals ...string) string {
	splits := make([]string, 0, len(journals))
	for _, journal := range journals {
		splits = append(splits, `{"transaction_journal_id":"`+journal+`","amount":"1.00"}`)
	}

	return `{"type":"transactions","id":"` + id + `","attributes":{"group_title":"a<b","transactions":[` +
		strings.Join(splits, ",") + `],"user":"1"},"links":{"self":"` + id + `"}}`
}

type PagesSuite struct {
	suite.Suite
}

func (s *PagesSuite) callAll(server *pagedServer) (string, error) {
	s.T().Helper()
	result, err := server.api().CallAll(s.T().Context(), port.FireflyRequest{OperationID: "listAccount"})
	for i := range min(len(server.queries), len(server.bodies)) {
		s.Equal(1, server.bodies[i].closed, "body %d", i+1)
	}
	if err != nil {
		s.Nil(result.Body)

		return "", err
	}
	s.Equal(port.ResultJSON, result.Kind)
	data, readErr := io.ReadAll(result.Body)
	s.Require().NoError(readErr)
	s.Require().NoError(result.Body.Close())

	return string(data), nil
}

func (s *PagesSuite) TestDocument() {
	const pagination = `{"total":%[1]d,"count":%[1]d,"per_page":%[1]d,"current_page":1,"total_pages":1}`
	for name, tc := range map[string]struct {
		answers []string
		want    string
	}{
		"joins the entries of all pages": {
			[]string{pageOf(1, 2, 3, account("1"), account("2")), pageOf(2, 2, 3, account("3"))},
			`{"data":[` + account("1") + `,` + account("2") + `,` + account("3") + `],"meta":{"pagination":` +
				fmt.Sprintf(pagination, 3) + `}}`,
		},
		"an empty list has an empty array": {
			[]string{pageOf(1, 1, 0)}, `{"data":[],"meta":{"pagination":` + fmt.Sprintf(pagination, 0) + `}}`,
		},
		"data that is null gives an empty array": {
			[]string{`{"data":null,"meta":{"pagination":{"total":0,"per_page":50,"current_page":1,"total_pages":0}}}`},
			`{"data":[],"meta":{"pagination":{"total":0,"per_page":0,"current_page":1,"total_pages":1,"count":0}}}`,
		},
		"keeps the bytes of the entries and the other members of the first page": {
			[]string{
				`{"x":1.50,"data":[{"id": 1, "n":1.10e2,"t":"<\u00e4"}],"meta":{"a":[1.0],"pagination":` +
					`{"total":2,"per_page":1,"current_page":1,"total_pages":2}}}`,
				`{"x":2,"data":[{"n":12345678901234567890}],"meta":{"a":2,"pagination":` +
					`{"total":2,"per_page":1,"current_page":2,"total_pages":2}}}`,
			},
			`{"x":1.50,"data":[{"id": 1, "n":1.10e2,"t":"<\u00e4"},{"n":12345678901234567890}],"meta":{"a":[1.0],` +
				`"pagination":{"total":2,"per_page":2,"current_page":1,"total_pages":1,"count":2}}}`,
		},
		"the same ID with another type is another entry": {
			[]string{pageOf(1, 2, 2, account("1")), pageOf(2, 2, 2, `{"type":"bills","id":"1"}`)},
			`{"data":[` + account("1") + `,{"type":"bills","id":"1"}],"meta":{"pagination":` +
				fmt.Sprintf(pagination, 2) + `}}`,
		},
		"entries without an ID are kept": {
			[]string{pageOf(1, 1, 4, `{"type":"x"}`, `{"type":"x"}`, `1`, `1`)},
			`{"data":[{"type":"x"},{"type":"x"},1,1],"meta":{"pagination":` + fmt.Sprintf(pagination, 4) + `}}`,
		},
		"a server that ignores the page and sends everything as the only page": {
			[]string{pageOf(1, 1, 3, account("1"), account("2"), account("3"))},
			`{"data":[` + account("1") + `,` + account("2") + `,` + account("3") + `],"meta":{"pagination":` +
				fmt.Sprintf(pagination, 3) + `}}`,
		},
	} {
		s.Run(name, func() {
			server := answers(tc.answers...)
			got, err := s.callAll(server)
			s.Require().NoError(err)
			s.Equal(tc.want, got)
			s.Len(server.queries, len(tc.answers))
		})
	}
}

func (s *PagesSuite) TestSplits() {
	s.Run("the parts of a transaction become one entry", func() {
		got, err := s.callAll(answers(
			pageOf(1, 3, 6, transaction("9", "1"), transaction("8", "2")),
			pageOf(2, 3, 6, transaction("8", "3", "4")),
			pageOf(3, 3, 6, transaction("8", "5"), transaction("7", "6")),
		))
		s.Require().NoError(err)
		s.Contains(got, `{"data":[`+transaction("9", "1")+`,`+transaction("8", "2", "3", "4", "5")+`,`+
			transaction("7", "6")+`],"meta"`)
	})
	s.Run("splits without an ID are kept", func() {
		part := `{"type":"transactions","id":"1","attributes":{"transactions":[{"a":1}]}}`
		got, err := s.callAll(answers(pageOf(1, 2, 2, part), pageOf(2, 2, 2, part)))
		s.Require().NoError(err)
		s.Contains(got, `[{"type":"transactions","id":"1","attributes":{"transactions":[{"a":1},{"a":1}]}}]`)
	})
}

// TestCounting covers the units in which the server counts transactions.
func (s *PagesSuite) TestCounting() {
	const pagination = `"meta":{"pagination":{"total":%[1]d,"count":%[2]d,"per_page":%[1]d,"current_page":1,` +
		`"total_pages":1}}}`
	for name, tc := range map[string]struct {
		answers      []string
		want         []string
		total, count int
	}{
		"splits": {
			[]string{pageOf(1, 2, 3, transaction("1", "1", "2")), pageOf(2, 2, 3, transaction("1", "3"))},
			[]string{transaction("1", "1", "2", "3")},
			3, 1,
		},
		"transactions": {
			[]string{
				pageOf(1, 2, 3, transaction("1", "1", "2"), transaction("2", "3")),
				pageOf(2, 2, 3, transaction("3", "4", "5")),
			},
			[]string{transaction("1", "1", "2"), transaction("2", "3"), transaction("3", "4", "5")},
			3, 3,
		},
		"rows, with a split on two pages": {
			[]string{
				pageOf(1, 2, 3, transaction("1", "1")), pageOf(2, 2, 3, transaction("1", "1"), transaction("2", "2")),
				pageOf(1, 2, 3, transaction("1", "1")),
			},
			[]string{transaction("1", "1"), transaction("2", "2")},
			3, 2,
		},
		"rows, with a split on three pages": {
			[]string{
				pageOf(1, 3, 3, transaction("1", "1")), pageOf(2, 3, 3, transaction("1", "1")),
				pageOf(1, 3, 3, transaction("1", "1")), pageOf(3, 3, 3, transaction("1", "1")),
				pageOf(2, 3, 3, transaction("1", "1")),
			},
			[]string{transaction("1", "1")},
			3, 1,
		},
		"rows, with a repeated and a new split in one transaction": {
			[]string{
				pageOf(1, 2, 4, transaction("1", "1", "2")), pageOf(2, 2, 4, transaction("1", "2", "3")),
				pageOf(1, 2, 4, transaction("1", "1", "2")),
			},
			[]string{transaction("1", "1", "2", "3")},
			4, 1,
		},
		"rows, with one repeated split per page": {
			[]string{
				pageOf(1, 3, 6, transaction("1", "1"), transaction("2", "2")),
				pageOf(2, 3, 6, transaction("2", "2"), transaction("3", "3")),
				pageOf(1, 3, 6, transaction("1", "1"), transaction("2", "2")),
				pageOf(3, 3, 6, transaction("3", "3"), transaction("4", "4")),
				pageOf(2, 3, 6, transaction("2", "2"), transaction("3", "3")),
			},
			[]string{transaction("1", "1"), transaction("2", "2"), transaction("3", "3"), transaction("4", "4")},
			6, 4,
		},
	} {
		s.Run(name, func() {
			got, err := s.callAll(answers(tc.answers...))
			s.Require().NoError(err)
			s.Equal(`{"data":[`+strings.Join(tc.want, ",")+`],`+fmt.Sprintf(pagination, tc.total, tc.count), got)
		})
	}
}

func (s *PagesSuite) TestErrors() {
	first := pageOf(1, 2, 3, account("1"), account("2"))
	for name, tc := range map[string]struct {
		answers []string
		want    error
	}{
		"the total changes":           {[]string{first, pageOf(2, 2, 4, account("3"))}, port.ErrListChanged},
		"the number of pages changes": {[]string{first, pageOf(2, 3, 3, account("3"))}, port.ErrListChanged},
		"a shorter list answers with its last page": {
			[]string{first, pageOf(1, 1, 2, account("1"))}, port.ErrListChanged,
		},
		"a page in the middle is empty": {
			[]string{
				pageOf(1, 3, 4, account("1"), account("2")), pageOf(2, 3, 4), pageOf(3, 3, 4, account("4")),
			},
			port.ErrListChanged,
		},
		"a page in the middle is empty, and nothing else shows it": {
			[]string{
				pageOf(1, 3, 3, transaction("1", "1")), pageOf(2, 3, 3), pageOf(3, 3, 3, transaction("3", "3")),
			},
			port.ErrListChanged,
		},
		"the last page is empty": {[]string{first, pageOf(2, 2, 3)}, port.ErrListChanged},
		"the only page is empty": {[]string{pageOf(1, 1, 3)}, port.ErrListChanged},
		"a page in the middle is too short": {
			[]string{
				pageOf(1, 3, 5, account("1"), account("2")), pageOf(2, 3, 5, account("3")), pageOf(3, 3, 5, account("5")),
			},
			port.ErrListChanged,
		},
		"the last page is too short": {[]string{pageOf(1, 1, 3, account("1"), account("2"))}, port.ErrListChanged},
		"there are more entries than the total": {
			[]string{pageOf(1, 1, 1, account("1"), account("2"))}, port.ErrListChanged,
		},
		"an entry comes twice": {[]string{first, pageOf(2, 2, 3, account("2"))}, port.ErrListChanged},
		"two splits of the page before come again": {
			[]string{pageOf(1, 2, 9, transaction("1", "1", "2")), pageOf(2, 2, 9, transaction("1", "1", "2"))},
			port.ErrListChanged,
		},
		"a split of an earlier page comes again": {
			[]string{
				pageOf(1, 3, 9, transaction("1", "1")), pageOf(2, 3, 9, transaction("2", "2")),
				pageOf(3, 3, 9, transaction("1", "1")),
			},
			port.ErrListChanged,
		},
		"a split comes twice on a page": {[]string{pageOf(1, 1, 9, transaction("1", "1", "1"))}, port.ErrListChanged},
		"a split comes again in another transaction": {
			[]string{pageOf(1, 2, 9, transaction("1", "1")), pageOf(2, 2, 9, transaction("2", "1"))},
			port.ErrListChanged,
		},
		"a split comes again although the server counts transactions": {
			[]string{
				pageOf(1, 2, 2, transaction("1", "1", "2")), pageOf(2, 2, 2, transaction("1", "2")),
				pageOf(1, 2, 2, transaction("1", "1", "2")),
			},
			port.ErrListChanged,
		},
		"the total changes with a repeated split": {
			[]string{pageOf(1, 2, 3, transaction("1", "1")), pageOf(2, 2, 4, transaction("1", "1"))},
			port.ErrListChanged,
		},
		"the page is ignored":           {[]string{first, first}, port.ErrPageIgnored},
		"the first page is another one": {[]string{pageOf(2, 2, 3)}, port.ErrPageIgnored},
		"a single entry":                {[]string{`{"data":{"id":"1"}}`}, port.ErrNoList},
		"no page numbers":               {[]string{`{"data":[]}`}, port.ErrNoList},
		"an array":                      {[]string{`[1]`}, port.ErrNoList},
		"no JSON":                       {[]string{`{"data":[`}, port.ErrNoList},
		"an empty answer":               {[]string{""}, port.ErrNoList},
		"no JSON on a later page":       {[]string{first, `x`}, port.ErrNoList},
		"no page numbers on a later page": {
			[]string{first, `{"data":[]}`}, port.ErrNoList,
		},
		"incomplete page numbers": {[]string{`{"data":[],"meta":{"pagination":{"total":1}}}`}, port.ErrNoList},
		"data is no array": {
			[]string{`{"data":{},"meta":{"pagination":{"total":1,"per_page":1,"current_page":1,"total_pages":1}}}`},
			port.ErrNoList,
		},
		"a call fails": {[]string{first}, errNoAnswer},
	} {
		s.Run(name, func() {
			_, err := s.callAll(answers(tc.answers...))
			s.Require().ErrorIs(err, tc.want)
		})
	}
	s.Run("the error of a call is returned as it is", func() {
		_, err := s.callAll(answers(first))
		s.Require().EqualError(err, "transport: get /v1/accounts: no answer")
	})
	s.Run("the error names a list whose pages are ignored", func() {
		_, err := s.callAll(answers(first, first))
		s.Require().EqualError(err, "the server answered with another page than the requested one")
	})
	s.Run("the error names what is missing, and the page if it is a later one", func() {
		noTotal := `{"data":[],"meta":{"pagination":{"per_page":1,"current_page":2,"total_pages":2}}}`

		_, err := s.callAll(answers(noTotal))
		s.Require().EqualError(err, "the answer is not a page of a list: no total")
		_, err = s.callAll(answers(first, noTotal))
		s.Require().EqualError(err, "page 2: the answer is not a page of a list: no total")
	})
	s.Run("the error names a list that changed", func() {
		_, err := s.callAll(answers(first, pageOf(2, 2, 4)))
		s.Require().EqualError(err, "the list changed while its pages were read, repeat the call")
	})
}

// TestMoved covers changes that keep the total and make one split come again, like a split with several rows. The
// entries of a list are named by their place before the change.
func (s *PagesSuite) TestMoved() {
	list := func(current int, ids ...string) string {
		entries := make([]string, 0, len(ids))
		for _, id := range ids {
			entries = append(entries, transaction(id, id))
		}

		return pageOf(current, 3, 6, entries...)
	}
	for name, tc := range map[string]struct {
		answers []string
		want    error
	}{
		"an entry of the last page moves to the front before page 2": {
			[]string{list(1, "1", "2"), list(2, "2", "3"), list(1, "6", "1")}, port.ErrListChanged,
		},
		"an entry of the last page moves to the front before the last page": {
			[]string{list(1, "1", "2"), list(2, "3", "4"), list(3, "4", "5"), list(2, "2", "3")}, port.ErrListChanged,
		},
		"an entry of page 1 moves to page 2": {
			[]string{list(1, "1", "2"), list(2, "1", "4"), list(1, "2", "3")}, port.ErrListChanged,
		},
		"an entry of page 2 moves to the last page": {
			[]string{list(1, "1", "2"), list(2, "3", "4"), list(3, "6", "3"), list(2, "4", "5")}, port.ErrListChanged,
		},
		"an entry of page 1 moves to the last page": {
			[]string{list(1, "1", "2"), list(2, "4", "5"), list(3, "6", "1")}, port.ErrListChanged,
		},
		"the order on the repeated page changes": {
			[]string{list(1, "1", "2"), list(2, "2", "3"), list(1, "2", "1")}, port.ErrListChanged,
		},
		"the list moves after the repeated request": {
			[]string{
				list(1, "1", "2"), list(2, "2", "3"), list(1, "1", "2"), list(3, "3", "4"), list(2, "2"),
			},
			port.ErrListChanged,
		},
		"the total changes before the repeated request": {
			[]string{list(1, "1", "2"), list(2, "2", "3"), pageOf(1, 3, 5, transaction("1", "1"), transaction("2", "2"))},
			port.ErrListChanged,
		},
		"the repeated request fails": {
			// It is the last request, so no later one can fail instead.
			[]string{list(1, "1", "2"), list(2, "3", "4"), list(3, "4", "5")}, errNoAnswer,
		},
		"the repeated answer is broken": {[]string{list(1, "1", "2"), list(2, "2", "3"), `x`}, port.ErrNoList},
	} {
		s.Run(name, func() {
			server := answers(tc.answers...)
			_, err := s.callAll(server)
			s.Require().ErrorIs(err, tc.want)
			s.GreaterOrEqual(len(server.queries), len(tc.answers), "every answer is needed for the error")
		})
	}
	s.Run("the page before is requested again", func() {
		server := answers(list(1, "1", "2"), list(2, "3", "4"), list(3, "4", "5"), list(2, "3", "4"))
		_, err := s.callAll(server)
		s.Require().NoError(err)
		pages := make([]string, 0, len(server.queries))
		for _, query := range server.queries {
			pages = append(pages, query["page"]...)
		}
		s.Equal([]string{"1", "2", "3", "2"}, pages)
	})
}

func (s *PagesSuite) TestBody() {
	s.Run("a read error", func() {
		body := io.MultiReader(strings.NewReader("{"), failingReader{})
		server := &pagedServer{bodies: []*pageBody{{Reader: body, closeErr: errClose}}}
		_, err := s.callAll(server)
		s.Require().EqualError(err, "read page 1: transport: get /v1/accounts: read answer: broken input")
		s.Require().ErrorIs(err, errRead)
	})
	s.Run("a close error", func() {
		server := answers(pageOf(1, 1, 0))
		server.bodies[0].closeErr = errClose
		_, err := s.callAll(server)
		s.Require().ErrorIs(err, errClose)
	})
}

func (s *PagesSuite) TestSize() {
	first, second, third := pageOf(1, 3, 3, account("1")), pageOf(2, 3, 3, account("2")), pageOf(3, 3, 3, account("3"))
	padding := maxListBytes - len(first) - len(second) - len(third)
	s.Run("64 MiB pass", func() {
		_, err := s.callAll(answers(first, second, third+strings.Repeat(" ", padding)))
		s.Require().NoError(err)
	})
	s.Run("one byte more fails", func() {
		_, err := s.callAll(answers(first, second, third+strings.Repeat(" ", padding+1)))
		s.Require().ErrorIs(err, port.ErrListTooLarge)
	})
}

func (s *PagesSuite) TestRequests() {
	server := answers(pageOf(1, 2, 2, account("1")), pageOf(2, 2, 2, account("2")))
	query := map[string][]string{"limit": {"1"}, "page": {"7"}}

	_, err := server.api().CallAll(s.T().Context(), port.FireflyRequest{OperationID: "listAccount", Query: query})

	s.Require().NoError(err)
	s.Equal([]map[string][]string{
		{"limit": {"1"}, "page": {"1"}},
		{"limit": {"1"}, "page": {"2"}},
	}, server.queries)
	s.Equal(map[string][]string{"limit": {"1"}, "page": {"7"}}, query, "the request of the caller is unchanged")
}

func (s *PagesSuite) TestCancel() {
	ctx, cancel := context.WithCancel(s.T().Context())
	defer cancel()
	server := answers(pageOf(1, 2, 2, account("1")), pageOf(2, 2, 2, account("2")))
	server.onCall = cancel

	_, err := server.api().CallAll(ctx, port.FireflyRequest{OperationID: "listAccount"})

	s.Require().ErrorIs(err, context.Canceled)
	s.Require().ErrorIs(err, port.ErrTransport)
	s.Len(server.queries, 1)
}

func (s *PagesSuite) TestExtentOf() {
	for name, tc := range map[string]struct {
		answer string
		want   port.ListExtent
	}{
		"a page of a longer list": {
			pageOf(1, 2, 3, account("1"), account("2")), port.ListExtent{Shown: 2, Total: 3, Cut: true},
		},
		"the last page":              {pageOf(2, 2, 3, account("3")), port.ListExtent{Shown: 1, Total: 3, Cut: true}},
		"a complete list":            {pageOf(1, 1, 1, account("1")), port.ListExtent{}},
		"an empty list":              {pageOf(1, 1, 0), port.ListExtent{}},
		"a page behind the last one": {pageOf(4, 2, 3), port.ListExtent{Total: 3, Cut: true}},
		"a cut-off list counted by split": {
			pageOf(1, 2, 3, transaction("1", "1", "2")), port.ListExtent{Shown: 2, Total: 3, Cut: true},
		},
		"a cut-off list counted by transaction": {
			pageOf(1, 2, 3, transaction("1", "1", "2"), transaction("2", "3", "4")),
			port.ListExtent{Shown: 2, Total: 3, Cut: true},
		},
		"a cut-off list counted by row": {
			pageOf(1, 2, 3, transaction("1", "1")), port.ListExtent{Shown: 2, Total: 3, Cut: true},
		},
		"a complete list counted by transaction": {
			pageOf(1, 1, 1, transaction("1", "1", "2", "3")), port.ListExtent{},
		},
		"a complete list counted by row": {
			pageOf(1, 1, 2, transaction("1", "1")), port.ListExtent{},
		},
		"a complete list that is larger than its page": {
			pageOf(1, 1, 3, account("1"), account("2"), account("3")), port.ListExtent{},
		},
		"a single object": {`{"data":{"id":"1"}}`, port.ListExtent{}},
		"no JSON":         {`x`, port.ListExtent{}},
	} {
		s.Run(name, func() { s.Equal(tc.want, new(API).ExtentOf([]byte(tc.answer))) })
	}
}

func (s *PagesSuite) TestPaged() {
	page, other := client.QueryMeta{Name: "page"}, client.QueryMeta{Name: "limit"}
	paged := func(list bool, query ...client.QueryMeta) bool {
		return (&operationMeta{List: list, Query: query}).paged()
	}

	s.True(paged(true, other, page))
	s.False(paged(true, other), "a list without pages")
	s.False(paged(false, other, page), "one entry, although there is a page")
	s.False(paged(false))
}

func TestPages(t *testing.T) {
	suite.Run(t, new(PagesSuite))
}
