//go:build unit

package domain_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	readTags       = "tags"
	readCategories = "categories"
	search         = "search"
	getOne         = "get 1"
	getTwo         = "get 2"
	putOne         = "put 1"
	putTwo         = "put 2"
	splitDate      = "2026-07-03T00:00:00+02:00"
)

var errReport = errors.New("report")

// sentUpdate is what UpdateTransaction was called with.
type sentUpdate struct {
	before  port.Transaction
	changes []port.SplitChange
}

// editAPI is a Firefly III with tags, categories and transactions. A method that it lacks panics.
type editAPI struct {
	fakeAPI

	names map[port.TextField][]string
	found []port.FoundTransaction
	// transactions holds the answers by request.
	transactions map[string]port.Transaction
	// errs holds the errors by request, and queryErr the one of CheckQuery.
	errs     map[string]error
	queryErr error
	got      []string
	updates  []sentUpdate
	// before is called before each request with its text.
	before func(request string)
}

func (*editAPI) Operations() []port.FireflyOperation {
	return []port.FireflyOperation{{ID: "getTransaction"}, {ID: "updateTransaction", Changes: true}}
}

// StoredText trims spaces. The other rules are only for the texts of the tests, each in its own field.
func (*editAPI) StoredText(field port.TextField, text string) string {
	text = strings.TrimSpace(text)
	switch field {
	case port.TextTag:
		return strings.TrimSuffix(text, "\u200e")
	case port.TextCategory:
		return strings.ReplaceAll(text, "\t", "")
	case port.TextNote:
		return strings.NewReplacer("\r", " ", "\u00a0", " ").Replace(text)
	default:
		return text
	}
}

func (*editAPI) MaxLength(field port.TextField) int {
	if field == port.TextTag || field == port.TextCategory {
		return 255
	}

	return 0
}

func (a *editAPI) CheckQuery(string) error { return a.queryErr }

// called records a request and returns its error.
func (a *editAPI) called(request string) error {
	if a.before != nil {
		a.before(request)
	}
	a.got = append(a.got, request)

	return a.errs[request]
}

func (a *editAPI) Names(_ context.Context, field port.TextField) ([]string, error) {
	request := map[port.TextField]string{port.TextTag: readTags, port.TextCategory: readCategories}[field]

	return a.names[field], a.called(request)
}

func (a *editAPI) SearchTransactions(context.Context, string) ([]port.FoundTransaction, error) {
	return a.found, a.called(search)
}

func (a *editAPI) Transaction(_ context.Context, id string) (port.Transaction, error) {
	return a.transactions["get "+id], a.called("get " + id)
}

func (a *editAPI) UpdateTransaction(
	_ context.Context, before *port.Transaction, changes []port.SplitChange,
) (port.Transaction, error) {
	a.updates = append(a.updates, sentUpdate{before: *before, changes: changes})

	return a.transactions["put "+before.ID], a.called("put " + before.ID)
}

// decode writes the value of a JSON text to target.
func decode(text string, target any) {
	if err := json.Unmarshal([]byte(text), target); err != nil {
		panic(err)
	}
}

func foundSplit(journal string) port.Split {
	return port.Split{JournalID: journal, Description: "split " + journal, Date: splitDate, Amount: "1.00"}
}

// split is a split with the tags, the category and the notes in JSON.
func split(journal, tags, category, notes string) port.StoredSplit {
	stored := port.StoredSplit{Split: foundSplit(journal), Source: "5", Destination: "6"}
	decode(tags, &stored.Tags)
	decode(category, &stored.Category)
	decode(notes, &stored.Notes)

	return stored
}

// group is a transaction with a title in JSON.
func group(id, title string, splits ...port.StoredSplit) port.Transaction {
	t := port.Transaction{ID: id, Splits: splits}
	decode(title, &t.Title)

	return t
}

// hit is a transaction as a search returns it.
func hit(id string, journals ...string) port.FoundTransaction {
	found := port.FoundTransaction{ID: id}
	for _, journal := range journals {
		found.Splits = append(found.Splits, foundSplit(journal))
	}

	return found
}

// newEditAPI has transaction 1 with the splits 11, 12 and 13, and transaction 2 with the split 21. The search finds 13,
// 11 and 21. The updates answer with the tag x added to them.
func newEditAPI() *editAPI {
	plain := func(journal string) port.StoredSplit { return split(journal, `["a"]`, `null`, `null`) }
	tagged := func(journal string) port.StoredSplit { return split(journal, `["a","x"]`, `null`, `null`) }

	return &editAPI{
		errs:  map[string]error{},
		names: map[port.TextField][]string{port.TextTag: {"a", "Other"}, port.TextCategory: {"Food"}},
		found: []port.FoundTransaction{hit("1", "13", "11"), hit("2", "21")},
		transactions: map[string]port.Transaction{
			getOne: group("1", `"g"`, plain("11"), plain("12"), plain("13")),
			getTwo: group("2", `null`, plain("21")),
			putOne: group("1", `"g"`, tagged("11"), plain("12"), tagged("13")),
			putTwo: group("2", `null`, split("21", `["x","a"]`, `null`, `null`)),
		},
	}
}

