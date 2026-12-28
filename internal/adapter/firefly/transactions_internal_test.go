//go:build unit

package firefly

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const splitDate = "2026-07-03T00:00:00+02:00"

// split is a split as the server has it. Its other fields are JSON.
func split(journal, tags, category, notes string) string {
	return fmt.Sprintf(`{"transaction_journal_id":%q,"description":"split %s","tags":%s,"category_name":%s,"notes":%s,`+
		`"date":%q,"amount":"1.00","type":"withdrawal","source_id":"5","destination_id":"6%s"}`, journal, journal, tags,
		category, notes, splitDate, journal)
}

// plain is a split without tags, category and notes.
func plain(journal string) string { return split(journal, `[]`, `null`, `null`) }

// group is an entry of type transactions.
func group(id, title string, splits ...string) string {
	return fmt.Sprintf(`{"type":"transactions","id":%q,"attributes":{"group_title":%s,"transactions":[%s]}}`, id, title,
		strings.Join(splits, ","))
}

func dataOf(entry string) string { return `{"data":` + entry + `}` }

// planned is the split that [split] makes, without tags, category and notes.
func planned(journal string) port.Split {
	return port.Split{JournalID: journal, Description: "split " + journal, Date: splitDate, Amount: "1.00"}
}

type TransactionsSuite struct {
	suite.Suite
}

func (s *TransactionsSuite) TestNames() {
	tag := func(id, name string) string {
		return `{"type":"tags","id":"` + id + `","attributes":{"tag":"` + name + `"}}`
	}

	s.Run("tags of all pages", func() {
		names, err := fullAPI(answers(pageOf(1, 2, 2, tag("1", "a")), pageOf(2, 2, 2, tag("2", "Other")))).
			Names(s.T().Context(), port.TextTag)

		s.Require().NoError(err)
		s.Equal([]string{"a", "Other"}, names)
	})

	s.Run("categories", func() {
		names, err := fullAPI(answers(pageOf(1, 1, 1, `{"id":"1","attributes":{"name":"Food"}}`))).
			Names(s.T().Context(), port.TextCategory)

		s.Require().NoError(err)
		s.Equal([]string{"Food"}, names)
	})

	s.Run("any other field is an error, because an empty list would look like no names", func() {
		for _, field := range []port.TextField{port.TextNote, port.TextGroupTitle, port.TextQuery} {
			server := answers()
			_, err := fullAPI(server).Names(s.T().Context(), field)

			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Empty(server.queries)
		}
	})

	s.Run("an entry that is not complete", func() {
		for _, entry := range []string{`{"id":"1"}`, tag("", "a"), tag("0", "a"), tag("2147483647", "a")} {
			_, err := fullAPI(answers(pageOf(1, 1, 1, entry))).Names(s.T().Context(), port.TextTag)

			s.Require().ErrorIs(err, port.ErrAnswer, entry)
			s.Require().NotErrorIs(err, port.ErrInvalidRequest, entry)
		}
	})
}

func (s *TransactionsSuite) TestSearchTransactions() {
	s.Run("the hits of all pages in their order", func() {
		server := answers(
			pageOf(1, 2, 3, group("1", `"g"`, plain("13"), plain("11"))), pageOf(2, 2, 3, group("2", `null`, plain("21"))),
		)

		found, err := fullAPI(server).SearchTransactions(s.T().Context(), "a b")

		s.Require().NoError(err)
		s.Equal([]port.FoundTransaction{
			{ID: "1", Splits: []port.Split{planned("13"), planned("11")}}, {ID: "2", Splits: []port.Split{planned("21")}},
		}, found)
		s.Require().Len(server.queries, 2)
		s.Equal([]string{"a b"}, server.queries[0]["query"])
	})

	s.Run("no hit", func() {
		found, err := fullAPI(answers(pageOf(1, 1, 0))).SearchTransactions(s.T().Context(), "q")

		s.Require().NoError(err)
		s.Empty(found)
	})

	lacking := func(name string) string {
		return group("2", `null`, strings.Replace(plain("21"), `"`+name+`"`, `"x"`, 1))
	}
	hits := map[string]string{
		"no splits": group("2", `null`), "an ID with paths": group("2/../3", `null`, plain("21")),
		"no journal": lacking(keyJournal), "no description": lacking(keyDescription), "no date": lacking(keyDate),
		"no amount": lacking(keyAmount),
	}
	for _, id := range []string{"", "0", "2147483647"} {
		hits["the ID '"+id+"'"] = group(id, `null`, plain("21"))
		hits["a split with the ID '"+id+"'"] = group("2", `null`, plain(id))
	}
	for name, entry := range hits {
		s.Run("a hit with "+name, func() {
			_, err := fullAPI(answers(pageOf(1, 1, 1, entry))).SearchTransactions(s.T().Context(), "q")

			s.Require().ErrorIs(err, port.ErrAnswer)
			s.Require().NotErrorIs(err, port.ErrInvalidRequest, "it would look like a mistake in the command line")
		})
	}
}

