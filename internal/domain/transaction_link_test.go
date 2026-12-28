//go:build unit

package domain_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	readFrom  = "splits of 12"
	readTo    = "splits of 7"
	readTypes = "link types"
	readLinks = "links of 14"
	storeLink = "store link"
)

// linkAPI is a Firefly III with the transactions 12 and 7, whose splits are 14 and 8. A method that it lacks panics.
type linkAPI struct {
	fakeAPI

	splits map[string][]port.Split
	types  []port.LinkType
	links  []port.Link
	// errs holds the errors by request.
	errs map[string]error
	got  []string
	// stored is the last link that was created.
	stored port.Link
}

func (*linkAPI) Operations() []port.FireflyOperation {
	return []port.FireflyOperation{{ID: "getTransaction"}, {ID: "storeTransactionLink", Changes: true}}
}

func (l *linkAPI) Splits(_ context.Context, id string) ([]port.Split, error) {
	request := "splits of " + id
	l.got = append(l.got, request)

	return l.splits[id], l.errs[request]
}

func (l *linkAPI) LinkTypes(context.Context) ([]port.LinkType, error) {
	l.got = append(l.got, readTypes)

	return l.types, l.errs[readTypes]
}

func (l *linkAPI) Links(_ context.Context, journal string) ([]port.Link, error) {
	request := "links of " + journal
	l.got = append(l.got, request)

	return l.links, l.errs[request]
}

func (l *linkAPI) StoreLink(_ context.Context, link port.Link) (string, error) {
	l.got = append(l.got, storeLink)
	l.stored = link

	return "31", l.errs[storeLink]
}

// newLinkAPI returns a Firefly III with the given links of the split 14.
func newLinkAPI(links ...port.Link) *linkAPI {
	return &linkAPI{
		splits: map[string][]port.Split{
			"12": {{JournalID: "14", Description: "text 12"}}, "7": {{JournalID: "8", Description: "text 7"}},
		},
		types: []port.LinkType{
			{ID: "1", Name: "Related", Forward: "relates to", Backward: "relates to"},
			{ID: "2", Name: "Paid", Forward: "pays", Backward: "is paid by"},
			{ID: "3", Name: "own", Forward: "b", Backward: "a"},
			{ID: "4", Name: "Refund", Forward: "refunds", Backward: "is refunded by"},
			{ID: "5", Name: "OWN", Forward: "d", Backward: "c"},
		},
		links: links, errs: map[string]error{},
	}
}

func linkEntry(id, typeID, from, to string) port.Link {
	return port.Link{ID: id, TypeID: typeID, From: from, To: to}
}

type TransactionLinkSuite struct {
	suite.Suite
}

func (s *TransactionLinkSuite) link(api *linkAPI, req domain.LinkRequest) (domain.TransactionLink, error) {
	s.T().Helper()

	return domain.NewFirefly(api, domain.FireflyOptions{}).LinkTransactions(s.T().Context(), req)
}

func refundRequest() domain.LinkRequest {
	return domain.LinkRequest{From: "12", To: "7", Type: "Refund"}
}

// refused requires the error, and that no link was created, for a real run and a dry run.
func (s *TransactionLinkSuite) refused(api *linkAPI, req domain.LinkRequest, target error, texts ...string) {
	s.T().Helper()
	for _, dryRun := range []bool{true, false} {
		req.DryRun = dryRun

		link, err := s.link(api, req)

		s.Require().ErrorIs(err, target)
		for _, text := range texts {
			s.Require().ErrorContains(err, text)
		}
		s.Empty(link)
		s.NotContains(api.got, storeLink)
	}
}