type TransactionEditSuite struct {
	suite.Suite

	api   *editAPI
	edits []domain.SplitEdit
}

func TestTransactionEdit(t *testing.T) {
	suite.Run(t, new(TransactionEditSuite))
}

func (s *TransactionEditSuite) SetupTest() { s.SetupSubTest() }

func (s *TransactionEditSuite) SetupSubTest() { s.api, s.edits = newEditAPI(), nil }

func (s *TransactionEditSuite) edit(req domain.EditRequest) error {
	s.T().Helper()
	s.edits = nil

	return domain.NewFirefly(s.api, domain.FireflyOptions{}).EditTransactions(s.T().Context(), &req,
		func(e *domain.SplitEdit) error {
			s.edits = append(s.edits, *e)

			return nil
		})
}

// addX adds the tag x to what the search finds.
func addX() domain.EditRequest { return domain.EditRequest{Query: "q", AddTags: []string{"x"}} }

// results returns the journals of the edits with their states.
func (s *TransactionEditSuite) results() []string {
	words := map[domain.EditState]string{
		domain.EditPlanned: "planned", domain.EditDone: "done", domain.EditFailed: "failed", domain.EditUnknown: "unknown",
	}
	results := make([]string, 0, len(s.edits))
	for i := range s.edits {
		results = append(results, s.edits[i].Before.JournalID+" "+words[s.edits[i].State])
	}

	return results
}

func (s *TransactionEditSuite) TestRequests() {
	reads := []string{readTags, search}

	s.Run("reads everything first, and hands over all splits with only the changes", func() {
		s.Require().NoError(s.edit(addX()))

		s.Equal(append(slices.Clone(reads), getOne, putOne, getTwo, putTwo), s.api.got)
		s.Equal([]string{"13 done", "11 done", "21 done"}, s.results())
		s.Equal(domain.SplitEdit{
			State: domain.EditDone, ID: "1", Before: split("13", `["a"]`, `null`, `null`),
			Change: port.SplitChange{JournalID: "13", Tags: []string{"a", "x"}},
		}, s.edits[0])
		one, two := newEditAPI().transactions[getOne], newEditAPI().transactions[getTwo]
		tags := []string{"a", "x"}
		s.Equal([]sentUpdate{
			// The whole transaction is handed over, with the split 12 that the search did not find.
			{one, []port.SplitChange{{JournalID: "13", Tags: tags}, {JournalID: "11", Tags: tags}}},
			{two, []port.SplitChange{{JournalID: "21", Tags: tags}}},
		}, s.api.updates)
	})

	s.Run("a dry run sends the same reads and no change", func() {
		req := addX()
		req.DryRun = true

		s.Require().NoError(s.edit(req))

		s.Equal(append(slices.Clone(reads), getOne, getTwo), s.api.got)
		s.Equal([]string{"13 planned", "11 planned", "21 planned"}, s.results())
	})

	s.Run("a transaction without a change is read and left alone", func() {
		s.api.transactions[getOne] = s.api.transactions[putOne]

		s.Require().NoError(s.edit(addX()))

		s.Equal([]string{"21 done"}, s.results())
		s.NotContains(s.api.got, putOne)
	})

	s.Run("no hit", func() {
		s.api.found = nil

		s.Require().NoError(s.edit(addX()))

		s.Empty(s.edits)
	})

	s.Run("the result of a transaction is reported before the next request", func() {
		s.api.before = func(request string) {
			switch request {
			case getOne, putOne:
				s.Empty(s.edits)
			case getTwo, putTwo:
				s.Len(s.edits, 2)
			default: // the lists
			}
		}

		s.Require().NoError(s.edit(addX()))
	})
}