func (s *TransactionsSuite) TestTransaction() {
	read := func(text string) (port.Transaction, error) {
		return fullAPI(answers(text)).Transaction(s.T().Context(), "1")
	}
	title, category, notes := "g", "Food", "n"

	s.Run("all splits with their values", func() {
		t, err := read(dataOf(group("1", `"g"`, split("11", `["b","a"]`, `"Food"`, `"n"`), plain("12"))))

		s.Require().NoError(err)
		s.Equal(port.Transaction{ID: "1", Title: &title, Splits: []port.StoredSplit{
			{
				Split: planned("11"), Tags: []string{"b", "a"}, Category: &category, Notes: &notes,
				Source: "5", Destination: "611",
			},
			{Split: planned("12"), Tags: []string{}, Source: "5", Destination: "612"},
		}}, t)
	})

	complete := []string{plain("11"), plain("13")}
	and := func(splits ...string) string {
		return dataOf(group("1", `"g"`, slices.Concat(complete, splits)...))
	}
	texts := map[string]string{
		"no JSON":                     `<html>`,
		"another transaction":         dataOf(group("3", `"g"`, complete...)),
		"no splits":                   dataOf(group("1", `null`)),
		"no title":                    strings.Replace(and(), `"group_title"`, `"x"`, 1),
		"a title of a number":         dataOf(group("1", `1`, complete...)),
		"a repeated split":            and(plain("11")),
		"a split without tags":        and(split("12", `null`, `null`, `null`)),
		"a tag that is null":          and(split("12", `[null]`, `null`, `null`)),
		"tags that are a text":        and(split("12", `"a"`, `null`, `null`)),
		"a category of a number":      and(split("12", `[]`, `1`, `null`)),
		"invalid UTF-8":               and(split("12", `[]`, `null`, "\"\xff\"")),
		"invalid UTF-8 in the title":  dataOf(group("1", "\"\xff\"", complete...)),
		"a split that is no object":   and(`1`),
		"a split with the ID ''":      and(plain("")),
		"a split with the ID 0":       and(plain("0")),
		"a split with a too high ID":  and(plain("2147483647")),
		"a split with an ID of paths": and(plain("12/..")),
	}
	for _, name := range []string{
		keyJournal, keyDescription, keyDate, keyAmount, keyTags, keyCategory, keyNotes, keyType, keySource, keyDestination,
	} {
		texts["a split that lacks "+name] = and(strings.Replace(plain("12"), `"`+name+`"`, `"x"`, 1))
	}
	for _, id := range []string{"", "0", "2147483647", "x"} {
		texts["a source with the ID '"+id+"'"] = and(strings.Replace(plain("12"), `"5"`, `"`+id+`"`, 1))
		texts["a destination with the ID '"+id+"'"] = and(strings.Replace(plain("12"), `"612"`, `"`+id+`"`, 1))
	}
	for name, text := range texts {
		s.Run("not complete: "+name, func() {
			t, err := read(text)

			s.Require().ErrorIs(err, port.ErrAnswer)
			s.Require().NotErrorIs(err, port.ErrInvalidRequest, "it would look like a mistake in the command line")
			s.Empty(t)
		})
	}

	s.Run("the same after an update", func() {
		for name, text := range texts {
			_, err := fullAPI(answers(text)).UpdateTransaction(s.T().Context(), &port.Transaction{ID: "1"}, nil)

			s.Require().ErrorIs(err, port.ErrAnswer, name)
		}
	})

	s.Run("a call that fails", func() {
		a := fullAPI(roundTrip(func(*http.Request) (*http.Response, error) { return nil, errNoAnswer }))
		for name, call := range map[string]func(context.Context) error{
			"Transaction": func(ctx context.Context) error {
				_, err := a.Transaction(ctx, "1")

				return err
			},
			"UpdateTransaction": func(ctx context.Context) error {
				_, err := a.UpdateTransaction(ctx, &port.Transaction{ID: "1"}, nil)

				return err
			},
			"SearchTransactions": func(ctx context.Context) error {
				_, err := a.SearchTransactions(ctx, "q")

				return err
			},
			"Names": func(ctx context.Context) error {
				_, err := a.Names(ctx, port.TextTag)

				return err
			},
		} {
			err := call(s.T().Context())

			s.Require().ErrorIs(err, port.ErrTransport, name)
			s.Require().NotErrorIs(err, port.ErrAnswer, name)
		}
	})
}

