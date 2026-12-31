//go:build unit

package firefly

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const accountsParam = "accounts[]"

// accountOf returns the answer to getAccount for an account of the type.
func accountOf(kind string) string {
	return `{"data":{"type":"accounts","id":"1","attributes":{"type":"` + kind + `"}}}`
}

type ReportSuite struct {
	suite.Suite
}

// call runs the operation for January 2026 with one value for a parameter. It returns the last part of the path of
// every request. The server answers the first ones with the texts and then with an entry.
func (s *ReportSuite) call(operation, param, value string, texts ...string) ([]string, error) {
	s.T().Helper()
	var got []string
	a := fullAPI(roundTrip(func(r *http.Request) (*http.Response, error) {
		text := accountOf(typeAsset)
		if len(got) < len(texts) {
			text = texts[len(got)]
		}
		got = append(got, strings.TrimPrefix(r.URL.Path, "/base/api/v1/"))

		return answer(http.StatusOK, typeJSON, text), nil
	}))
	result, err := a.Call(s.T().Context(), port.FireflyRequest{OperationID: operation, Query: map[string][]string{
		"start": {"2026-01-01"}, "end": {"2026-01-31"}, param: {value},
	}})
	if err == nil {
		s.Require().NoError(result.Body.Close())
	}

	return got, err
}

func (s *ReportSuite) TestAccepted() {
	for name, tc := range map[string]struct {
		operation, param, value string
		answers                 []string
		want                    []string
	}{
		"a right account": {
			"insightExpenseTotal", accountsParam, "1",
			[]string{accountOf(typeLiabilities)},
			[]string{"accounts/1", "insight/expense/total"},
		},
		"an expense account where it filters": {
			"insightExpenseExpense", accountsParam, "1",
			[]string{accountOf(typeExpense)},
			[]string{"accounts/1", "insight/expense/expense"},
		},
		"a revenue account where it filters": {
			"insightIncomeRevenue", accountsParam, "1",
			[]string{accountOf(typeRevenue)},
			[]string{"accounts/1", "insight/income/revenue"},
		},
		"a list with spaces, an empty entry and a repeated ID": {
			"exportTransactions", "accounts", "1, 2,,1",
			[]string{accountOf(typeAsset), accountOf(typeAsset)},
			[]string{"accounts/1", "accounts/2", "data/export/transactions"},
		},
		"a budget": {
			"insightExpenseBudget", "budgets[]", "7", nil, []string{"budgets/7", "insight/expense/budget"},
		},
		"a tag, by its ID and not by its name": {
			"insightExpenseTag", "tags[]", "07",
			[]string{tagOf("7", "a")},
			[]string{"tags/" + zeros + "07", "insight/expense/tag"},
		},
	} {
		s.Run(name, func() {
			got, err := s.call(tc.operation, tc.param, tc.value, tc.answers...)

			s.Require().NoError(err)
			s.Equal(tc.want, got)
		})
	}
}

func (s *ReportSuite) TestIgnoredType() {
	got, err := s.call("insightExpenseTotal", accountsParam, "4", accountOf(typeExpense))

	s.Equal([]string{"accounts/4"}, got)
	s.Equal("invalid request: query accounts[]: the account 4 has the type expense, "+
		"which Firefly III ignores here; accepted: asset, liabilities", fullText(err))
	s.Require().NotErrorIs(err, port.ErrNotFound)
}

// TestOtherTag covers a tag whose name is the ID with its zeros.
func (s *ReportSuite) TestOtherTag() {
	got, err := s.call("insightExpenseTag", "tags[]", "7", tagOf("9", zeros+"7"))

	s.Len(got, 1)
	s.Require().ErrorIs(err, port.ErrNotFound)
	s.Require().ErrorContains(err, "the ID 7 does not exist")
}

func (s *ReportSuite) TestTooLarge() {
	got, err := s.call("insightExpenseTotal", accountsParam, "2147483647")

	s.Empty(got)
	s.Require().ErrorIs(err, port.ErrNotFound)
	s.Require().ErrorIs(err, port.ErrInvalidRequest)
	s.Require().ErrorContains(err, "the ID 2147483647 does not exist")
}

func (s *ReportSuite) TestFailedLookup() {
	for status, want := range map[int]error{
		http.StatusNotFound: port.ErrInvalidRequest, http.StatusInternalServerError: port.ErrServer,
	} {
		requests := 0
		a := fullAPI(roundTrip(func(*http.Request) (*http.Response, error) {
			requests++

			return answer(status, typeJSON, `{}`), nil
		}))

		_, err := a.Call(s.T().Context(), port.FireflyRequest{OperationID: "insightExpenseBill", Query: map[string][]string{
			"start": {"2026-01-01"}, "end": {"2026-01-31"}, "bills[]": {"7"},
		}})

		s.Require().ErrorIs(err, want)
		s.Equal(status == http.StatusNotFound, errors.Is(err, port.ErrInvalidRequest))
		s.Equal(status != http.StatusNotFound, errors.Is(err, port.ErrNotSent))
		s.Equal(1, requests)
	}
}

func (s *ReportSuite) TestUnusableAnswer() {
	for _, text := range []string{`[]`, `{}`, `{"data":{"attributes":{}}}`} {
		got, err := s.call("insightExpenseTotal", accountsParam, "1", text)

		s.Require().ErrorIs(err, port.ErrAnswer, text)
		s.Require().ErrorIs(err, port.ErrNotSent, text)
		s.Len(got, 1)
	}
}

// TestParameters fails if a report gets a filter by ID that is not looked up.
func (s *ReportSuite) TestParameters() {
	for id, create := range client.Bindings() {
		b := binding(create())
		if b.meta().reportAccounts() == nil {
			continue
		}
		for _, param := range b.Meta.Query {
			looksUp := isQueryID(param.Name) || isQueryIDList(param.Name)
			s.Equal(looksUp, lookupOperation(param.Name) != "", "%s: %s", id, param.Name)
		}
		s.True(slices.ContainsFunc(b.Meta.Query, func(q client.QueryMeta) bool {
			return lookupOperation(q.Name) == getAccount
		}), id)
	}
}

// TestUsage fails if the API description has a new wording for accounts that the server ignores.
func (s *ReportSuite) TestUsage() {
	for id, create := range client.Bindings() {
		b := binding(create())
		if b.meta().reportAccounts() == nil {
			continue
		}
		for _, param := range describe(&b).Params {
			if lookupOperation(param.Name) == getAccount {
				s.Contains(param.Usage, "refused", id)
				s.NotRegexp("ignored|dropped", param.Usage, id)
			}
		}
	}
}

func TestReport(t *testing.T) {
	suite.Run(t, new(ReportSuite))
}