func (s *TransactionLinkSuite) TestCreate() {
	want := domain.TransactionLink{
		State: domain.LinkCreated, ID: "31", Type: "Refund", Text: "12 refunds 7",
		From: domain.LinkedTransaction{ID: "12", JournalID: "14", Description: "text 12"},
		To:   domain.LinkedTransaction{ID: "7", JournalID: "8", Description: "text 7"},
	}
	reads := []string{readFrom, readTo, readTypes, readLinks}

	s.Run("the first transaction is the subject of the sentence", func() {
		api := newLinkAPI()

		link, err := s.link(api, refundRequest())

		s.Require().NoError(err)
		s.Equal(want, link)
		s.Equal(append(reads, storeLink), api.got)
		s.Equal(linkEntry("", "4", "14", "8"), api.stored)
	})

	s.Run("a dry run reads the same and creates nothing, also in read-only mode", func() {
		for _, readOnly := range []bool{false, true} {
			api := newLinkAPI()
			req := refundRequest()
			req.DryRun = true

			link, err := domain.NewFirefly(api, domain.FireflyOptions{ReadOnly: readOnly}).
				LinkTransactions(s.T().Context(), req)

			s.Require().NoError(err)
			planned := want
			planned.State, planned.ID = domain.LinkPlanned, ""
			s.Equal(planned, link)
			s.Equal(reads, api.got)
		}
	})

	s.Run("zeros at the start of an ID have no meaning", func() {
		req := refundRequest()
		req.From, req.To = "0012", "07"

		link, err := s.link(newLinkAPI(), req)

		s.Require().NoError(err)
		s.Equal("12 refunds 7", link.Text)
		s.Equal("12", link.From.ID)
	})

	s.Run("read-only mode refuses the creation", func() {
		api := newLinkAPI()

		_, err := domain.NewFirefly(api, domain.FireflyOptions{ReadOnly: true}).
			LinkTransactions(s.T().Context(), refundRequest())

		s.Require().ErrorIs(err, domain.ErrReadOnly)
		s.NotContains(api.got, storeLink)
	})

	s.Run("links to other transactions do not count", func() {
		api := newLinkAPI(linkEntry("20", "4", "14", "99"), linkEntry("21", "4", "99", "14"))

		link, err := s.link(api, refundRequest())

		s.Require().NoError(err)
		s.Equal(domain.LinkCreated, link.State)
	})
}

func (s *TransactionLinkSuite) TestSameTransaction() {
	for _, to := range []string{"7", "007"} { // zeros at the start have no meaning
		api := newLinkAPI()

		_, err := s.link(api, domain.LinkRequest{From: "7", To: to, Type: "Refund"})

		s.Require().ErrorIs(err, domain.ErrSameTransaction, to)
		s.Empty(api.got)
	}
}

func (s *TransactionLinkSuite) TestExisting() {
	s.Run("the same link is found behind another one and not created again", func() {
		api := newLinkAPI(linkEntry("20", "4", "14", "99"), linkEntry("21", "4", "14", "8"))

		link, err := s.link(api, refundRequest())

		s.Require().NoError(err)
		s.Equal(domain.LinkUnchanged, link.State)
		s.Equal("21", link.ID)
		s.Equal("12 refunds 7", link.Text)
		s.NotContains(api.got, storeLink)
	})

	s.Run("the direction has no meaning if both texts are the same", func() {
		req := refundRequest()
		req.Type = "Related"

		link, err := s.link(newLinkAPI(linkEntry("20", "1", "8", "14")), req)

		s.Require().NoError(err)
		s.Equal(domain.LinkUnchanged, link.State)
		s.Equal("20", link.ID)
		s.Equal("12 relates to 7", link.Text)
	})

	s.Run("the wanted link counts even if there is another one before it", func() {
		link, err := s.link(newLinkAPI(linkEntry("20", "2", "14", "8"), linkEntry("21", "4", "14", "8")), refundRequest())

		s.Require().NoError(err)
		s.Equal("21", link.ID)
	})

	for name, tc := range map[string]struct {
		link port.Link
		text string
	}{
		"the opposite direction": {linkEntry("20", "4", "8", "14"), `already linked: "7 refunds 12" (link 20);`},
		"another type":           {linkEntry("20", "2", "14", "8"), `already linked: "12 pays 7" (link 20);`},
		"both are different":     {linkEntry("20", "2", "8", "14"), `already linked: "7 pays 12" (link 20);`},
		"a type that was deleted": {
			linkEntry("20", "9", "14", "8"), "already linked: link 20, whose type no longer exists",
		},
	} {
		s.Run("is refused: "+name, func() {
			s.refused(newLinkAPI(tc.link), refundRequest(), domain.ErrOtherLink, tc.text)
		})
	}
}

