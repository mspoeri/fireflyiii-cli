//go:build unit

package firefly

import (
	"reflect"
	"strings"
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
	create, ok := sampleBindings()[id]
	s.Require().True(ok, id)
	b := binding(create())

	return &b
}

func (s *BindingSuite) TestPath() {
	s.Run("rejects values that would address another resource", func() {
		for _, value := range []string{"", ".", ".."} {
			err := s.sample("deleteAccount").bindPath([]string{value})

			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Require().EqualError(err, `invalid request: path id: invalid value "`+value+`"`)
		}
	})

	s.Run("takes any other text literally", func() {
		for _, value := range []string{"-x", "a%2Fb", "a,b", "50%", "?x=1#y"} {
			b := s.sample("deleteAccount")

			s.Require().NoError(b.bindPath([]string{value}))
			got, ok := b.Path[0].(*string)
			s.Require().True(ok)
			s.Equal(value, *got)
		}
	})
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
		"empty integer": {
			"listAccount", map[string][]string{"limit": {""}}, "query limit: empty value; leave it out to send no filter",
		},
		"empty enum": {
			"listAccount", map[string][]string{"type": {""}}, "query type: empty value; leave it out to send no filter",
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
		"spaces as text": {
			"listAccount", map[string][]string{"date": {" "}}, "query date: empty value; leave it out to send no filter",
		},
		"spaces as an integer": {
			"listAccount", map[string][]string{"limit": {" \t"}}, "query limit: empty value; leave it out to send no filter",
		},
		"spaces as an enum": {
			"listAccount", map[string][]string{"type": {"\n"}}, "query type: empty value; leave it out to send no filter",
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
		"spaces as a required value": {
			"insightExpenseAsset", map[string][]string{"start": {" "}, "end": period["end"]}, "query start: empty value",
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
			s.Require().EqualError(err, "invalid request: "+in.want)
		})
	}

	s.Run("an exploded list takes one value per item, no comma list", func() {
		query := map[string][]string{"accounts[]": {"1,2"}, "start": period["start"], "end": period["end"]}

		err := s.sample("insightExpenseAsset").bindQuery(query)

		s.Require().EqualError(err, `invalid request: query accounts[]: invalid value "1,2", expected integer`)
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

func (s *BindingSuite) TestValueKind() {
	s.Run("names every kind", func() {
		for value, want := range map[any]string{"": "string", 1: "integer", 1.5: "number", true: "boolean"} {
			s.Equal(want, kindWord(valueKind(reflect.TypeOf(value))))
		}
	})
}

type BodySuite struct {
	suite.Suite
}

func (s *BodySuite) TestCheckBody() {
	transaction := reflect.TypeFor[client.TransactionStore]()
	account := reflect.TypeFor[client.AccountUpdate]()
	rates := reflect.TypeFor[client.CurrencyExchangeRateStoreByPair]()
	for name, in := range map[string]struct {
		t    reflect.Type
		body string
		want string // empty for a valid body
	}{
		"valid":                    {account, `{"name":"x","active":true,"order":1}`, ""},
		"surrounding space":        {account, " \n{}\n ", ""},
		"required is not enforced": {transaction, `{}`, ""},
		"null in a field":          {account, `{"name":null,"active":null}`, ""},
		"date is not checked":      {transaction, `{"transactions":[{"date":"2028-01-05"}]}`, ""},
		"map":                      {rates, `{"2026-04-01":"1.1"}`, ""},
		"unknown field":            {account, `{"foo":"x"}`, "unknown fields: foo"},
		"unknown fields sorted":    {account, `{"z":1,"name":1,"a":{"b":2}}`, "unknown fields: a, z"},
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
		"fraction for an integer": {account, `{"order":1.5}`, "order: expected integer, got number 1.5"},
		"wrong type in a map":     {rates, `{"2026-04-01":1}`, "2026-04-01: expected string, got number"},
		"array as body":           {account, `[]`, "expected object, got array"},
		"null as body":            {account, `null`, "expected object, got null"},
		"enum":                    {account, `{"account_role":"boss"}`, `account_role: invalid value "boss"`},
		"wrong type before enum":  {account, `{"account_role":"boss","name":1}`, "name: expected string, got number"},
		"empty":                   {account, ``, "no JSON value"},
		"space only":              {account, " \n", "no JSON value"},
		"two values":              {account, `{} {}`, "more than one JSON value"},
		"trailing garbage":        {account, `{} x`, "invalid JSON: invalid character 'x' looking for beginning of value"},
		"no JSON":                 {account, `x`, "invalid JSON: invalid character 'x' looking for beginning of value"},
		"cut off":                 {account, `{"name":`, "invalid JSON: unexpected EOF"},
	} {
		s.Run(name, func() {
			err := checkBody([]byte(in.body), in.t)
			if in.want == "" {
				s.Require().NoError(err)

				return
			}

			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Require().EqualError(err, "invalid request: "+in.want)
		})
	}

	s.Run("a field given twice is checked twice", func() {
		err := checkBody([]byte(`{"name":1,"name":"x"}`), account)

		s.Require().EqualError(err, "invalid request: name: expected string, got number")
	})
}

// TestGeneratedTypes checks the walk against every body type of the table: a body of unknown fields only is refused.
func (s *BodySuite) TestGeneratedTypes() {
	for id, create := range client.Bindings() {
		b := binding(create())
		if b.meta().bodyKind() != port.BodyJSON || len(bodyFields(reflect.TypeOf(b.Body).Elem())) == 0 {
			continue
		}
		s.Run(id, func() {
			err := checkBody([]byte(`{"no such field":1}`), reflect.TypeOf(b.Body).Elem())

			s.Require().EqualError(err, "invalid request: unknown fields: no such field")
			s.NotContains(strings.Join(bodyFields(reflect.TypeOf(b.Body).Elem()), " "), "-")
		})
	}
}

func TestBinding(t *testing.T) {
	suite.Run(t, new(BindingSuite))
}

func TestBody(t *testing.T) {
	suite.Run(t, new(BodySuite))
}