// TestExpect has a search that finds three splits in two transactions.
func (s *TransactionEditSuite) TestExpect() {
	for _, dryRun := range []bool{false, true} {
		var counts []int
		req := addX()
		req.DryRun, req.Found = dryRun, func(splits int) {
			s.Equal([]string{readTags, search}, s.api.got, "before the first transaction is read")
			counts = append(counts, splits)
		}

		s.Run("the number of splits is right", func() {
			expected := 3
			req.Expect = &expected

			s.Require().NoError(s.edit(req))

			s.Len(s.edits, 3)
			s.Equal([]int{3}, counts)
		})

		s.Run("another number ends the run after the search", func() {
			for expected, text := range map[int]string{
				0: "found 3, expected 0", 2: "found 3, expected 2", 4: "found 3, expected 4",
			} {
				s.api.got, counts = nil, nil
				req.Expect = &expected

				err := s.edit(req)

				s.Require().ErrorIs(err, domain.ErrOtherCount)
				s.Require().EqualError(err, "no change was made, the search finds another number of splits: "+text)
				s.Equal([]string{readTags, search}, s.api.got)
				s.Empty(s.edits)
				s.Empty(counts)
			}
		})
	}

	s.Run("0 is right without a hit", func() {
		s.api.found = nil
		req, expected := addX(), 0
		req.Expect = &expected

		s.Require().NoError(s.edit(req))
	})
}

// TestDryRun compares a dry run with the run that follows: it has to announce the very same changes.
func (s *TransactionEditSuite) TestDryRun() {
	category, note := "Food", "n"
	for name, tc := range map[string]struct {
		req   domain.EditRequest
		after func(split port.StoredSplit) port.StoredSplit
	}{
		"everything": {
			domain.EditRequest{
				Query: "q", AddTags: []string{"x"}, RemoveTags: []string{"a"}, Category: &category, AppendNote: &note,
			},
			func(old port.StoredSplit) port.StoredSplit { return split(old.JournalID, `["x"]`, `"Food"`, `"n"`) },
		},
		"the last tag": {
			domain.EditRequest{Query: "q", RemoveTags: []string{"a"}},
			func(old port.StoredSplit) port.StoredSplit { return split(old.JournalID, `[]`, `null`, `null`) },
		},
	} {
		s.Run(name, func() {
			one := s.api.transactions[getOne]
			s.api.transactions[putOne] = group("1", `"g"`, tc.after(one.Splits[0]), one.Splits[1], tc.after(one.Splits[2]))
			s.api.transactions[putTwo] = group("2", `null`, tc.after(s.api.transactions[getTwo].Splits[0]))

			dry := tc.req
			dry.DryRun = true
			s.Require().NoError(s.edit(dry))
			announced := s.edits
			s.Empty(s.api.updates)
			s.Require().NoError(s.edit(tc.req))

			s.Require().Len(s.edits, 3)
			var sent []port.SplitChange
			for _, update := range s.api.updates {
				sent = append(sent, update.changes...)
			}
			s.Require().Len(sent, 3)
			for i := range announced {
				s.Equal(domain.EditPlanned, announced[i].State)
				s.Equal(domain.EditDone, s.edits[i].State)
				announced[i].State = domain.EditDone

				s.Equal(announced[i].Before.JournalID, sent[i].JournalID)
				s.Require().NotNil(sent[i].Tags, "nil would leave the old tags")
				s.Equal(announced[i].Change.Tags, sent[i].Tags)
				if announced[i].Change.Category == nil {
					s.Nil(sent[i].Category)
					s.Nil(sent[i].Notes)

					continue
				}
				s.Equal(announced[i].Change.Category, sent[i].Category)
				s.Equal(announced[i].Change.Notes, sent[i].Notes)
			}
			s.Equal(announced, s.edits)
		})
	}

	s.Run("tags that do not change are not sent", func() {
		s.Require().Error(s.edit(domain.EditRequest{Query: "q", Category: &category}))

		s.Equal([]port.SplitChange{
			{JournalID: "13", Category: &category}, {JournalID: "11", Category: &category},
		}, s.api.updates[0].changes)
	})
}

