//go:build unit

package client_test

import (
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
)

// The request builders resolve against the server URL, so it needs the trailing slash; NewClient adds it itself.
const server = "http://firefly.test/api/"

// OverlaySuite checks the effect of every action of api/firefly-iii/overlay.yaml in the generated code. The strict
// mode of oapi-codegen only guarantees that a target selects something, not that it selects the right node.
//
// The two actions that give primaryCurrency a 200 response instead of 204, and the one that requires body fields, are
// checked in operations_test.go: they leave no trace in the models and the client.
type OverlaySuite struct {
	suite.Suite
}

// queryParameters returns the query parameters of a Params struct as "<name> <Go type>", in the order of the spec.
func queryParameters(params reflect.Type) []string {
	var parameters []string

	for field := range params.Fields() {
		if tag, ok := field.Tag.Lookup("form"); ok {
			name, _, _ := strings.Cut(tag, ",")
			parameters = append(parameters, name+" "+field.Type.String())
		}
	}

	return parameters
}

// property returns the Go type of the field with the given JSON name, or nil if there is none.
func property(schema reflect.Type, name string) reflect.Type {
	for field := range schema.Fields() {
		if tag, _, _ := strings.Cut(field.Tag.Get("json"), ","); tag == name {
			return field.Type
		}
	}

	return nil
}

func (s *OverlaySuite) TestQueryParameters() {
	transactions := []string{
		"limit *int32", "page *int32", "start *string", "end *string", "types *client.TransactionTypeFilter",
	}
	tests := map[string]struct {
		params reflect.Type
		want   []string
	}{
		"summary reads code": {
			reflect.TypeFor[client.GetBasicSummaryParams](),
			[]string{"start string", "end string", "code *string"},
		},
		"account transactions read types": {
			reflect.TypeFor[client.ListTransactionByAccountParams](), transactions,
		},
		"bill transactions read types": {
			reflect.TypeFor[client.ListTransactionByBillParams](), transactions,
		},
		"subscription transactions read types": {
			reflect.TypeFor[client.ListTransactionBySubscriptionParams](), transactions,
		},
		"account chart filters by accounts": {
			reflect.TypeFor[client.GetChartAccountOverviewParams](),
			[]string{
				"start string", "end string", "period *client.GetChartAccountOverviewParamsPeriod",
				"preselected *client.GetChartAccountOverviewParamsPreselected", "accounts[] *[]int64",
			},
		},
		"destroy takes a boolean unused": {
			reflect.TypeFor[client.DestroyDataParams](),
			[]string{"objects client.DataDestroyObject", "unused *bool"},
		},
		"finish batch takes apply_rules": {
			reflect.TypeFor[client.FinishBatchParams](), []string{"apply_rules *bool"},
		},
		"budget limits are paginated": {
			reflect.TypeFor[client.ListBudgetLimitParams](),
			[]string{"start string", "end string", "limit *int32", "page *int32"},
		},
		"limits of a budget are paginated": {
			reflect.TypeFor[client.ListBudgetLimitByBudgetParams](),
			[]string{"start *string", "end *string", "limit *int32", "page *int32"},
		},
		"rules of a bill are paginated": {
			reflect.TypeFor[client.ListRuleByBillParams](), []string{"limit *int32", "page *int32"},
		},
		"rules of a subscription are paginated": {
			reflect.TypeFor[client.ListRuleBySubscriptionParams](), []string{"limit *int32", "page *int32"},
		},
		"webhook messages are paginated": {
			reflect.TypeFor[client.GetWebhookMessagesParams](), []string{"limit *int32", "page *int32"},
		},
	}
	for name, tt := range tests {
		s.Run(name, func() {
			s.Equal(tt.want, queryParameters(tt.params))
		})
	}
}

