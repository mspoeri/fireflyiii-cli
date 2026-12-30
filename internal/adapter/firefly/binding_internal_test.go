//go:build unit

package firefly

import (
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

type BindingSuite struct {
	suite.Suite
}

func (s *BindingSuite) sample(id string) *binding {
	s.T().Helper()
	create, ok := client.Bindings()[id]
	s.Require().True(ok, id)
	b := binding(create())
	for i, param := range b.Meta.Query { // shorter errors
		b.Meta.Query[i].Enum = param.Enum[:min(3, len(param.Enum))]
	}

	return &b
}

func (s *BindingSuite) TestPath() {
	s.Run("rejects values that would address another resource", func() {
		for _, value := range []string{"", ".", ".."} {
			b := binding(client.Bindings()["deleteTag"]())
			err := b.bindPath([]string{value})

			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Equal(`invalid request: path tag: invalid value "`+value+`"`, fullText(err))
		}
	})

	s.Run("takes any other text literally", func() {
		for _, value := range []string{"-x", "a%2Fb", "a,b", "50%", "?x=1#y", "2 weeks"} {
			b := binding(client.Bindings()["deleteTag"]())

			s.Require().NoError(b.bindPath([]string{value}))
			got, ok := b.Path[0].(*string)
			s.Require().True(ok)
			s.Equal(value, *got)
		}
	})
}

// TestPeriod goes through every operation with a period, so that none has other names or a date with a time.
func (s *BindingSuite) TestPeriod() {
	both := 0
	for id, create := range client.Bindings() {
		has := func(name string) bool {
			return slices.ContainsFunc(create().Meta.Query, func(p client.QueryMeta) bool { return p.Name == name })
		}
		if !has("start") || !has("end") {
			continue
		}
		both++
		bind := func(start, end string) error {
			query := map[string][]string{"start": {start}, "end": {end}}
			for _, param := range create().Meta.Query {
				if param.Required && query[param.Name] == nil {
					query[param.Name] = []string{param.Enum[0]}
				}
			}
			b := binding(create())

			return b.bindQuery(query)
		}

		s.Require().NoError(bind("2026-01-31", "2026-02-01"), id)
		s.Require().NoError(bind("2026-01-31", "2026-01-31"), id)
		err := bind("2026-02-01", "2026-01-31")
		s.Require().ErrorIs(err, port.ErrInvalidRequest, id)
		s.Equal("invalid request: query start: 2026-02-01 is later than the end 2026-01-31", fullText(err), id)
	}
	s.Greater(both, 50)

	for _, query := range []map[string][]string{{"start": {"2026-01-31"}}, {"end": {"2026-01-31"}}} {
		b := binding(client.Bindings()["listTransaction"]())
		s.Require().NoError(b.bindQuery(query))
	}
}

func (s *BindingSuite) TestQuery() {
	period := map[string][]string{"start": {"2026-01-01"}, "end": {"2026-01-31"}}
	for name, in := range map[string]struct {
		id    string
		query map[string][]string
		want  string
	}{
		"one unknown name":  {"listAccount", map[string][]string{"nope": {"1"}}, "unknown query parameter nope"},
		"all unknown names": {"listAccount", map[string][]string{"b": {"1"}, "a": {"1"}}, "unknown query parameters a, b"},
		"flag name, not API": {
			"insightExpenseAsset", map[string][]string{"accounts": {"1"}}, "unknown query parameter accounts",
		},
		"one missing value":  {"insightExpenseAsset", map[string][]string{"start": {"x"}}, "missing query parameter end"},
		"all missing values": {"insightExpenseAsset", nil, "missing query parameters start, end"},
		"empty list": {
			"insightExpenseAsset", map[string][]string{"start": {}, "end": {"x"}}, "missing query parameter start",
		},
		"empty optional list": {
			"insightExpenseAsset",
			map[string][]string{"accounts[]": {}, "start": period["start"], "end": period["end"]},
			"query accounts[]: empty list; leave the key out to send no filter",
		},
		"empty text": {
			"listAccount", map[string][]string{"date": {""}}, "query date: empty value; leave it out to send no filter",
		},
		"empty item in a list": {
			"insightExpenseAsset",
			map[string][]string{"accounts[]": {"1", ""}, "start": period["start"], "end": period["end"]},
			"query accounts[]: empty value; leave it out to send no filter",
		},
		"empty item in a comma list": {
			"getAccountsAC",
			map[string][]string{"types": {"asset,"}},
			"query types: empty value; leave it out to send no filter",
		},
		"spaces as an integer": {
			"listAccount", map[string][]string{"limit": {" \t"}}, "query limit: empty value; leave it out to send no filter",
		},
		"spaces as an item in a list": {
			"insightExpenseAsset",
			map[string][]string{"accounts[]": {"1", " "}, "start": period["start"], "end": period["end"]},
			"query accounts[]: empty value; leave it out to send no filter",
		},
		"spaces as an item in a comma list": {
			"getAccountsAC",
			map[string][]string{"types": {"asset, "}},
			"query types: empty value; leave it out to send no filter",
		},
		"spaces as a required text": {
			"searchTransactions", map[string][]string{"query": {" "}}, "query query: empty value",
		},
		"empty required value": {
			"insightExpenseAsset", map[string][]string{"start": {""}, "end": period["end"]}, "query start: empty value",
		},
		"no integer": {
			"listAccount", map[string][]string{"limit": {"ten"}}, `query limit: invalid value "ten", expected integer`,
		},
		"no boolean": {
			"listAccount", map[string][]string{"active": {"maybe"}}, `query active: invalid value "maybe", expected boolean`,
		},
		"several for one": {
			"listAccount", map[string][]string{"page": {"1", "2"}}, "query page: expected one value, got 2",
		},
		"enum": {
			"listAccount",
			map[string][]string{"type": {"bogus"}},
			`query type: invalid value "bogus", expected one of all, asset, cash`,
		},
		"enum in a list": {
			"getAccountsAC",
			map[string][]string{"types": {"asset", "bogus"}},
			`query types: invalid value "bogus", expected one of all, asset, cash`,
		},
		"enum in a comma list": {
			"getAccountsAC",
			map[string][]string{"types": {"asset,bogus"}},
			`query types: invalid value "bogus", expected one of all, asset, cash`,
		},
	} {
		s.Run(name, func() {
			err := s.sample(in.id).bindQuery(in.query)

			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Equal("invalid request: "+in.want, fullText(err))
		})
	}

	s.Run("an exploded list takes one value per item, no comma list", func() {
		query := map[string][]string{"accounts[]": {"1,2"}, "start": period["start"], "end": period["end"]}

		err := s.sample("insightExpenseAsset").bindQuery(query)

		s.Equal(`invalid request: query accounts[]: invalid value "1,2", expected integer`, fullText(err))
	})

	s.Run("repeated values and a comma list mean the same for a list that is not exploded", func() {
		for _, values := range [][]string{{"asset", "cash"}, {"asset,cash"}} {
			b := s.sample("getAccountsAC")

			s.Require().NoError(b.bindQuery(map[string][]string{"types": values}))
			params, ok := b.Params.(*client.GetAccountsACParams)
			s.Require().True(ok)
			s.Len(*params.Types, 2)
		}
	})

	s.Run("spaces around a text are kept", func() {
		b := s.sample("getAccountsAC")

		s.Require().NoError(b.bindQuery(map[string][]string{"query": {" a b "}}))
		params, ok := b.Params.(*client.GetAccountsACParams)
		s.Require().True(ok)
		s.Equal(" a b ", *params.Query)
	})

	s.Run("a parameter that is not given stays unset", func() {
		b := s.sample("listAccount")

		s.Require().NoError(b.bindQuery(map[string][]string{"page": {"2"}}))
		params, ok := b.Params.(*client.ListAccountParams)
		s.Require().True(ok)
		s.Equal(int32(2), *params.Page)
		s.Nil(params.Limit)
		s.Nil(params.Active)
	})
}

func (s *BindingSuite) TestQueryDefault() {
	for name, in := range map[string]struct {
		query map[string][]string
		want  client.TransactionTypeFilter
	}{
		"without a query":       {nil, "default"},
		"with another filter":   {map[string][]string{"limit": {"10"}}, "default"},
		"an explicit type wins": {map[string][]string{"type": {"all"}}, "all"},
	} {
		s.Run(name, func() {
			b := s.sample("listTransaction")

			s.Require().NoError(b.bindQuery(in.query))

			params, ok := b.Params.(*client.ListTransactionParams)
			s.Require().True(ok)
			s.Require().NotNil(params.Type)
			s.Equal(in.want, *params.Type)
		})
	}

	s.Run("an empty type is refused, not replaced", func() {
		for _, values := range [][]string{{}, {""}} {
			err := s.sample("listTransaction").bindQuery(map[string][]string{"type": values})

			s.Require().ErrorIs(err, port.ErrInvalidRequest)
		}
	})

	s.Run("no other parameter has a default", func() {
		var found []string
		for id, create := range client.Bindings() {
			b := binding(create())
			for _, param := range b.Meta.Query {
				if b.meta().queryDefault(param.Name) != "" {
					found = append(found, id+" "+param.Name)
				}
			}
		}

		s.Equal([]string{"listTransaction type"}, found)
	})
}

func (s *BindingSuite) TestMissingDay() {
	const reason = ", this day does not exist"
	onDate := binding(client.Bindings()["deleteSpecificCurrencyExchangeRateOnDate"]())

	for _, value := range []string{
		"2026-02-29", "2026-02-30", "2026-04-31", "2026-01-32", "2026-01-00", "2026-13-01", "2026-00-01", "1900-02-29",
		"0000-00-00", " 2026-02-30", "2026-02-30 ", "2026-02-30T10:00:00+01:00", "2026-02-30 10:00", "2026-02-30Z",
		"2026-02-30+01:00",
	} {
		s.Run(value, func() {
			err := s.sample("listAccount").bindQuery(map[string][]string{"start": {value}})
			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Equal(`invalid request: query start: invalid value "`+value+`"`+reason, fullText(err))

			err = onDate.bindPath([]string{"EUR", "USD", value})
			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Equal(`invalid request: path date: invalid value "`+value+`"`+reason, fullText(err))
		})
	}

	s.Run("a value that is no date passes", func() {
		s.Require().NoError(s.sample("getAccountsAC").bindQuery(map[string][]string{"query": {"2026-02-30"}}))
		tag := binding(client.Bindings()["deleteTag"]())
		s.Require().NoError(tag.bindPath([]string{"2026-02-30"}))
	})
}

func (s *BindingSuite) TestDate() {
	onDate := binding(client.Bindings()["deleteSpecificCurrencyExchangeRateOnDate"]())

	for _, value := range []string{"2026-02-28", "2028-02-29", "2000-02-29", "2026-12-31"} {
		s.Run(value+" passes", func() {
			b := s.sample("listAccount")

			s.Require().NoError(b.bindQuery(map[string][]string{"start": {value}}))
			params, ok := b.Params.(*client.ListAccountParams)
			s.Require().True(ok)
			s.Equal(client.Date(value), *params.Start)
			s.Require().NoError(onDate.bindPath([]string{"EUR", "USD", value}))
		})
	}

	for _, value := range []string{
		"2026-02-28T10:00:00Z", "2026-02-28 10:00", "2026-02-301", "20260228", "2026-2-28", "2026-13", "2026", "2026/02/28",
		"28.02.2026", "2026-01-0x", " 2026-02-28", "2026-02-28 ", "2026-02-28\n", "today", "-1 month", "nonsense",
		"--dry-run ", "2026-02-28 --dry-run",
	} {
		s.Run(value+" is refused", func() {
			reason := fmt.Sprintf("invalid value %q, expected a date YYYY-MM-DD", value)

			err := s.sample("listAccount").bindQuery(map[string][]string{"start": {value}})
			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Equal("invalid request: query start: "+reason, fullText(err))

			err = onDate.bindPath([]string{"EUR", "USD", value})
			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Equal("invalid request: path date: "+reason, fullText(err))
		})
	}
}

func (s *BindingSuite) TestValueKind() {
	s.Run("names every kind", func() {
		for value, want := range map[any]port.ValueKind{
			"": port.ValueString, 1: port.ValueInteger, 1.5: port.ValueNumber, true: port.ValueBoolean,
		} {
			s.Equal(want, valueKind(reflect.TypeOf(value)))
		}
	})
}

// unsortedEnum has values that the generator would not write in this order.
type unsortedEnum string

func (unsortedEnum) Valid() bool      { return false }
func (unsortedEnum) Values() []string { return []string{"b", "a b", "B"} }

func (s *BindingSuite) TestEnumValues() {
	for name, in := range map[string]struct {
		t    reflect.Type
		want []string
	}{
		"sorted by the text":           {reflect.TypeFor[unsortedEnum](), []string{"B", "a b", "b"}},
		"without the null of the spec": {reflect.TypeFor[client.LiabilityDirectionProperty](), []string{"credit", "debit"}},
		"a boolean":                    {reflect.TypeFor[client.CurrencyUpdateDefault](), []string{"true"}},
		"no enum":                      {reflect.TypeFor[string](), nil},
	} {
		s.Run(name, func() {
			s.Equal(in.want, enumValues(in.t))
		})
	}
}

type BodySuite struct {
	suite.Suite
}

func (s *BodySuite) TestCheckBody() {
	transaction := reflect.TypeFor[client.TransactionStore]()
	account := reflect.TypeFor[client.AccountUpdate]()
	currency := reflect.TypeFor[client.CurrencyUpdate]()
	webhook := reflect.TypeFor[client.WebhookStore]()
	rates := reflect.TypeFor[client.CurrencyExchangeRateStoreByPair]()
	ratesByDate := reflect.TypeFor[client.CurrencyExchangeRateStoreByDate]()
	recurrence := reflect.TypeFor[client.RecurrenceStore]()
	user := reflect.TypeFor[client.User]()
	for name, in := range map[string]struct {
		t    reflect.Type
		body string
		want string // empty for a valid body
	}{
		"valid":                    {account, `{"name":"x","active":true,"order":1}`, ""},
		"surrounding space":        {account, " \n{}\n ", ""},
		"required is not enforced": {transaction, `{}`, ""},
		"null in a field":          {account, `{"name":null,"active":null}`, ""},
		"existing day":             {transaction, `{"transactions":[{"date":"2028-02-29T10:00:00Z"}]}`, ""},
		"date in another notation": {transaction, `{"transactions":[{"date":"tomorrow","due_date":null}]}`, ""},
		"text that is no date":     {transaction, `{"transactions":[{"description":"2026-02-30"}]}`, ""},
		"missing day": {
			transaction, `{"transactions":[{"date":"2026-02-28"},{"date":"2026-02-30"}]}`,
			`transactions[1].date: invalid value "2026-02-30", this day does not exist`,
		},
		"missing day with a time": {
			transaction, `{"transactions":[{"due_date":" 2026-13-01T10:00:00+01:00"}]}`,
			`transactions[0].due_date: invalid value " 2026-13-01T10:00:00+01:00", this day does not exist`,
		},
		"missing day of a yearly repetition": {
			recurrence, `{"repetitions":[{"type":"yearly","moment":"2027-02-30"}]}`,
			`repetitions[0].moment: invalid value "2027-02-30", this day does not exist`,
		},
		"moments that are no date": {
			recurrence, `{"repetitions":[{"type":"daily","moment":""},{"type":"monthly","moment":"3"},` +
				`{"type":"ndom","moment":"2,3"},{"type":"yearly","moment":"2027-02-28"}]}`, "",
		},
		"missing day as a key": {
			rates, `{"2026-02-28":"1.1","2026-02-30":"1.2"}`,
			`2026-02-30: invalid value "2026-02-30", this day does not exist`,
		},
		"enum before missing day": {
			account, `{"opening_balance_date":"2026-02-30","account_role":"boss"}`, `account_role: invalid value "boss", ` +
				"expected one of cashWalletAsset, ccAsset, defaultAsset, savingAsset, sharedAsset",
		},
		"map":                   {rates, `{"2026-04-01":"1.1"}`, ""},
		"unknown field":         {account, `{"foo":"x"}`, "unknown fields: foo"},
		"unknown fields sorted": {account, `{"z":1,"name":1,"a":{"b":2}}`, "unknown fields: a, z"},
		"unknown nested field": {
			transaction, `{"transactions":[{},{"foo":1}],"bar":1}`, "unknown fields: bar, transactions[1].foo",
		},
		"field name in another case": {account, `{"Name":"x"}`, "unknown fields: Name"},
		"wrong type":                 {account, `{"active":"yes"}`, "active: expected boolean, got string"},
		"first wrong type":           {account, `{"name":1,"active":"yes"}`, "name: expected string, got number"},
		"wrong nested type": {
			transaction, `{"transactions":[{"description":1}]}`, "transactions[0].description: expected string, got number",
		},
		"object for a list":       {transaction, `{"transactions":{}}`, "transactions: expected array, got object"},
		"text for an integer":     {account, `{"order":"1"}`, "order: expected number, got string"},
		"fraction for an integer": {account, `{"order":1.5}`, "order: expected integer, got number 1.5"},
		"wrong type in a map":     {rates, `{"2026-04-01":1}`, "2026-04-01: expected string, got number"},
		"wrong type in a map below a field": {
			ratesByDate, `{"from":"EUR","rates":{"USD":3.25}}`, "rates.USD: expected string, got number",
		},
		"array as body": {account, `[]`, "expected object, got array"},
		"null as body":  {account, `null`, "expected object, got null"},
		"enum": {
			account, `{"account_role":"boss"}`, `account_role: invalid value "boss", expected one of ` +
				"cashWalletAsset, ccAsset, defaultAsset, savingAsset, sharedAsset",
		},
		"empty text for an enum": {
			user, `{"role":"","blocked":true}`, `role: invalid value "", expected one of demo, owner`,
		},
		"text that the generator writes for null in an enum": {
			account, `{"liability_direction":"<nil>"}`,
			`liability_direction: invalid value "<nil>", expected one of credit, debit`,
		},
		"null in an enum":               {account, `{"liability_direction":null}`, ""},
		"value in an enum":              {account, `{"liability_direction":"debit"}`, ""},
		"value in an enum of a boolean": {currency, `{"default":true}`, ""},
		"enum of a boolean": {
			currency, `{"default":false}`, `default: invalid value "false", expected one of true`,
		},
		"enum in a list": {
			webhook, `{"deliveries":["JSON","XML"]}`, `deliveries[1]: invalid value "XML", expected one of JSON`,
		},
		"wrong type before enum": {account, `{"account_role":"boss","name":1}`, "name: expected string, got number"},
		"empty":                  {account, ``, "not exactly one JSON value"},
		"space only":             {account, " \n", "not exactly one JSON value"},
		"two values":             {account, `{} {}`, "not exactly one JSON value"},
		"trailing garbage":       {account, `{} x`, "not exactly one JSON value"},
		"no JSON":                {account, `x`, "not exactly one JSON value"},
		"cut off":                {account, `{"name":`, "not exactly one JSON value"},
	} {
		s.Run(name, func() {
			err := checkBody([]byte(in.body), in.t, nil)
			if in.want == "" {
				s.Require().NoError(err)

				return
			}

			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Equal("invalid request: "+in.want, fullText(err))
		})
	}
}

func (s *BodySuite) TestCheckBodyRequired() {
	const (
		missing = "missing fields: "
		hint    = "; without them Firefly III loses the current values"
	)
	account := reflect.TypeFor[client.AccountUpdate]()
	nested := reflect.TypeFor[struct {
		A    map[string]int `json:"a"`
		Role string         `json:"role"`
	}]()
	one, two := []string{"name"}, []string{"name", "active"}
	for name, in := range map[string]struct {
		t        reflect.Type
		required []string
		body     string
		want     string // empty for a valid body
	}{
		"absent":                         {account, one, `{"active":true}`, missing + "name" + hint},
		"present":                        {account, one, `{"name":"x"}`, ""},
		"null passes":                    {account, one, `{"name":null}`, ""},
		"two, in the order of the list":  {account, two, `{}`, missing + "name, active" + hint},
		"only the absent one of two":     {account, two, `{"name":"x"}`, missing + "active" + hint},
		"after unknown fields":           {account, one, `{"foo":"x"}`, "unknown fields: foo"},
		"before a wrong type":            {account, one, `{"active":"yes"}`, missing + "name" + hint},
		"before an invalid enum value":   {account, one, `{"account_role":"boss"}`, missing + "name" + hint},
		"an array has only a wrong type": {account, one, `[]`, "expected object, got array"},
		"null has only a wrong type":     {account, one, `null`, "expected object, got null"},
		"a nested field does not count":  {nested, []string{"role"}, `{"a":{"role":1}}`, missing + "role" + hint},
	} {
		s.Run(name, func() {
			err := checkBody([]byte(in.body), in.t, in.required)
			if in.want == "" {
				s.Require().NoError(err)

				return
			}

			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Equal("invalid request: "+in.want, fullText(err))
		})
	}
}

// TestRequiredFieldsExist checks the names of the overlay: a field that is required and unknown would make the command
// unusable.
func (s *BodySuite) TestRequiredFieldsExist() {
	for id, create := range client.Bindings() {
		b := binding(create())
		operation := describe(&b)

		s.Equal(b.Meta.BodyRequired, operation.BodyRequired, id)
		for _, name := range b.Meta.BodyRequired {
			s.True(slices.ContainsFunc(operation.BodyFields, func(field port.FireflyField) bool {
				return field.Name == name && field.Required
			}), "%s of %s must be described as required", name, id)
		}
	}
}

// TestGeneratedTypes checks the walk against every body type of the table: a body of unknown fields only is refused.
func (s *BodySuite) TestGeneratedTypes() {
	for id, create := range client.Bindings() {
		b := binding(create())
		if b.meta().bodyKind() != port.BodyJSON || len(bodyFields(&b)) == 0 {
			continue
		}
		s.Run(id, func() {
			err := checkBody([]byte(`{"no such field":1}`), reflect.TypeOf(b.Body).Elem(), b.Meta.BodyRequired)

			s.Require().EqualError(err, "invalid request: unknown fields: no such field")
			for _, field := range bodyFields(&b) {
				s.NotEmpty(field.Name)
				s.NotContains(field.Name, "-")
			}
		})
	}
}

func TestBinding(t *testing.T) {
	suite.Run(t, new(BindingSuite))
}

func TestBody(t *testing.T) {
	suite.Run(t, new(BodySuite))
}