// TestPlan has the change of the split 21, whose old tags, category and note are JSON.
func (s *TransactionEditSuite) TestPlan() {
	text := func(value string) *string { return &value }
	const (
		none    = `null`
		checked = "checked"
	)
	for name, tc := range map[string]*struct {
		tags, category, notes string
		req                   domain.EditRequest
		want                  *port.SplitChange // nil without a change
	}{
		"tags are compared exactly, and a repeated one is added once": {
			`["b","A"]`, none, none,
			domain.EditRequest{AddTags: []string{"a", " a"}, RemoveTags: []string{"B", "b "}},
			&port.SplitChange{Tags: []string{"A", "a"}},
		},
		"the only tag": {
			`["b"]`, none, none,
			domain.EditRequest{RemoveTags: []string{"b"}},
			&port.SplitChange{Tags: []string{}},
		},
		"a tag with a tab inside": {
			`["a\tb","ab"]`, none, none,
			domain.EditRequest{RemoveTags: []string{" a\tb "}},
			&port.SplitChange{Tags: []string{"ab"}},
		},
		"a tag that is not there": {`["b"]`, none, none, domain.EditRequest{RemoveTags: []string{"c"}}, nil},
		"a tag in another case is not removed": {
			`["b"]`, none, none, domain.EditRequest{RemoveTags: []string{"B"}}, nil,
		},
		"a tab inside a tag stays": {
			`[]`, none, none,
			domain.EditRequest{AddTags: []string{"a\tb\u00a0c\u200e"}},
			&port.SplitChange{Tags: []string{"a\tb\u00a0c"}},
		},
		"category": {
			`[]`, `"FOOD"`, none,
			domain.EditRequest{Category: text(" Fo\tod\n")},
			&port.SplitChange{Category: text("Food")},
		},
		"first category": {
			`[]`, none, none,
			domain.EditRequest{Category: text("Food")},
			&port.SplitChange{Category: text("Food")},
		},
		"the same category": {`[]`, `"Food"`, none, domain.EditRequest{Category: text("Food")}, nil},
		"first note": {
			`[]`, none, none,
			domain.EditRequest{AppendNote: text("a\r\nb\u00a0c ")},
			&port.SplitChange{Notes: text("a \nb c")},
		},
		"note": {
			`[]`, none, `"x\r\ny\n"`,
			domain.EditRequest{AppendNote: text(checked)},
			&port.SplitChange{Notes: text("x \ny\n\nchecked")},
		},
		"a note of white space": {
			`[]`, none, `" \n"`,
			domain.EditRequest{AppendNote: text(checked)},
			&port.SplitChange{Notes: text(checked)},
		},
		"the note is the text":           {`[]`, none, `"checked"`, domain.EditRequest{AppendNote: text(checked)}, nil},
		"the text is the last paragraph": {`[]`, none, `"x\n\nchecked"`, domain.EditRequest{AppendNote: text(checked)}, nil},
		"the note only ends with the text": {
			`[]`, none, `"unchecked"`,
			domain.EditRequest{AppendNote: text(checked)},
			&port.SplitChange{Notes: text("unchecked\n\nchecked")},
		},
	} {
		s.Run(name, func() {
			s.api.found = []port.FoundTransaction{hit("2", "21")}
			s.api.transactions[getTwo] = group("2", none, split("21", tc.tags, tc.category, tc.notes))
			tc.req.Query, tc.req.DryRun = "q", true

			s.Require().NoError(s.edit(tc.req))

			if tc.want == nil {
				s.Empty(s.edits)

				return
			}
			tc.want.JournalID = "21"
			s.Equal([]domain.SplitEdit{{
				ID: "2", Before: split("21", tc.tags, tc.category, tc.notes), Change: *tc.want,
			}}, s.edits)
		})
	}
}

func (s *TransactionEditSuite) TestInvalidRequests() {
	empty, food := " \n", "Food"
	long := strings.Repeat("ü", 256)
	for name, tc := range map[string]*struct {
		req    domain.EditRequest
		field  domain.EditField
		reason string
	}{
		"empty query": {
			domain.EditRequest{Query: empty, Category: &food},
			domain.EditQuery, "empty value",
		},
		"empty tag": {
			domain.EditRequest{Query: "q", AddTags: []string{"a", empty}},
			domain.EditAddTags, "empty value",
		},
		"empty tag to remove": {
			domain.EditRequest{Query: "q", RemoveTags: []string{empty}},
			domain.EditRemoveTags, "empty value",
		},
		"empty category": {
			domain.EditRequest{Query: "q", Category: &empty},
			domain.EditCategory, "empty value",
		},
		"empty note": {
			domain.EditRequest{Query: "q", AppendNote: &empty},
			domain.EditAppendNote, "empty value",
		},
		"long tag": {
			domain.EditRequest{Query: "q", AddTags: []string{long}},
			domain.EditAddTags, "longer than 255 characters",
		},
		"long old tag": {
			domain.EditRequest{Query: "q", RemoveTags: []string{long}},
			domain.EditRemoveTags, "longer than 255 characters",
		},
		"long category": {
			domain.EditRequest{Query: "q", Category: &long},
			domain.EditCategory, "longer than 255 characters",
		},
		"a tag to add and to remove": {
			domain.EditRequest{Query: "q", AddTags: []string{"b", "a "}, RemoveTags: []string{"a"}},
			domain.EditAddTags, `"a" is also to be removed`,
		},
		"tags that differ in case": {
			domain.EditRequest{Query: "q", AddTags: []string{"b", "a", "A"}},
			domain.EditAddTags,
			`"a" and "A" differ only in case, which is the same tag for some databases`,
		},
	} {
		s.Run(name, func() {
			err := s.edit(tc.req)

			var invalid *domain.EditValueError
			s.Require().ErrorAs(err, &invalid)
			s.Equal(tc.field, invalid.Field)
			s.Require().EqualError(err, "invalid value: "+tc.reason)
			s.Empty(s.api.got)
		})
	}

	s.Run("a name of 255 characters", func() {
		name := " " + strings.Repeat("ü", 255) + " "

		s.Require().NoError(s.edit(domain.EditRequest{Query: "q", Category: &name, DryRun: true}))
	})

	s.Run("a query and a note of 256 characters", func() {
		long := strings.Repeat("ü", 256)

		s.Require().NoError(s.edit(domain.EditRequest{Query: long, AppendNote: &long, DryRun: true}))
	})
}

