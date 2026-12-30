//go:build unit

package client_test

import (
	"net/http"
	"net/url"
	"reflect"
	"slices"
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
// The two actions that give primaryCurrency a 200 response instead of 204, the one for the summary of deleteUser, and
// those that require body fields, are checked in operations_test.go: they leave no trace in the models and the client.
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
		"limit *int32", "page *int32", "start *client.Date", "end *client.Date", "types *client.TransactionTypeFilter",
	}
	tests := map[string]struct {
		params reflect.Type
		want   []string
	}{
		"summary reads code": {
			reflect.TypeFor[client.GetBasicSummaryParams](),
			[]string{"start client.Date", "end client.Date", "code *string"},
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
				"start client.Date", "end client.Date", "period *client.GetChartAccountOverviewParamsPeriod",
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
			[]string{"start client.Date", "end client.Date", "limit *int32", "page *int32"},
		},
		"limits of a budget are paginated": {
			reflect.TypeFor[client.ListBudgetLimitByBudgetParams](),
			[]string{"start *client.Date", "end *client.Date", "limit *int32", "page *int32"},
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
		"an exchange rate is not paginated": {
			reflect.TypeFor[client.ListSpecificCurrencyExchangeRateParams](), nil,
		},
		"an exchange rate on a date is not paginated": {
			reflect.TypeFor[client.ListSpecificCurrencyExchangeRateOnDateParams](), nil,
		},
		"exchange rates of a pair stay paginated": {
			reflect.TypeFor[client.ListSpecificCurrencyExchangeRatesParams](), []string{"limit *int32", "page *int32"},
		},
		"a tag is not paginated": {
			reflect.TypeFor[client.GetTagParams](), nil,
		},
		"account search is not paginated": {
			reflect.TypeFor[client.SearchAccountsParams](),
			[]string{"query string", "type *client.AccountTypeFilter", "field client.AccountSearchFieldFilter"},
		},
		"rule group test has no limits": {
			reflect.TypeFor[client.TestRuleGroupParams](),
			[]string{"start *client.Date", "end *client.Date", "accounts[] *[]int64"},
		},
	}
	for name, tt := range tests {
		s.Run(name, func() {
			s.Equal(tt.want, queryParameters(tt.params))
		})
	}
}

// TestDates checks that every date is a [client.Date], those of the spec and those that the overlay adds: only then is
// a day that does not exist refused.
func (s *OverlaySuite) TestDates() {
	dates := []string{"start", "end", "date"}
	args, params := 0, 0
	for id, create := range client.Bindings() {
		binding := create()
		for i, arg := range binding.Meta.Args {
			if slices.Contains(dates, arg.Name) {
				s.IsType(new(client.Date), binding.Path[i], id)
				args++
			}
		}
		if binding.Params == nil {
			continue
		}
		for _, parameter := range queryParameters(reflect.TypeOf(binding.Params).Elem()) {
			if name, kind, _ := strings.Cut(parameter, " "); slices.Contains(dates, name) {
				s.Equal("client.Date", strings.TrimPrefix(kind, "*"), "%s %s", id, name)
				params++
			}
		}
	}

	s.Equal(4, args, "path arguments")
	s.NotZero(params)
}

