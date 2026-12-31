//go:build unit

package firefly

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

type LookupSuite struct {
	suite.Suite
}

// server answers the requests by the last part of their paths, and any other one with 404. got collects the paths.
func (s *LookupSuite) server(answersTo map[string]string, got *[]string) *API {
	s.T().Helper()

	return fullAPI(roundTrip(func(r *http.Request) (*http.Response, error) {
		path := strings.TrimPrefix(r.URL.EscapedPath(), "/base/api/v1/")
		*got = append(*got, path)
		name, err := url.PathUnescape(path[strings.LastIndex(path, "/")+1:])
		s.Require().NoError(err)
		if text, ok := answersTo[name]; ok {
			return answer(http.StatusOK, typeJSON, text), nil
		}

		return answer(http.StatusNotFound, typeJSON, `{}`), nil
	}))
}

// tagOf returns the answer to getTag, and preferenceOf the one to getPreference.
func tagOf(id, name string) string {
	return `{"data":{"id":"` + id + `","attributes":{"tag":"` + name + `"}}}`
}

func preferenceOf(id, name string) string {
	return `{"data":{"id":"` + id + `","attributes":{"name":"` + name + `"}}}`
}

func (s *LookupSuite) TestNames() {
	const food = `Firefly III takes the tag "food" with the ID 7 for it`
	for _, tc := range []struct {
		operation, arg string
		answers        map[string]string
		// lookups is the number of requests before the last one.
		lookups int
		refused string
		missing bool
	}{
		{"getTag", "food", nil, 0, "", false},
		{"getTag", "-7", nil, 0, "", false},
		{"getTag", "\u00a07", nil, 0, "", false},
		{"getTag", "++7", nil, 0, "", false},
		{"getTag", "+", nil, 0, "", false},
		// A text with a number at its start.
		{"getTag", "7 weeks", map[string]string{"7 weeks": tagOf("9", "7 weeks")}, 1, "", false},
		{"getTag", "7 WEEKS", map[string]string{"7 WEEKS": tagOf("9", "7 weeks")}, 1, "", false},
		{"getTag", "+7", map[string]string{"+7": tagOf("9", "+7")}, 1, "", false},
		{"getTag", "+49 phone", map[string]string{"+49 phone": tagOf("9", "+49 phone")}, 1, "", false},
		{"getTag", "7 weeks", map[string]string{"7 weeks": tagOf("7", "food")}, 1, food, true},
		{"getTag", "+7", map[string]string{"+7": tagOf("7", "food")}, 1, food, true},
		{"getTag", "+7", map[string]string{"+7": tagOf("7", "7")}, 1, `Firefly III takes the tag "7" with the ID 7`, true},
		{"getTag", "\t7", map[string]string{"\t7": tagOf("7", "food")}, 1, food, true},
		{"getTag", "7 weeks", nil, 1, "", false}, // the server answers itself
		// A number.
		{"getTag", "7", map[string]string{"7": tagOf("7", "food")}, 1, "", false},
		{"getTag", "07", map[string]string{"07": tagOf("7", "food")}, 1, "", false},
		{"getTag", "2026", map[string]string{"2026": tagOf("9", "2026")}, 2, "", false},
		{
			"getTag", "7",
			map[string]string{"7": tagOf("9", "7"), zeros + "7": tagOf("7", "food")},
			2,
			`it is the name of the tag with the ID 9 and also the ID of the tag "food"; a zero in front makes it an ID`, false,
		},
		{"deleteTag", "7 weeks", map[string]string{"7 weeks": tagOf("7", "food")}, 1, food, true},
		// Of the name of a preference, Firefly III reads only some characters.
		{"getPreference", "#x", nil, 0, "", false},
		{"getPreference", "77 ABC", map[string]string{"77 ABC": preferenceOf("9", "77abc")}, 1, "", false},
		{
			"getPreference", "#10",
			map[string]string{"#10": preferenceOf("10", "locale")},
			1,
			`Firefly III takes the preference "locale" with the ID 10 for it`, true,
		},
	} {
		s.Run(tc.operation+" "+tc.arg, func() {
			var got []string
			a := s.server(tc.answers, &got)

			result, err := a.Call(s.T().Context(), port.FireflyRequest{OperationID: tc.operation, Args: []string{tc.arg}})

			if tc.refused == "" {
				if err == nil {
					s.Require().NoError(result.Body.Close())
				}
				s.Require().NotErrorIs(err, port.ErrInvalidRequest)
				s.Len(got, tc.lookups+1)

				return
			}
			s.Require().ErrorContains(err, tc.refused)
			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Equal(tc.missing, errors.Is(err, port.ErrNotFound))
			s.Len(got, tc.lookups)
		})
	}
}