func (s *TransactionEditSuite) TestRefusedQuery() {
	s.api.queryErr = &port.QueryError{Reason: "x"}

	s.Equal(s.api.queryErr, s.edit(addX()))

	s.Empty(s.api.got)
}

func (s *TransactionEditSuite) TestNames() {
	s.Run("a tag in another case, also in a dry run", func() {
		req := addX()
		req.AddTags = []string{"x", "other"}
		for _, req.DryRun = range []bool{true, false} {
			s.api.got = nil

			err := s.edit(req)

			s.Require().ErrorIs(err, domain.ErrOtherCase)
			s.Require().EqualError(err, `exists in another case: the tag "other" is there as "Other", use this spelling`)
			s.Equal([]string{readTags}, s.api.got)
		}
	})

	s.Run("a category in another case, also in a dry run", func() {
		name := "FOOD"
		for _, dryRun := range []bool{true, false} {
			s.api.got = nil

			s.Require().EqualError(s.edit(domain.EditRequest{Query: "q", Category: &name, DryRun: dryRun}),
				`exists in another case: the category "FOOD" is there as "Food", use this spelling`)
			s.Equal([]string{readCategories}, s.api.got)
		}
	})

	s.Run("the exact name wins, wherever it is", func() {
		for _, names := range [][]string{{"X", "x"}, {"x", "X"}} {
			s.api.names[port.TextTag] = names

			s.Require().NoError(s.edit(addX()))
		}
	})

	s.Run("tags to remove are not looked up", func() {
		s.Require().NoError(s.edit(domain.EditRequest{Query: "q", RemoveTags: []string{"other"}}))

		s.NotContains(s.api.got, readTags)
	})
}

// TestFailuresBeforeTheFirstChange has the failures after which no transaction may be touched.
func (s *TransactionEditSuite) TestFailuresBeforeTheFirstChange() {
	category := "New"
	req := addX()
	req.Category = &category

	for request, text := range map[string]string{
		readTags: "tag names: ", readCategories: "category names: ", search: "search: ",
	} {
		s.Run(request, func() {
			for _, cause := range []error{errCall, port.ErrAnswer, port.ErrListChanged} {
				s.api.errs[request] = cause

				err := s.edit(req)

				s.Require().ErrorIs(err, cause)
				s.Require().NotErrorIs(err, domain.ErrEditStopped)
				s.Require().EqualError(err, text+cause.Error())
				s.Empty(s.edits)
				s.NotContains(s.api.got, getOne)
			}
		})
	}
}