// TestBodyDates checks the same for the bodies, by the names that dates have in the spec. The moment of a recurrence is
// one for yearly repetitions.
func (s *OverlaySuite) TestBodyDates() {
	found := map[string]bool{}
	var walk func(id string, t reflect.Type)
	walk = func(id string, t reflect.Type) {
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice:
			walk(id, t.Elem())
		case reflect.Struct:
			for field := range t.Fields() {
				name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
				if name == "start" || name == "end" || name == "moment" || strings.HasSuffix(name, "date") {
					s.Equal("client.Date", strings.TrimPrefix(field.Type.String(), "*"), "%s %s", id, name)
					found[id] = true
				}
				walk(id, field.Type)
			}
		default: // no fields
		}
	}
	for id, create := range client.Bindings() {
		if body := create().Body; body != nil {
			walk(id, reflect.TypeOf(body))
		}
	}

	s.True(found["storeTransaction"])
	s.True(found["updateTransaction"])
	s.True(found["storeRecurrence"])
	s.True(found["updateRecurrence"])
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
		"new currency becomes primary with default": {
			reflect.TypeFor[client.CurrencyStore](), "default", reflect.TypeFor[*client.CurrencyStoreDefault](),
		},
		"changed currency becomes primary with default": {
			reflect.TypeFor[client.CurrencyUpdate](), "default", reflect.TypeFor[*client.CurrencyUpdateDefault](),
		},
		"piggy bank account id": {
			reflect.TypeFor[client.PiggyBankAccountStore](), "account_id", reflect.TypeFor[*string](),
		},
		"piggy bank currency id": {
			reflect.TypeFor[client.PiggyBankStore](), "transaction_currency_id", reflect.TypeFor[*string](),
		},
		"currency id of a changed piggy bank": {
			reflect.TypeFor[client.PiggyBankUpdate](), "transaction_currency_id", reflect.TypeFor[*string](),
		},
		"account liability direction": {
			reflect.TypeFor[client.AccountUpdate](), "liability_direction",
			reflect.TypeFor[*client.LiabilityDirectionProperty](),
		},
		"object group id of a new account": {
			reflect.TypeFor[client.AccountStore](), "object_group_id", reflect.TypeFor[*string](),
		},
		"object group title of a new account": {
			reflect.TypeFor[client.AccountStore](), "object_group_title", reflect.TypeFor[*string](),
		},
		"object group id of a changed account": {
			reflect.TypeFor[client.AccountUpdate](), "object_group_id", reflect.TypeFor[*string](),
		},
		"object group title of a changed account": {
			reflect.TypeFor[client.AccountUpdate](), "object_group_title", reflect.TypeFor[*string](),
		},
		"order of a changed bill": {
			reflect.TypeFor[client.BillUpdate](), "order", reflect.TypeFor[*int32](),
		},
		"type of the object that gets an attachment": {
			reflect.TypeFor[client.AttachmentUpdate](), "attachable_type", reflect.TypeFor[*client.AttachableType](),
		},
		"id of the object that gets an attachment": {
			reflect.TypeFor[client.AttachmentUpdate](), "attachable_id", reflect.TypeFor[*string](),
		},
		"latitude of a new split": {
			reflect.TypeFor[client.TransactionSplitStore](), "latitude", reflect.TypeFor[*float64](),
		},
		"longitude of a new split": {
			reflect.TypeFor[client.TransactionSplitStore](), "longitude", reflect.TypeFor[*float64](),
		},
		"zoom level of a new split": {
			reflect.TypeFor[client.TransactionSplitStore](), "zoom_level", reflect.TypeFor[*int32](),
		},
		"latitude of a changed split": {
			reflect.TypeFor[client.TransactionSplitUpdate](), "latitude", reflect.TypeFor[*float64](),
		},
		"longitude of a changed split": {
			reflect.TypeFor[client.TransactionSplitUpdate](), "longitude", reflect.TypeFor[*float64](),
		},
		"zoom level of a changed split": {
			reflect.TypeFor[client.TransactionSplitUpdate](), "zoom_level", reflect.TypeFor[*int32](),
		},
		"transaction store in a batch": {
			reflect.TypeFor[client.TransactionStore](), "batch_submission", reflect.TypeFor[*bool](),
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

// TestRemovedProperties checks that the fields without effect are gone, so that the strict body check refuses them.
func (s *OverlaySuite) TestRemovedProperties() {
	tests := map[string]struct {
		schema     reflect.Type
		properties []string
	}{
		"new currency":     {reflect.TypeFor[client.CurrencyStore](), []string{"primary"}},
		"changed currency": {reflect.TypeFor[client.CurrencyUpdate](), []string{"primary"}},
		"new piggy bank": {
			reflect.TypeFor[client.PiggyBankStore](),
			[]string{"transaction_currency_code", "active", "current_amount"},
		},
		"changed piggy bank": {
			reflect.TypeFor[client.PiggyBankUpdate](), []string{"currency_id", "currency_code", "active"},
		},
		"new budget":       {reflect.TypeFor[client.BudgetStore](), []string{"order", "fire_webhooks"}},
		"changed budget":   {reflect.TypeFor[client.BudgetUpdate](), []string{"order", "fire_webhooks"}},
		"new budget limit": {reflect.TypeFor[client.BudgetLimitStore](), []string{"budget_id", "period"}},
		"changed budget limit": {
			reflect.TypeFor[client.BudgetLimitUpdate](),
			[]string{
				"budget_id", "created_at", "updated_at", "period", "spent", "pc_amount",
				"object_has_currency_setting", "currency_name", "currency_symbol",
				"currency_decimal_places", "primary_currency_id", "primary_currency_code",
				"primary_currency_name", "primary_currency_symbol", "primary_currency_decimal_places",
			},
		},
		"changed exchange rate":           {reflect.TypeFor[client.CurrencyExchangeRateUpdate](), []string{"from", "to"}},
		"trigger of a new rule":           {reflect.TypeFor[client.RuleTriggerStore](), []string{"order"}},
		"trigger of a changed rule":       {reflect.TypeFor[client.RuleTriggerUpdate](), []string{"order"}},
		"action of a new rule":            {reflect.TypeFor[client.RuleActionStore](), []string{"order"}},
		"action of a changed rule":        {reflect.TypeFor[client.RuleActionUpdate](), []string{"order"}},
		"link type":                       {reflect.TypeFor[client.LinkType](), []string{"editable"}},
		"user":                            {reflect.TypeFor[client.User](), []string{"created_at", "updated_at"}},
		"preference":                      {reflect.TypeFor[client.Preference](), []string{"created_at", "updated_at"}},
		"account of a new piggy bank":     {reflect.TypeFor[client.PiggyBankAccountStore](), []string{"id", "name"}},
		"account of a changed piggy bank": {reflect.TypeFor[client.PiggyBankAccountUpdate](), []string{"name"}},
		"changed webhook":                 {reflect.TypeFor[client.WebhookUpdate](), []string{"secret"}},
		"changed split": {
			reflect.TypeFor[client.TransactionSplitUpdate](),
			[]string{
				"currency_name", "currency_symbol", "currency_decimal_places", "foreign_currency_symbol",
				"foreign_currency_decimal_places",
			},
		},
		"changed transaction": {reflect.TypeFor[client.TransactionUpdate](), []string{"batch_submission"}},
	}
	for name, tt := range tests {
		for _, removed := range tt.properties {
			s.Run(name+" has no "+removed, func() {
				s.Nil(property(tt.schema, removed))
			})
		}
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
		"getChartAccountExpense": {
			func() (*http.Request, error) {
				return client.NewGetChartAccountExpenseRequest(server, &client.GetChartAccountExpenseParams{
					Start: "2026-01-01", End: "2026-01-31",
				})
			},
			"/api/v1/chart/account/expense",
			url.Values{"start": {"2026-01-01"}, "end": {"2026-01-31"}},
		},
		"getChartAccountRevenue": {
			func() (*http.Request, error) {
				return client.NewGetChartAccountRevenueRequest(server, &client.GetChartAccountRevenueParams{
					Start: "2026-01-01", End: "2026-01-31",
				})
			},
			"/api/v1/chart/account/revenue",
			url.Values{"start": {"2026-01-01"}, "end": {"2026-01-31"}},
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