// TestNotUpdatable has the transactions of several splits that an update would damage, or that cannot be updated.
func (s *TransactionsSuite) TestNotUpdatable() {
	booked := func(journal, kind, source, destination string) string {
		return strings.NewReplacer(`"type":"withdrawal"`, `"type":"`+kind+`"`, `"source_id":"5"`, `"source_id":"`+source+`"`,
			`"destination_id":"6`+journal+`"`, `"destination_id":"`+destination+`"`).Replace(plain(journal))
	}

	for name, tc := range map[string]struct {
		title string
		// others are the type, the source and the destination of 12, which is not to change. 11 and 13 go from 5 to 6.
		kind   string
		others [3]string
		want   error // nil if it is updated
	}{
		"withdrawals from one account":   {`"g"`, "withdrawal", [3]string{"withdrawal", "5", "7"}, nil},
		"withdrawals from two accounts":  {`"g"`, "withdrawal", [3]string{"withdrawal", "7", "6"}, port.ErrOtherAccounts},
		"deposits to one account":        {`"g"`, "deposit", [3]string{"deposit", "7", "6"}, nil},
		"deposits to two accounts":       {`"g"`, "deposit", [3]string{"deposit", "5", "7"}, port.ErrOtherAccounts},
		"transfers from two accounts":    {`"g"`, "transfer", [3]string{"transfer", "7", "6"}, port.ErrOtherAccounts},
		"transfers to two accounts":      {`"g"`, "transfer", [3]string{"transfer", "5", "7"}, port.ErrOtherAccounts},
		"transfers between two accounts": {`"g"`, "transfer", [3]string{"transfer", "5", "6"}, nil},
		"a withdrawal among other types": {
			`"g"`, "opening balance", [3]string{"withdrawal", "7", "6"}, port.ErrOtherAccounts,
		},
		"opening balances":                {`"g"`, "opening balance", [3]string{"opening balance", "7", "8"}, nil},
		"reconciliations":                 {`"g"`, "reconciliation", [3]string{"reconciliation", "7", "8"}, nil},
		"liability credits":               {`"g"`, "liability credit", [3]string{"liability credit", "7", "8"}, nil},
		"several splits without a title":  {`null`, "withdrawal", [3]string{"withdrawal", "5", "6"}, port.ErrNoTitle},
		"several splits with empty title": {`" "`, "withdrawal", [3]string{"withdrawal", "5", "6"}, port.ErrNoTitle},
	} {
		s.Run(name, func() {
			t, err := fullAPI(answers(dataOf(group("1", tc.title, booked("11", tc.kind, "5", "6"),
				booked("12", tc.others[0], tc.others[1], tc.others[2]), booked("13", tc.kind, "5", "6"))))).
				Transaction(s.T().Context(), "1")

			s.Require().NoError(err)
			s.Len(t.Splits, 3)
			if tc.want == nil {
				s.Require().NoError(t.NotUpdatable)
			} else {
				s.Require().ErrorIs(t.NotUpdatable, tc.want)
			}
		})
	}

	s.Run("one split needs no title", func() {
		t, err := fullAPI(answers(dataOf(group("1", `null`, plain("11"))))).Transaction(s.T().Context(), "1")

		s.Require().NoError(err)
		s.Require().NoError(t.NotUpdatable)
	})
}

func (s *TransactionsSuite) TestUpdateTransaction() {
	// Texts with characters that JSON escapes have to arrive unchanged.
	const special = "<b> & \"q\" \\ \u2028 ü"
	title, category, notes := "g", "Food", special
	before := func(title *string, journals ...string) *port.Transaction {
		t := &port.Transaction{ID: "1", Title: title}
		for _, journal := range journals {
			t.Splits = append(t.Splits, port.StoredSplit{Split: planned(journal), Tags: []string{"old"}})
		}

		return t
	}
	for name, tc := range map[string]struct {
		before  *port.Transaction
		changes []port.SplitChange
		title   any
		splits  []any
	}{
		"all splits, and only the changes": {
			before(&title, "11", "12", "13"),
			[]port.SplitChange{{JournalID: "13", Tags: []string{"a", "x"}}, {JournalID: "11", Category: &category}},
			"g",
			[]any{
				map[string]any{keyJournal: "11", keyCategory: "Food"},
				map[string]any{keyJournal: "12"},
				map[string]any{keyJournal: "13", keyTags: []any{"a", "x"}},
			},
		},
		"no tags are an empty list": {
			before(nil, "11"),
			[]port.SplitChange{{JournalID: "11", Tags: []string{}}},
			nil,
			[]any{map[string]any{keyJournal: "11", keyTags: []any{}}},
		},
		"notes": {
			before(nil, "11"),
			[]port.SplitChange{{JournalID: "11", Notes: &notes}},
			nil,
			[]any{map[string]any{keyJournal: "11", keyNotes: special}},
		},
	} {
		s.Run(name, func() {
			var got map[string]any
			a := fullAPI(roundTrip(func(r *http.Request) (*http.Response, error) {
				s.Equal(http.MethodPut, r.Method)
				data, err := io.ReadAll(r.Body)
				s.Require().NoError(err)
				s.Require().NoError(json.Unmarshal(data, &got))

				return answer(http.StatusOK, typeJSON, dataOf(group("1", `"h"`, plain("11"), plain("14")))), nil
			}))

			after, err := a.UpdateTransaction(s.T().Context(), tc.before, tc.changes)

			s.Require().NoError(err)
			want := map[string]any{"apply_rules": false, keyTransactions: tc.splits}
			if tc.title != nil {
				want[keyGroupTitle] = tc.title
			}
			s.Equal(want, got)
			s.Require().Len(after.Splits, 2, "the answer is returned, not the plan")
			s.Equal("h", *after.Title)
			s.Equal("14", after.Splits[1].JournalID)
		})
	}
}

func TestTransactions(t *testing.T) {
	suite.Run(t, new(TransactionsSuite))
}