// TestReadFailures has the failures of reading transaction 1 again. It must not be changed.
func (s *TransactionEditSuite) TestReadFailures() {
	plain := func(journal string) port.StoredSplit { return split(journal, `[]`, `null`, `null`) }

	for name, tc := range map[string]struct {
		answer port.Transaction
		err    error
		text   string
	}{
		"a split is gone": {
			group("1", `"g"`, plain("11"), plain("12")), domain.ErrSplitGone,
			"not changed: the transaction no longer has this split: 13",
		},
		"only another split is in": {
			group("1", `"g"`, plain("12")), domain.ErrSplitGone, "not changed: the transaction no longer has this split: 13",
		},
		"the transaction is gone": {port.Transaction{}, port.ErrNotFound, "not found"},
	} {
		s.Run(name+", and the others are changed", func() {
			s.api.transactions[getOne] = tc.answer
			if tc.answer.ID == "" {
				s.api.errs[getOne] = tc.err
			}

			s.Require().ErrorIs(s.edit(addX()), domain.ErrEditFailed)

			s.Equal([]string{"13 failed", "11 failed", "21 done"}, s.results())
			s.Require().ErrorIs(s.edits[0].Err, tc.err)
			s.Require().ErrorContains(s.edits[0].Err, tc.text)
			s.Equal(tc.answer.ID != "", errors.Is(s.edits[0].Err, domain.ErrNotChanged))
			s.Equal("split 13", s.edits[0].Before.Description)
			s.Nil(s.edits[0].Change.Tags)
			s.NotContains(s.api.got, putOne)
		})
	}

	for name, cause := range map[string]error{
		"an answer that is not complete": port.ErrAnswer, "a lost answer": &port.TransportError{Cause: errCall},
	} {
		s.Run(name+" stops the run", func() {
			s.api.errs[getOne] = cause

			err := s.edit(addX())

			s.Require().ErrorIs(err, domain.ErrEditStopped)
			s.Require().ErrorIs(err, cause)
			s.Require().EqualError(err, "stopped: transaction 1: "+cause.Error())
			stopped, ok := errors.AsType[*domain.EditStoppedError](err)
			s.Require().True(ok)
			s.Equal(1, stopped.Left)
			s.False(stopped.Sent)
			s.Equal([]string{"13 failed", "11 failed"}, s.results())
			s.NotContains(s.api.got, putOne)
			s.NotContains(s.api.got, getTwo)
		})
	}
}

// TestNotUpdatable has a transaction that an update would damage, or that cannot be updated.
func (s *TransactionEditSuite) TestNotUpdatable() {
	for _, reason := range []error{port.ErrOtherAccounts, port.ErrNoTitle} {
		s.Run(reason.Error(), func() {
			one := s.api.transactions[getOne]
			one.NotUpdatable = reason
			s.api.transactions[getOne] = one
			for _, dryRun := range []bool{true, false} {
				req := addX()
				req.DryRun = dryRun

				s.Require().ErrorIs(s.edit(req), domain.ErrEditFailed)

				s.Equal([]string{"13 failed", "11 failed"}, s.results()[:2])
				s.Require().ErrorIs(s.edits[0].Err, reason)
				s.Require().ErrorIs(s.edits[0].Err, domain.ErrNotChanged)
				s.Require().EqualError(s.edits[0].Err, "not changed: "+reason.Error())
				s.NotNil(s.edits[0].Change.Tags)
				s.Len(s.edits, 3, "the next transaction is changed")
				s.NotContains(s.api.got, putOne)
			}

			s.Require().NoError(s.edit(domain.EditRequest{Query: "q", RemoveTags: []string{"none"}}))
			s.Empty(s.edits, "nothing to change is no failure")
		})
	}
}

func (s *TransactionEditSuite) TestChangeFailures() {
	for name, kind := range map[string]error{"refused": port.ErrRejected, "gone": port.ErrNotFound} {
		s.Run("a transaction that is "+name+" does not stop the others", func() {
			s.api.errs[putOne] = &port.ResponseError{Kind: kind}

			s.Require().ErrorIs(s.edit(addX()), domain.ErrEditFailed)

			s.Equal([]string{"13 failed", "11 failed", "21 done"}, s.results())
			s.NotNil(s.edits[0].Change.Tags)
		})
	}

	for name, tc := range map[string]struct {
		err   error
		state string
	}{
		"no answer":       {&port.TransportError{Cause: errCall}, "unknown"},
		"a part of one":   {port.ErrAnswer, "unknown"},
		"a server error":  {&port.ResponseError{Kind: port.ErrServer}, "unknown"},
		"a wrong token":   {&port.ResponseError{Kind: port.ErrUnauthorized}, "failed"},
		"another answer":  {&port.ResponseError{Kind: port.ErrUnexpected}, "unknown"},
		"a check of ours": {&port.InvalidRequestError{Reason: "x"}, "failed"},
	} {
		s.Run(name+" stops the run", func() {
			s.api.errs[putOne] = tc.err

			err := s.edit(addX())

			s.Require().ErrorIs(err, domain.ErrEditStopped)
			s.Require().ErrorIs(err, tc.err)
			s.Require().NotErrorIs(err, domain.ErrNotChanged)
			s.Require().EqualError(err, "stopped: transaction 1: "+tc.err.Error())
			s.Equal([]string{"13 " + tc.state, "11 " + tc.state}, s.results())
			s.NotContains(s.api.got, getTwo)
		})
	}

	s.Run("a run that stops at the last transaction leaves none", func() {
		s.api.errs[putTwo] = &port.ResponseError{Kind: port.ErrServer}

		stopped, ok := errors.AsType[*domain.EditStoppedError](s.edit(addX()))

		s.Require().True(ok)
		s.Zero(stopped.Left)
		s.True(stopped.Sent)
		s.Equal([]string{"13 done", "11 done", "21 unknown"}, s.results())
	})
}

