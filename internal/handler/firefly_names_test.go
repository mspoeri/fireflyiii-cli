//go:build unit

package handler_test

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

type NamesSuite struct {
	suite.Suite
}

func (s *NamesSuite) verb(operationID, group string) string {
	s.T().Helper()
	specs := handler.FireflySpecs([]port.FireflyOperation{{ID: operationID, Resource: group}})
	s.Require().Len(specs, 1)
	s.Equal(group, specs[0].Group)
	s.Equal(operationID, specs[0].OperationID)

	return specs[0].Verb
}

func (s *NamesSuite) TestRules() {
	for name, in := range map[string]struct{ id, group, want string }{
		"singular noun is dropped":         {"getAccount", "accounts", "get"},
		"by goes with the noun":            {"listTransactionByAccount", "accounts", "list-transaction"},
		"another by stays":                 {"listByDate", "accounts", "list-by-date"},
		"singular of ies":                  {"getCurrency", "currencies", "get"},
		"singular of xes":                  {"getBox", "boxes", "get"},
		"singular of ches":                 {"getBatch", "batches", "get"},
		"singular of shes":                 {"getWish", "wishes", "get"},
		"ss is singular":                   {"finishProcess", "process", "finish"},
		"plural of y":                      {"listCategories", "categories", "list"},
		"plural of s":                      {"listProcess", "process", "list"},
		"noun of several words":            {"getPiggyBank", "piggy-banks", "get"},
		"plural noun of several words":     {"listPiggyBanks", "piggy-banks", "list"},
		"a part of the noun stays":         {"listPiggy", "piggy-banks", "list-piggy"},
		"noun after without stays":         {"listTransactionWithoutBudget", "budgets", "list-transaction-without-budget"},
		"noun twice":                       {"triggerRecurrenceRecurrence", "recurrences", "trigger"},
		"noun in front":                    {"insightExpenseAsset", "insight", "expense-asset"},
		"capitals are one word, alias ac":  {"getAccountsAC", "autocomplete", "get-accounts"},
		"capitals before a word":           {"getACAccounts", "autocomplete", "get-accounts"},
		"alias of exchange rates":          {"storeCurrencyExchangeRate", "exchange-rates", "store"},
		"plural alias of exchange rates":   {"storeCurrencyExchangeRatesByDate", "exchange-rates", "store-by-date"},
		"alias of transaction journals":    {"listLinksByJournal", "transaction-journals", "list-links"},
		"alias of rule groups":             {"testRuleGroup", "rule-groups", "test"},
		"short alias of rule groups":       {"fireGroup", "rule-groups", "fire"},
		"nothing left keeps the operation": {"account", "accounts", "account"},
	} {
		s.Run(name, func() {
			s.Equal(in.want, s.verb(in.id, in.group))
		})
	}
}

func (s *NamesSuite) TestOverrides() {
	const rates = "exchange-rates"
	tests := map[string]struct{ group, want string }{
		"listSpecificCurrencyExchangeRate":         {rates, "get"},
		"deleteSpecificCurrencyExchangeRate":       {rates, "delete"},
		"listSpecificCurrencyExchangeRates":        {rates, "list-pair"},
		"deleteSpecificCurrencyExchangeRates":      {rates, "delete-pair"},
		"listSpecificCurrencyExchangeRateOnDate":   {rates, "get-on-date"},
		"deleteSpecificCurrencyExchangeRateOnDate": {rates, "delete-on-date"},
		"updateCurrencyExchangeRateByDate":         {rates, "update-on-date"},
		"listTransactionByBudgetLimit":             {"budgets", "list-limit-transaction"},
		"insightTransfers":                         {"insight", "transfer-asset"},
		"primaryCurrency":                          {"currencies", "set-primary"},
	}
	s.Len(handler.FireflyVerbOverrides(), len(tests))
	for id, in := range tests {
		s.Run(id, func() {
			s.Equal(in.want, s.verb(id, in.group))
		})
	}
}