func (s *LookupSuite) TestNamesUnusable() {
	for _, tc := range []struct {
		answers map[string]string
		lookups int
	}{
		{map[string]string{"7": `{"data":{"id":"7","attributes":{}}}`}, 1},
		{map[string]string{"7": `{"data":{"attributes":{"tag":"a"}}}`}, 1},
		{map[string]string{"7": tagOf("9", "7"), zeros + "7": `{}`}, 2},
	} {
		var got []string

		_, err := s.server(tc.answers, &got).Call(s.T().Context(),
			port.FireflyRequest{OperationID: "getTag", Args: []string{"7"}})

		s.Require().ErrorIs(err, port.ErrAnswer)
		s.Require().ErrorIs(err, port.ErrNotSent)
		s.Len(got, tc.lookups)
	}
}

// TestLossOfAnotherTag covers an update whose argument leads to another tag: its location says nothing.
func (s *LookupSuite) TestLossOfAnotherTag() {
	var got []string
	a := s.server(map[string]string{"7 weeks": tagOf("7", "food")}, &got)

	_, err := a.Loss(s.T().Context(), port.FireflyRequest{
		OperationID: "updateTag", Args: []string{"7 weeks"}, JSON: []byte(`{"description":"a"}`),
	})

	s.Require().ErrorIs(err, port.ErrNotFound)
	s.Equal([]string{"tags/7%20weeks"}, got)
}

// TestEmptyLists covers the lists for which the server would return all transactions.
func (s *LookupSuite) TestEmptyLists() {
	const entry = `{"data":{"id":"7","attributes":{}}}`
	link := func(typeID string) string {
		return `{"id":"` + typeID + `","attributes":{"link_type_id":"` + typeID + `"}}`
	}
	none := pageOf(1, 1, 0)
	for name, tc := range map[string]struct {
		operation string
		answers   []string
		// want is the last answer if it is the one to the list itself.
		want  string
		paths []string
		// query is the search for the transactions of a recurrence, without the zero in front of its ID.
		query string
	}{
		"recurrence with transactions": {
			"listTransactionByRecurrence",
			[]string{pageOf(1, 1, 1, "{}"), none},
			none,
			[]string{"search/transactions", "recurrences/07/transactions"},
			"recurrence_id:7",
		},
		"recurrence without": {
			"listTransactionByRecurrence",
			[]string{none, entry},
			emptyPage,
			[]string{"search/transactions", "recurrences/07"},
			"recurrence_id:7",
		},
		"link type with links, on a later page": {
			"listTransactionByLinkType",
			[]string{pageOf(1, 2, 3, link("1"), link("77")), pageOf(2, 2, 3, link("7")), none},
			none,
			[]string{"transaction-links", "transaction-links", "link-types/07/transactions"},
			"",
		},
		"link type without": {
			"listTransactionByLinkType",
			[]string{pageOf(1, 1, 1, link("77")), entry},
			emptyPage,
			[]string{"transaction-links", "link-types/07"},
			"",
		},
	} {
		s.Run(name, func() {
			for all, call := range map[bool]func(*API) (port.FireflyResult, error){
				false: func(a *API) (port.FireflyResult, error) {
					return a.Call(s.T().Context(), port.FireflyRequest{OperationID: tc.operation, Args: []string{"07"}})
				},
				true: func(a *API) (port.FireflyResult, error) {
					return a.CallAll(s.T().Context(), port.FireflyRequest{OperationID: tc.operation, Args: []string{"07"}})
				},
			} {
				server, paths := answers(tc.answers...), []string(nil)
				query := ""

				result, err := call(fullAPI(roundTrip(func(r *http.Request) (*http.Response, error) {
					paths = append(paths, strings.TrimPrefix(r.URL.Path, "/base/api/v1/"))
					query += r.URL.Query().Get("query")

					return server.RoundTrip(r)
				})))

				s.Require().NoError(err)
				got, err := io.ReadAll(result.Body)
				s.Require().NoError(err)
				s.Require().NoError(result.Body.Close())
				if !all {
					s.JSONEq(tc.want, string(got))
				}
				s.Contains(string(got), `"data":[]`)
				s.Equal(tc.paths, paths)
				s.Equal(tc.query, query)
			}
		})
	}
}