// TestStoredOtherwise has the answers that differ from the plan for transaction 1.
func (s *TransactionEditSuite) TestStoredOtherwise() {
	const (
		stored   = "the change was made, but Firefly III stored something else: "
		others   = "the change was made, but the transaction has other values than before: "
		somebody = "; somebody else may have changed it"
	)
	category, note := "Food", "n"
	req := domain.EditRequest{Query: "q", AddTags: []string{"x"}, Category: &category, AppendNote: &note}
	good := func(journal string) port.StoredSplit { return split(journal, `["x","a"]`, `"Food"`, `"n"`) }
	other := split("12", `["a"]`, `null`, `null`)
	with := func(stored port.StoredSplit, change func(*port.StoredSplit)) port.StoredSplit {
		change(&stored)

		return stored
	}
	both := []string{"13 failed", "11 failed"}

	for name, tc := range map[string]struct {
		title   string
		splits  []port.StoredSplit
		results []string
		text    string
	}{
		"tag": {
			`"g"`,
			[]port.StoredSplit{split("11", `["a","X"]`, `"Food"`, `"n"`), other, good("13")},
			[]string{"13 done", "11 failed"},
			stored + `tags ["a" "X"]`,
		},
		"category": {
			`"g"`,
			[]port.StoredSplit{good("11"), other, split("13", `["a","x"]`, `"Fööd"`, `"n"`)},
			[]string{"13 failed", "11 done"},
			stored + `category "Fööd"`,
		},
		"no note, no category": {
			`"g"`,
			[]port.StoredSplit{good("11"), other, split("13", `["a","x"]`, `null`, `null`)},
			[]string{"13 failed", "11 done"},
			stored + `no category, no notes`,
		},
		"another split is missing": {
			`"g"`,
			[]port.StoredSplit{good("11"), good("13")},
			both,
			others + `2 splits instead of 3, split 12 is missing` + somebody,
		},
		"the changed split is missing": {
			`"g"`,
			[]port.StoredSplit{good("11"), other, good("14")},
			[]string{"13 failed", "11 done"},
			others + `the split is missing` + somebody,
		},
		"another split has a new ID": {
			`"g"`,
			[]port.StoredSplit{good("11"), split("15", `["a"]`, `null`, `null`), good("13")},
			both,
			others + `split 12 is missing` + somebody,
		},
		"another split lost its tags": {
			`"g"`,
			[]port.StoredSplit{good("11"), split("12", `[]`, `null`, `null`), good("13")},
			both,
			others + `split 12: tags []` + somebody,
		},
		"another split changed too": {
			`"g"`,
			[]port.StoredSplit{good("11"), split("12", `["a"]`, `"Food"`, `"n"`), good("13")},
			both,
			others + `split 12: category "Food", split 12: notes "n"` + somebody,
		},
		"the amount of another split": {
			`"g"`,
			[]port.StoredSplit{
				good("11"), with(other, func(t *port.StoredSplit) { t.Amount = "2.00" }), good("13"),
			},
			both,
			others + `split 12: amount "2.00"` + somebody,
		},
		"the accounts of the changed split": {
			`"g"`,
			[]port.StoredSplit{
				good("11"), other, with(good("13"), func(t *port.StoredSplit) { t.Source, t.Destination = "7", "8" }),
			},
			[]string{"13 failed", "11 done"},
			others + `source account "7", destination account "8"` + somebody,
		},
		"an account of another split": {
			`"g"`,
			[]port.StoredSplit{
				good("11"), with(other, func(t *port.StoredSplit) { t.Destination = "8" }), good("13"),
			},
			both,
			others + `split 12: destination account "8"` + somebody,
		},
		"the rest of the changed split": {
			`"g"`,
			[]port.StoredSplit{
				good("11"), other,
				with(good("13"), func(t *port.StoredSplit) { t.Description, t.Date, t.Amount = "d", "2026", "3" }),
			},
			[]string{"13 failed", "11 done"},
			others + `description "d", date "2026", amount "3"` + somebody,
		},
		"title": {
			`"h"`,
			[]port.StoredSplit{good("11"), other, good("13")},
			[]string{"13 failed", "11 failed"},
			stored + `title "h" instead of "g"`,
		},
		"no title": {
			`null`,
			[]port.StoredSplit{good("11"), other, good("13")},
			[]string{"13 failed", "11 failed"},
			stored + `title none instead of "g"`,
		},
	} {
		s.Run(name, func() {
			s.api.transactions[putOne] = group("1", tc.title, tc.splits...)

			err := s.edit(req)

			s.Require().ErrorIs(err, domain.ErrEditStopped)
			s.Require().EqualError(err, "stopped: transaction 1: "+tc.text)
			s.Equal(strings.Contains(tc.text, stored), errors.Is(err, domain.ErrStoredOtherwise))
			s.Equal(strings.Contains(tc.text, others), errors.Is(err, domain.ErrOtherValues))
			s.Equal(tc.results, s.results())
			s.NotContains(s.api.got, getTwo)
		})
	}

	s.Run("both kinds of differences are in the result of the split", func() {
		s.api.transactions[putOne] = group("1", `"g"`,
			good("11"), split("12", `[]`, `null`, `null`), split("13", `["a","x"]`, `null`, `"n"`))

		s.Require().Error(s.edit(req))

		s.Require().EqualError(s.edits[0].Err, stored+"no category; "+others+"split 12: tags []"+somebody)
		s.Require().EqualError(s.edits[1].Err, others+"split 12: tags []"+somebody)
	})

	s.Run("the order of tags does not matter, also in a split that does not change", func() {
		s.api.transactions[getOne] = group("1", `"g"`, split("11", `["a"]`, `null`, `null`),
			split("12", `["b","a"]`, `null`, `null`), split("13", `["a"]`, `null`, `null`))
		s.api.transactions[putOne] = group("1", `"g"`, good("11"), split("12", `["a","b"]`, `null`, `null`), good("13"))
		s.api.found = s.api.found[:1]

		s.Require().NoError(s.edit(req))

		s.Equal([]string{"13 done", "11 done"}, s.results())
	})

	for name, tc := range map[string]struct {
		req                   *domain.EditRequest
		tags, category, notes string
		text                  string
	}{
		"only a tag is to change": {
			&domain.EditRequest{AddTags: []string{"x"}}, `["a","x"]`, `"Food"`, `"n"`, `category "Food", notes "n"`,
		},
		"only the category is to change": {
			&domain.EditRequest{Category: &category}, `["b"]`, `"Food"`, `"n"`, `tags ["b"], notes "n"`,
		},
		"only the note is to change": {
			&domain.EditRequest{AppendNote: &note}, `["b"]`, `"Food"`, `"n"`, `tags ["b"], category "Food"`,
		},
	} {
		s.Run(name, func() {
			s.api.found = []port.FoundTransaction{hit("2", "21")}
			s.api.transactions[getTwo] = group("2", `null`, split("21", `["a"]`, `null`, `null`))
			s.api.transactions[putTwo] = group("2", `null`, split("21", tc.tags, tc.category, tc.notes))
			tc.req.Query = "q"

			s.Require().ErrorIs(s.edit(*tc.req), domain.ErrOtherValues)

			s.Require().EqualError(s.edits[0].Err, others+tc.text+somebody)
		})
	}
}

