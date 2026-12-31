//go:build unit

package firefly

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// splits returns the body of an update with a split for each ID, or without one for an empty ID.
func splits(ids ...string) string { return partsWith(keyJournal, ids...) }

// recurring does the same for the transactions of a recurrence.
func recurring(ids ...string) string { return partsWith(ownID, ids...) }

func partsWith(field string, ids ...string) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" {
			parts = append(parts, `{"amount":"1"}`)
		} else {
			parts = append(parts, `{"`+field+`":"`+id+`"}`)
		}
	}

	return `{"transactions":[` + strings.Join(parts, ",") + `]}`
}

type LossSuite struct {
	suite.Suite
}

// lossCase is an update of an entry with the stored attributes.
type lossCase struct {
	stored, body string
	want         port.Loss
}

// check runs Loss of the operation for every case and requires a single request for the entry at path.
func (s *LossSuite) check(operation, path string, cases map[string]lossCase) {
	s.T().Helper()
	for name, tc := range cases {
		s.Run(name, func() {
			var got []string
			a := fullAPI(roundTrip(func(r *http.Request) (*http.Response, error) {
				got = append(got, r.Method+" "+r.URL.Path)

				return answer(http.StatusOK, typeJSON, `{"data":{"attributes":`+tc.stored+`}}`), nil
			}))

			loss, err := a.Loss(s.T().Context(), port.FireflyRequest{
				OperationID: operation, Args: []string{path[strings.Index(path, "/")+1:]}, JSON: []byte(tc.body),
			})

			s.Require().NoError(err)
			s.Equal([]string{"GET /base/api/v1/" + path}, got)
			s.Equal(tc.want, loss)
		})
	}
}

func (s *LossSuite) TestSplits() {
	one, two := splits("3"), splits("3", "4")
	lost := func(onlyIDs bool, ids ...string) port.Loss {
		return port.Loss{Kind: port.LossSplit, IDs: ids, OnlyIDs: onlyIDs}
	}

	s.check(port.OperationUpdateTransaction, "transactions/7", map[string]lossCase{
		"every split":                 {two, two, port.Loss{}},
		"every split, zeros in front": {two, splits("003", "4"), port.Loss{}},
		"every split and a new one":   {two, splits("3", "4", ""), port.Loss{}},
		"a new one with zeros":        {one, splits("3", "00"), port.Loss{}},
		"one of two":                  {two, one, lost(true, "4")},
		"the same one twice":          {two, splits("4", "4"), lost(true, "3")},
		"none of two":                 {two, splits(""), lost(false, "3", "4")},
		"none of two, null": {
			two, `{"transactions":[null,{"transaction_journal_id":null}]}`, lost(false, "3", "4"),
		},
		"the only one without ID":     {one, splits(""), port.Loss{}},
		"the only one with the ID 0":  {one, splits("0"), port.Loss{}},
		"two without ID for the only": {one, `{"transactions":[{"amount":"1"},{"amount":"2"}]}`, lost(false, "3")},
	})
}

func (s *LossSuite) TestRecurring() {
	two, three := recurring("3", "4"), recurring("3", "4", "5")
	lost := func(onlyIDs bool, ids ...string) port.Loss {
		return port.Loss{Kind: port.LossRecurring, IDs: ids, OnlyIDs: onlyIDs}
	}

	s.check("updateRecurrence", "recurrences/7", map[string]lossCase{
		"every transaction":            {two, two, port.Loss{}},
		"every one and a new one":      {two, recurring("3", "4", ""), port.Loss{}},
		"every one and the ID 0":       {two, recurring("03", "4", "0"), port.Loss{}},
		"one left on each side":        {two, recurring("3", ""), port.Loss{}},
		"the only one without ID":      {recurring("3"), recurring(""), port.Loss{}},
		"one of two with a change":     {two, `{"transactions":[{"id":"3","amount":"1"}]}`, lost(false, "4")},
		"one ID of two":                {two, recurring("3"), lost(true, "4")},
		"one ID of three and the ID 0": {three, recurring("3", "00"), lost(false, "4", "5")},
		"the ID 0 for one of two":      {two, `{"transactions":[{"id":"3"},{"id":"0","amount":"1"}]}`, lost(false, "4")},
		"no ID and the ID 0":           {two, recurring("3", "", "0"), lost(false, "4")},
		"no ID for two":                {two, recurring(""), lost(false, "3", "4")},
		"one ID and one without":       {three, recurring("3", ""), lost(false, "4", "5")},
	})
}

