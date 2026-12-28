//go:build unit

package firefly

import (
	"reflect"
	"runtime"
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
			s.Require().EqualError(err, `invalid request: query start: invalid value "`+value+`"`+reason)

			err = onDate.bindPath([]string{"EUR", "USD", value})
			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Require().EqualError(err, `invalid request: path date: invalid value "`+value+`"`+reason)
		})
	}

	// Existing days, and forms that only the server can judge.
	for _, value := range []string{
		"2026-02-28", "2028-02-29", "2000-02-29", "2026-12-31", "2026-02-28T10:00:00Z", "2026-02-301", "20260230",
		"2026-2-30", "2026-13", "2026/02/30", "30-02-2026", "2026-01-0x", " 2026-02-28 ", "today", "-1 month", "nonsense",
	} {
		s.Run(value+" passes", func() {
			b := s.sample("listAccount")

			s.Require().NoError(b.bindQuery(map[string][]string{"start": {value}}))
			params, ok := b.Params.(*client.ListAccountParams)
			s.Require().True(ok)
			s.Equal(client.Date(value), *params.Start)
			s.Require().NoError(onDate.bindPath([]string{"EUR", "USD", value}))
		})
	}

	s.Run("a value that is no date passes", func() {
		s.Require().NoError(s.sample("getAccountsAC").bindQuery(map[string][]string{"query": {"2026-02-30"}}))
		s.Require().NoError(s.sample("deleteAccount").bindPath([]string{"2026-02-30"}))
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
	recurrence := reflect.TypeFor[client.RecurrenceStore]()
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
			account, `{"opening_balance_date":"2026-02-30","account_role":"boss"}`, `account_role: invalid value "boss"`,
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
			err := checkBody([]byte(in.body), in.t, nil)
			if in.want == "" {
				s.Require().NoError(err)

				return
			}

			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Require().EqualError(err, "invalid request: "+in.want)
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
		"after duplicate fields":         {account, one, `{"order":1,"order":2}`, "duplicate fields: order"},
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
			s.Require().EqualError(err, "invalid request: "+in.want)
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
			s.Contains(operation.BodyFields, name, id)
		}
	}
}

func (s *BodySuite) TestDuplicateFields() {
	account := reflect.TypeFor[client.AccountUpdate]()
	transaction := reflect.TypeFor[client.TransactionStore]()
	rates := reflect.TypeFor[client.CurrencyExchangeRateStoreByPair]()
	anything := reflect.TypeFor[map[string]any]()
	for name, in := range map[string]struct {
		t    reflect.Type
		body string
		want string // empty for a valid body
	}{
		"one field":                 {account, `{"name":"A","name":"B"}`, "name"},
		"the same value":            {account, `{"name":"A","name":"A"}`, "name"},
		"three times, named once":   {account, `{"name":"A","name":"B","name":"C"}`, "name"},
		"an escaped key":            {account, `{"name":"A","n\u0061me":"B"}`, "name"},
		"another case is no repeat": {anything, `{"Name":"A","name":"B"}`, ""},
		"map":                       {rates, `{"2026-04-01":"1","2026-04-01":"2"}`, "2026-04-01"},
		"every level, sorted": {
			transaction, `{"transactions":[{"amount":"1","amount":"2"}],"group_title":"a","group_title":"b"}`,
			"group_title, transactions[0].amount",
		},
		"the same field of two items":        {transaction, `{"transactions":[{"amount":"1"},{"amount":"2"}]}`, ""},
		"both values of a field are scanned": {anything, `{"a":{"b":1,"b":2},"a":{"c":1,"c":2}}`, "a, a.b, a.c"},
		"inside a value of any type":         {anything, `{"a":[[],[1,{"b":{"c":1,"c":2}}]]}`, "a[1][1].b.c"},
		"after a number beyond a float":      {anything, `{"a":1e999,"b":1,"b":2}`, "b"},
		"after nested values":                {anything, `{"a":{"x":[{}]},"b":[],"a":1}`, "a"},
		"before unknown fields":              {account, `{"foo":1,"foo":2,"bar":1}`, "foo"},
		"before a wrong type":                {account, `{"name":1,"name":"x"}`, "name"},
		"before a wrong type of the body":    {account, `[{"a":1,"a":2}]`, "[0].a"},
		"before an invalid enum value": {
			account, `{"account_role":"boss","account_role":"boss"}`, "account_role",
		},
	} {
		s.Run(name, func() {
			err := checkBody([]byte(in.body), in.t, nil)
			if in.want == "" {
				s.Require().NoError(err)

				return
			}

			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Require().EqualError(err, "invalid request: duplicate fields: "+in.want)
		})
	}

	s.Run("a deeply nested value takes memory in proportion to its size", func() {
		const levels = 9_999 // the JSON decoder allows 10,000
		key := strings.Repeat("k", 100)
		body := []byte(strings.Repeat(`{"`+key+`":`, levels-1) + `{"a":1,"a":2}` + strings.Repeat("}", levels-1))
		var before, after runtime.MemStats

		runtime.ReadMemStats(&before)
		found := duplicateFields(body)
		runtime.ReadMemStats(&after)

		s.Equal([]string{strings.Repeat(key+".", levels-1) + "a"}, found)
		// About 15 times the input is allocated; a path per level would take some thousand times.
		s.Less(after.TotalAlloc-before.TotalAlloc, uint64(100*len(body)))
	})

	s.Run("inside a field of a generated type that the type walk does not enter", func() {
		fields := opaqueFields(client.Bindings())
		s.Require().NotEmpty(fields)
		for field, t := range fields {
			body := `{"` + field + `":{"a":1,"a":2}}`

			s.Require().EqualError(checkBody([]byte(body), t, nil), "invalid request: duplicate fields: "+field+".a")
		}
	})
}

// opaqueFields returns the top-level body fields whose values the type walk skips, with the type of their body.
func opaqueFields(table map[string]func() client.Binding) map[string]reflect.Type {
	fields := map[string]reflect.Type{}
	for _, create := range table {
		body := create().Body
		if body == nil || reflect.TypeOf(body).Elem().Kind() != reflect.Struct {
			continue
		}
		t := reflect.TypeOf(body).Elem()
		for field := range t.Fields() {
			fieldType := field.Type
			if fieldType.Kind() == reflect.Pointer {
				fieldType = fieldType.Elem()
			}
			if isOpaque(fieldType) {
				fields[jsonName(field)] = t
			}
		}
	}

	return fields
}

// TestGeneratedTypes checks the walk against every body type of the table: a body of unknown fields only is refused.
func (s *BodySuite) TestGeneratedTypes() {
	for id, create := range client.Bindings() {
		b := binding(create())
		if b.meta().bodyKind() != port.BodyJSON || len(bodyFields(reflect.TypeOf(b.Body).Elem())) == 0 {
			continue
		}
		s.Run(id, func() {
			err := checkBody([]byte(`{"no such field":1}`), reflect.TypeOf(b.Body).Elem(), b.Meta.BodyRequired)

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