func (s *TransactionEditSuite) TestInterruption() {
	svc := func() *domain.Firefly { return domain.NewFirefly(s.api, domain.FireflyOptions{}) }
	req := addX()

	s.Run("nothing is sent after a report that fails", func() {
		reported := 0
		err := svc().EditTransactions(s.T().Context(), &req, func(*domain.SplitEdit) error {
			reported++

			return errReport
		})

		s.Require().ErrorIs(err, domain.ErrEditStopped)
		s.Require().ErrorIs(err, errReport)
		s.Require().EqualError(err, "stopped: report")
		s.Equal(1, reported)
		s.Equal(putOne, s.api.got[len(s.api.got)-1])
	})

	s.Run("nothing is sent after the context has ended", func() {
		ctx, cancel := context.WithCancelCause(s.T().Context())
		err := svc().EditTransactions(ctx, &req, func(*domain.SplitEdit) error {
			cancel(errCall)

			return nil
		})

		s.Require().ErrorIs(err, domain.ErrEditStopped)
		s.Require().ErrorIs(err, port.ErrTransport)
		s.Require().ErrorIs(err, errCall)
		s.Equal(putOne, s.api.got[len(s.api.got)-1])
	})
}

func (s *TransactionEditSuite) TestReadOnly() {
	s.api.found = []port.FoundTransaction{hit("2", "21")}
	svc := domain.NewFirefly(s.api, domain.FireflyOptions{ReadOnly: true})
	req := domain.EditRequest{Query: "q", RemoveTags: []string{"a"}}

	err := svc.EditTransactions(s.T().Context(), &req, func(*domain.SplitEdit) error { return nil })

	s.Require().ErrorIs(err, domain.ErrReadOnly)
	s.NotContains(s.api.got, putTwo, "even if the handler did not refuse it")
}