func (s *OverlaySuite) TestBodyProperties() {
	tests := map[string]struct {
		schema   reflect.Type
		property string
		want     reflect.Type
	}{
		"budget limit currency is an integer": {
			reflect.TypeFor[client.BudgetLimitStore](), "currency_id", reflect.TypeFor[*int](),
		},
		"piggy bank account id": {
			reflect.TypeFor[client.PiggyBankAccountStore](), "account_id", reflect.TypeFor[*string](),
		},
		"piggy bank currency id": {
			reflect.TypeFor[client.PiggyBankStore](), "transaction_currency_id", reflect.TypeFor[*string](),
		},
		"piggy bank currency code": {
			reflect.TypeFor[client.PiggyBankStore](), "transaction_currency_code", reflect.TypeFor[*string](),
		},
		"account liability direction": {
			reflect.TypeFor[client.AccountUpdate](), "liability_direction",
			reflect.TypeFor[*client.LiabilityDirectionProperty](),
		},
		"transaction store in a batch": {
			reflect.TypeFor[client.TransactionStore](), "batch_submission", reflect.TypeFor[*bool](),
		},
		"transaction update in a batch": {
			reflect.TypeFor[client.TransactionUpdate](), "batch_submission", reflect.TypeFor[*bool](),
		},
		"negated rule trigger in an update": {
			reflect.TypeFor[client.RuleTriggerUpdate](), "prohibited", reflect.TypeFor[*bool](),
		},
	}
	for name, tt := range tests {
		s.Run(name, func() {
			s.Equal(tt.want, property(tt.schema, tt.property))
		})
	}
}

func (s *OverlaySuite) TestPreselectedValues() {
	for _, value := range []string{"all", "assets", "liabilities"} {
		s.True(client.GetChartAccountOverviewParamsPreselected(value).Valid(), value)
		s.True(client.GetChartBalanceParamsPreselected(value).Valid(), value)
	}

	s.False(client.GetChartAccountOverviewParamsPreselected("empty").Valid())
	s.False(client.GetChartBalanceParamsPreselected("empty").Valid())
}

func (s *OverlaySuite) TestAttachableTypes() {
	types := []string{
		"Account", "Bill", "Budget", "Category", "PiggyBank", "Recurrence", "Tag", "Transaction", "TransactionJournal",
	}
	for _, value := range types {
		s.True(client.AttachableType(value).Valid(), value)
	}

	s.False(client.AttachableType("Webhook").Valid())
}

func (s *OverlaySuite) TestAddedOperations() {
	accounts := []int64{1, 2}
	bills := []int64{3, 4}
	tests := map[string]struct {
		request func() (*http.Request, error)
		path    string
		query   url.Values
	}{
		"insightExpenseSubscription": {
			func() (*http.Request, error) {
				return client.NewInsightExpenseSubscriptionRequest(server, &client.InsightExpenseSubscriptionParams{
					Start: "2026-01-01", End: "2026-01-31", Bills: &bills, Accounts: &accounts,
				})
			},
			"/api/v1/insight/expense/subscription",
			url.Values{
				"start": {"2026-01-01"}, "end": {"2026-01-31"}, "bills[]": {"3", "4"}, "accounts[]": {"1", "2"},
			},
		},
		"insightExpenseNoSubscription": {
			func() (*http.Request, error) {
				return client.NewInsightExpenseNoSubscriptionRequest(server, &client.InsightExpenseNoSubscriptionParams{
					Start: "2026-01-01", End: "2026-01-31", Accounts: &accounts,
				})
			},
			"/api/v1/insight/expense/no-subscription",
			url.Values{"start": {"2026-01-01"}, "end": {"2026-01-31"}, "accounts[]": {"1", "2"}},
		},
		"testNotification": {
			func() (*http.Request, error) {
				return client.NewTestNotificationRequest(server, "email", &client.TestNotificationParams{})
			},
			"/api/v1/notifications/test/email",
			url.Values{},
		},
		"getPreferenceList": {
			func() (*http.Request, error) {
				return client.NewGetPreferenceListRequest(server, "language,locale", &client.GetPreferenceListParams{})
			},
			"/api/v1/preferences-list/language,locale",
			url.Values{},
		},
	}
	for name, tt := range tests {
		s.Run(name, func() {
			request, err := tt.request()
			s.Require().NoError(err)
			s.Equal(http.MethodGet, request.Method)
			s.Equal(tt.path, request.URL.Path)
			s.Equal(tt.query, request.URL.Query())
		})
	}
}

func TestOverlay(t *testing.T) {
	suite.Run(t, new(OverlaySuite))
}