func (s *TransactionLinkSuite) TestOtherLinkText() {
	s.Run("characters that change the display are escaped", func() {
		api := newLinkAPI(linkEntry("20", "6", "14", "8"))
		api.types = append(api.types, port.LinkType{ID: "6", Name: "odd", Forward: "b\u009b\u202eü", Backward: "a"})

		s.refused(api, refundRequest(), domain.ErrOtherLink, `"12 b\u009b\u202eü 7" (link 20)`)
	})
}

func (s *TransactionLinkSuite) TestLinkType() {
	s.Run("the exact name wins over a name that differs in case", func() {
		for _, name := range []string{"own", "OWN"} {
			req := refundRequest()
			req.Type = name

			link, err := s.link(newLinkAPI(), req)

			s.Require().NoError(err)
			s.Equal(name, link.Type)
		}
	})

	s.Run("the case is ignored if one name fits", func() {
		req := refundRequest()
		req.Type = "rEFUND"

		link, err := s.link(newLinkAPI(), req)

		s.Require().NoError(err)
		s.Equal("Refund", link.Type)
	})

	s.Run("several names that fit without their case are refused", func() {
		req := refundRequest()
		req.Type = "Own"

		s.refused(newLinkAPI(), req, domain.ErrAmbiguousLinkType, `ambiguous link type "Own", it can be "own", "OWN"`)
	})

	s.Run("an unknown name lists all names", func() {
		req := refundRequest()
		req.Type = "Refunds"

		s.refused(newLinkAPI(), req, domain.ErrUnknownLinkType,
			`unknown link type "Refunds", expected one of "Related", "Paid", "own", "Refund", "OWN"`)
	})
}

func (s *TransactionLinkSuite) TestSplits() {
	for _, id := range []string{"12", "7"} {
		s.Run("refuses transaction "+id, func() {
			api := newLinkAPI()
			api.splits[id] = []port.Split{{JournalID: "3"}, {JournalID: "4"}}

			_, err := s.link(api, refundRequest())

			split, ok := errors.AsType[*domain.SplitTransactionError](err)
			s.Require().True(ok, "%v", err)
			s.Equal(domain.SplitTransactionError{ID: id, JournalIDs: []string{"3", "4"}}, *split)
			s.Equal("transaction "+id+" has several splits, with the journal IDs 3, 4", split.Error())
			s.NotContains(api.got, storeLink)
		})
	}
}

func (s *TransactionLinkSuite) TestFailedReads() {
	for request, text := range map[string]string{
		readFrom: "transaction 12: ", readTo: "transaction 7: ", readTypes: "link types: ",
		readLinks: "links of transaction 12: ",
	} {
		for _, cause := range []error{errCall, port.ErrAnswer} {
			s.Run(request+": "+cause.Error(), func() {
				api := newLinkAPI()
				api.errs[request] = cause

				s.refused(api, refundRequest(), cause, text)
				s.Equal(request, api.got[len(api.got)-1], "nothing is sent after it")
			})
		}
	}
}

func (s *TransactionLinkSuite) TestFailedCreation() {
	s.Run("a lost answer says that the link may exist", func() {
		for _, cause := range []error{
			&port.TransportError{Cause: errCall}, &port.ResponseError{Kind: port.ErrServer},
			&port.ResponseError{Kind: port.ErrUnexpected}, port.ErrAnswer,
		} {
			api := newLinkAPI()
			api.errs[storeLink] = cause

			link, err := s.link(api, refundRequest())

			s.Require().ErrorIs(err, domain.ErrMaybeLinked)
			s.Require().ErrorIs(err, cause)
			s.Require().EqualError(err, "the link may have been created: "+cause.Error())
			s.Empty(link)
		}
	})

	s.Run("a refusal stays as it is", func() {
		for _, kind := range []error{port.ErrRejected, port.ErrRedirected} {
			cause := &port.ResponseError{Kind: kind, Message: "no"}
			api := newLinkAPI()
			api.errs[storeLink] = cause

			_, err := s.link(api, refundRequest())

			s.Equal(cause, err)
		}
	})
}

func TestTransactionLink(t *testing.T) {
	suite.Run(t, new(TransactionLinkSuite))
}