// TestForeignID covers an ID that the entry does not have, also if there is only one on each side.
func (s *LossSuite) TestForeignID() {
	const update = port.OperationUpdateTransaction
	for _, tc := range []struct{ operation, stored, body, want string }{
		{update, splits("3", "4"), splits("3", "5"), "transactions[1]: the ID 5 is not in this transaction"},
		{update, splits("3"), splits("5"), "transactions[0]: the ID 5 is not in this transaction"},
		{"updateRecurrence", recurring("3", "4"), recurring("9"), "transactions[0]: the ID 9 is not in this recurrence"},
	} {
		a := fullAPI(answers(`{"data":{"attributes":` + tc.stored + `}}`))

		loss, err := a.Loss(s.T().Context(), port.FireflyRequest{
			OperationID: tc.operation, Args: []string{"7"}, JSON: []byte(tc.body),
		})

		s.Empty(loss)
		s.Require().EqualError(err, "invalid request: "+tc.want)
	}
}

func (s *LossSuite) TestAttributes() {
	const nobody = `{"email":"a@example.com","role":null,"blocked":false}`
	s.check("updateUser", "users/7", map[string]lossCase{
		"a user with a role":    {`{"role":"demo"}`, nobody, port.Loss{Kind: port.LossRole}},
		"a user without a role": {`{"role":null}`, nobody, port.Loss{}},
	})
	lostLocation := port.Loss{Kind: port.LossLocation}
	s.check("updateTag", "tags/food", map[string]lossCase{
		"a tag with a location":    {`{"latitude":1.5}`, `{"tag":"a"}`, lostLocation},
		"a tag without a location": {`{"latitude":null}`, `{"tag":"a"}`, port.Loss{}},
	})
}

// TestNoRequest covers the requests that cannot lose anything, and those that are invalid.
func (s *LossSuite) TestNoRequest() {
	a := fullAPI(roundTrip(func(*http.Request) (*http.Response, error) { return nil, io.ErrUnexpectedEOF }))
	for _, tc := range []struct{ operation, body string }{
		{port.OperationUpdateTransaction, `{"group_title":"a"}`},
		{port.OperationUpdateTransaction, `{"transactions":[]}`},
		{port.OperationUpdateTransaction, `{"transactions":null}`},
		{"updateRecurrence", `{"title":"a"}`},
		{"updateUser", `{"role":"demo","blocked":false}`},
		{"updateTag", `{"latitude":null}`},
		{"updateTag", `{"latitude":1,"longitude":2,"zoom_level":3}`},
		{"updateBudget", `{"name":"a"}`},
	} {
		loss, err := a.Loss(s.T().Context(), port.FireflyRequest{
			OperationID: tc.operation, Args: []string{"7"}, JSON: []byte(tc.body),
		})

		s.Require().NoError(err, "%s %s", tc.operation, tc.body)
		s.Empty(loss)
	}

	_, err := a.Loss(s.T().Context(), port.FireflyRequest{
		OperationID: "updateTag", Args: []string{"7"}, JSON: []byte(`{"x":1}`),
	})
	s.Require().ErrorIs(err, port.ErrInvalidRequest)
}

// TestFailedLookup covers a lookup that says nothing. The update answers itself for an entry that does not exist.
func (s *LossSuite) TestFailedLookup() {
	for name, tc := range map[string]struct {
		status int
		text   string
		want   error
	}{
		"no such entry":       {http.StatusNotFound, `{}`, nil},
		"an error":            {http.StatusInternalServerError, `{}`, port.ErrServer},
		"no JSON":             {http.StatusOK, `[]`, port.ErrAnswer},
		"no attributes":       {http.StatusOK, `{"data":{}}`, port.ErrAnswer},
		"no splits":           {http.StatusOK, `{"data":{"attributes":{"transactions":[]}}}`, port.ErrAnswer},
		"a split without ID":  {http.StatusOK, `{"data":{"attributes":{"transactions":[{}]}}}`, port.ErrAnswer},
		"splits of no a list": {http.StatusOK, `{"data":{"attributes":{"transactions":1}}}`, port.ErrAnswer},
	} {
		s.Run(name, func() {
			a := fullAPI(roundTrip(func(*http.Request) (*http.Response, error) {
				return answer(tc.status, typeJSON, tc.text), nil
			}))

			loss, err := a.Loss(s.T().Context(), port.FireflyRequest{
				OperationID: port.OperationUpdateTransaction, Args: []string{"7"}, JSON: []byte(`{"transactions":[{}]}`),
			})

			s.Empty(loss)
			if tc.want == nil {
				s.Require().NoError(err)

				return
			}
			s.Require().ErrorIs(err, tc.want)
			s.Require().ErrorIs(err, port.ErrNotSent)
		})
	}
}

func TestLoss(t *testing.T) {
	suite.Run(t, new(LossSuite))
}
