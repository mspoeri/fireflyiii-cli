//go:build unit

package firefly

import (
	"errors"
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

func TestLookup(t *testing.T) {
	suite.Run(t, new(LookupSuite))
}