func (s *NamesSuite) TestSpecs() {
	s.Run("sorted by group and verb", func() {
		specs := handler.FireflySpecs([]port.FireflyOperation{
			{ID: "listTag", Resource: "tags"}, {ID: "getTag", Resource: "tags"}, {ID: "getAccount", Resource: "accounts"},
		})

		names := make([]string, 0, len(specs))
		for i := range specs {
			names = append(names, specs[i].Group+" "+specs[i].Verb)
		}
		s.Equal([]string{"accounts get", "tags get", "tags list"}, names)
	})

	s.Run("carries the description of the operation", func() {
		specs := handler.FireflySpecs([]port.FireflyOperation{{
			ID: "updateAccount", Resource: "accounts", Summary: "Update.",
			Args: []port.FireflyArg{{Name: "id", Usage: "The ID.", Mask: "[id]", Example: "1"}},
			Params: []port.FireflyParam{
				{Name: "accounts[]", Kind: port.ValueInteger, List: true, Usage: "Some.", Example: "7"},
				{Name: "apply_rules", Kind: port.ValueBoolean},
				{Name: "rate", Kind: port.ValueNumber, Required: true},
				{Name: "type", Kind: port.ValueString, Enum: []string{"a", "b"}},
			},
			Body: port.BodyJSON, BodyRequired: []string{"role"},
			BodyFields: []port.FireflyField{
				{Name: "name", Kind: port.ValueString}, {Name: "role", Kind: port.ValueString, Required: true},
			},
			BodyExample: `{"name":"x"}`,
			Results:     []port.ResultKind{port.ResultJSON, port.ResultBinary, port.ResultEmpty},
		}, {ID: "uploadAccount", Resource: "accounts", Body: port.BodyBinary}, {
			ID: "downloadAccount", Resource: "accounts", Results: []port.ResultKind{port.ResultBinary},
		}})

		s.Equal(cli.OperationSpec{
			Group: "accounts", Verb: "update", OperationID: "updateAccount", Summary: "Update.",
			Args: []cli.ArgSpec{{Name: "id", Usage: "The ID.", Mask: "[id]"}},
			Params: []cli.ParamSpec{
				{Flag: "accounts", Name: "accounts[]", Kind: cli.ParamList, Type: "integer", Usage: "Some."},
				{Flag: "apply-rules", Name: "apply_rules", Kind: cli.ParamBool, Type: "boolean"},
				{Flag: "rate", Name: "rate", Type: "number", Required: true},
				{Flag: "type", Name: "type", Type: "string", Enum: []string{"a", "b"}},
			},
			Body: cli.BodyJSON, BodyFields: []string{"name", "role"}, BodyRequired: []string{"role"},
			BodyShape:    `{"name":"string","role":"string, required"}`,
			BatchExample: `{"path":{"id":"1"},"query":{"accounts[]":[7]},"body":{"name":"x"}}`,
		}, specs[1])
		s.True(specs[0].BytesOnly, "a download")
		s.Empty(specs[0].BatchExample, "a download")
		s.Equal(cli.BodyBinary, specs[2].Body)
		s.Empty(specs[2].BatchExample, "an upload")
	})
}

func (s *NamesSuite) TestBatchExample() {
	kind := port.FireflyParam{Name: "kind", Enum: []string{"tags"}, Example: "tags"}
	for want, operation := range map[string]*port.FireflyOperation{
		`{}`: {ID: "purgeData"},
		`{"path":{"to":"b<c","from":"a"}}`: {
			ID: "getRate", Args: []port.FireflyArg{{Name: "to", Example: "b<c"}, {Name: "from", Example: "a"}},
		},
		`{"query":{"start":"a","active":false,"types":["all"]}}`: {ID: "listTag", Params: []port.FireflyParam{
			{Name: "start", Example: "a"},
			{Name: "left_out"},
			{Name: "active", Kind: port.ValueBoolean, Example: "false"},
			{Name: "types", List: true, Example: "all"},
		}},
		`{"query":{"kind":"tags"}}`: {ID: "fireRule", Changes: true, Params: []port.FireflyParam{kind}},
		`{"query":{"ids[]":["<ids[]>"]}}`: {ID: "fireRule", Changes: true, Params: []port.FireflyParam{
			{Name: "ids[]", Kind: port.ValueInteger, List: true, Example: "<ids[]>"},
		}},
		`{"query":{"kind":"<kind>"}}`: {ID: "destroyData", Changes: true, Params: []port.FireflyParam{kind}},
	} {
		operation.Resource = "data"
		specs := handler.FireflySpecs([]port.FireflyOperation{*operation})

		s.Equal(want, specs[0].BatchExample)
	}
}

func TestNames(t *testing.T) {
	suite.Run(t, new(NamesSuite))
}