// TestEmptyListsFail covers a parent that does not exist, for which the server answers itself, and lookups that fail.
func (s *LookupSuite) TestEmptyListsFail() {
	call := func(a *API, operation string) error {
		_, err := a.Call(s.T().Context(), port.FireflyRequest{OperationID: operation, Args: []string{"7"}})

		return err
	}

	var got []string
	err := call(s.server(map[string]string{"transactions": pageOf(1, 1, 0)}, &got), "listTransactionByRecurrence")
	s.Require().NoError(err)
	s.Len(got, 3)

	for _, operation := range []string{"listTransactionByRecurrence", "listTransactionByLinkType"} {
		got = nil
		err = call(s.server(nil, &got), operation)
		s.Require().ErrorIs(err, port.ErrNotSent)
		s.Len(got, 1)
	}
	s.Require().ErrorIs(call(fullAPI(answers(`{}`)), "listTransactionByRecurrence"), port.ErrNoList)
}

// TestBodies covers what a body can say about the stored account or object group.
func (s *LookupSuite) TestBodies() {
	account := func(latitude string) string { return `{"data":{"attributes":{"latitude":` + latitude + `}}}` }
	const (
		location = "Firefly III cannot remove the location of an account"
		groups   = `object_group_id 7 is the group "food" and not the one in object_group_title`
		food     = `{"data":{"attributes":{"title":"food"}}}`
	)
	for _, tc := range []struct{ operation, body, stored, path, want string }{
		{"updateAccount", `{"name":"a","latitude":null}`, account("0"), "accounts/7", location},
		{"updateAccount", `{"name":"a","longitude":null}`, account("1.5"), "accounts/7", location},
		{"updateAccount", `{"name":"a","latitude":1,"longitude":2,"zoom_level":null}`, account("1"), "accounts/7", location},
		{"updateAccount", `{"name":"a","latitude":null}`, account("null"), "accounts/7", ""},
		{"updateAccount", `{"name":"a","latitude":null}`, "", "accounts/7", ""},
		{"updateAccount", `{"name":"a","latitude":1,"longitude":2,"zoom_level":3}`, "", "", ""},
		{"updateAccount", `{"name":"a"}`, "", "", ""},
		{"updateBill", `{"object_group_id":"7","object_group_title":"rent"}`, food, "object-groups/7", groups},
		{"updateBill", `{"object_group_id":"7","object_group_title":"Food"}`, food, "object-groups/7", groups},
		{"updatePiggyBank", `{"object_group_id":"7","object_group_title":" food "}`, food, "object-groups/7", ""},
		{"updateBill", `{"object_group_id":"7","object_group_title":"rent"}`, "", "object-groups/7", ""},
		{"updateBill", `{"object_group_id":"7","object_group_title":" "}`, "", "", ""},
		{"updateBill", `{"object_group_id":"7","object_group_title":null}`, "", "", ""},
		{"updateBill", `{"object_group_id":"7"}`, "", "", ""},
		{"updateBill", `{"object_group_id":"0","object_group_title":"rent"}`, "", "", ""},
		{"updateBill", `{"object_group_title":"rent"}`, "", "", ""},
	} {
		s.Run(tc.operation+" "+tc.body+" "+tc.stored, func() {
			var got []string
			stored := map[string]string{}
			if tc.stored != "" {
				stored["7"] = tc.stored
			}

			_, err := s.server(stored, &got).Call(s.T().Context(), port.FireflyRequest{
				OperationID: tc.operation, Args: []string{"7"}, JSON: []byte(tc.body),
			})

			lookups := got
			if tc.want == "" {
				s.Require().NotErrorIs(err, port.ErrInvalidRequest)
				lookups = got[:len(got)-1]
			} else {
				s.Require().ErrorIs(err, port.ErrInvalidRequest)
				s.Require().ErrorContains(err, tc.want)
			}
			s.Equal(tc.path, strings.Join(lookups, " "))
		})
	}
}

// TestBodiesFail covers lookups that say nothing.
func (s *LookupSuite) TestBodiesFail() {
	for _, tc := range []struct{ operation, body, answer string }{
		{"updateAccount", `{"name":"a","latitude":null}`, `{}`},
		{"updateBill", `{"object_group_id":"7","object_group_title":"rent"}`, `{}`},
		{"updateBill", `{"object_group_id":"7","object_group_title":"rent"}`, `{"data":{"attributes":{}}}`},
	} {
		_, err := fullAPI(answers(tc.answer)).Call(s.T().Context(), port.FireflyRequest{
			OperationID: tc.operation, Args: []string{"7"}, JSON: []byte(tc.body),
		})

		s.Require().ErrorIs(err, port.ErrAnswer)
		s.Require().ErrorIs(err, port.ErrNotSent)
	}
}

func TestLookup(t *testing.T) {
	suite.Run(t, new(LookupSuite))
}
