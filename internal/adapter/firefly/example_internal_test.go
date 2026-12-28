//go:build unit

package firefly

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

type ExampleSuite struct {
	suite.Suite
}

func (s *ExampleSuite) TestText() {
	full := strings.Repeat("a", 50)
	for name, in := range map[string]struct {
		field *client.FieldMeta
		want  string
	}{
		"the example of the spec":     {&client.FieldMeta{Name: "code", Type: "string", Sample: "EUR"}, "EUR"},
		"an example of full length":   {&client.FieldMeta{Type: "string", Sample: full}, full},
		"an example that is too long": {&client.FieldMeta{Type: "string", Sample: full + "a"}, "text"},
		"the type as the example":     {&client.FieldMeta{Name: "query", Type: "string", Sample: "string"}, "text"},
		"an ID":                       {&client.FieldMeta{Name: "id", Type: "string", Sample: "123"}, "1"},
		"the ID of another object":    {&client.FieldMeta{Name: "budget_id", Type: "string", Sample: "A long text"}, "1"},
		"an ID in the path":           {&client.FieldMeta{Name: "limitId", Type: "string"}, "1"},
		"a name that ends like an ID": {&client.FieldMeta{Name: "paid", Type: "boolean", Sample: "true"}, "true"},
		"a date by its format":        {&client.FieldMeta{Name: "date", Type: "string", Format: "date"}, "2026-01-31"},
		"a time by its format":        {&client.FieldMeta{Name: "end", Type: "string", Format: "date-time"}, "2026-01-31"},
		"a date by its example":       {&client.FieldMeta{Name: "date", Type: "string", Sample: "2027-11-01"}, "2026-01-31"},
		"a date that can be more":     {&client.FieldMeta{Name: "moment", Type: "string", Format: "date", Sample: "3"}, "3"},
		"the start of a period":       {&client.FieldMeta{Name: "start", Type: "string", Format: "date"}, "2026-01-01"},
		"an e-mail":                   {&client.FieldMeta{Type: "string", Format: "email"}, "user@example.com"},
		"JSON":                        {&client.FieldMeta{Name: "query", Type: "string", Format: "json"}, "{}"},
		"an integer":                  {&client.FieldMeta{Type: "integer"}, "1"},
		"a number":                    {&client.FieldMeta{Type: "number"}, "1"},
		"a boolean":                   {&client.FieldMeta{Type: "boolean"}, "false"},
		"a text":                      {&client.FieldMeta{Type: "string"}, "text"},
	} {
		s.Run(name, func() {
			s.Equal(in.want, exampleText(*in.field))
		})
	}
}

func (s *ExampleSuite) TestArgument() {
	tag, id := client.ArgMeta{Name: "tag", Sample: "groceries"}, client.ArgMeta{Name: "limitId", Sample: "123"}

	s.Equal("groceries", argExample(tag, port.ValueString, false))
	s.Equal("1", argExample(id, port.ValueString, false))
	s.Equal("2026-01-31", argExample(client.ArgMeta{Name: "date", Format: "date"}, port.ValueString, false))
	s.Equal("<tag>", argExample(tag, port.ValueString, true))
	s.Equal("999999999", argExample(id, port.ValueString, true))
}

func (s *ExampleSuite) TestParam() {
	kind, start := client.QueryMeta{Name: "type", Sample: "asset"}, client.QueryMeta{Name: "start", Format: "date"}
	limit, accounts := client.QueryMeta{Name: "limit", Sample: "10"}, client.QueryMeta{Name: "accounts[]"}

	s.Equal("asset", paramExample(kind, port.ValueString, false))
	s.Equal("2026-01-01", paramExample(start, port.ValueString, false))
	s.Equal("10", paramExample(limit, port.ValueInteger, false))
	s.Equal("1", paramExample(accounts, port.ValueInteger, false))
	s.Equal("asset", paramExample(kind, port.ValueString, true))
	s.Equal("0000-00-00", paramExample(start, port.ValueString, true))
	s.Equal("10", paramExample(limit, port.ValueInteger, true))
	s.Equal("<accounts[]>", paramExample(accounts, port.ValueInteger, true))
}

func (s *ExampleSuite) TestKeepParams() {
	param := func(name string, required bool) port.FireflyParam {
		return port.FireflyParam{Name: name, Required: required, Example: name}
	}
	start, end, limit, page := param("start", false), param("end", false), param("limit", false), param("page", false)
	for name, in := range map[string]struct {
		params []port.FireflyParam
		want   []string
	}{
		"the required ones": {[]port.FireflyParam{limit, param("a", true), start, param("b", true)}, []string{"a", "b"}},
		"one other":         {[]port.FireflyParam{start, end, limit, page}, []string{"limit"}},
		"a whole period":    {[]port.FireflyParam{start, end}, []string{"start", "end"}},
		"none":              {nil, nil},
	} {
		s.Run(name, func() {
			keepExampleParams(in.params)

			var got []string
			for _, p := range in.params {
				if p.Example != "" {
					got = append(got, p.Example)
				}
			}
			s.Equal(in.want, got)
		})
	}
}

func (s *ExampleSuite) TestBody() {
	text := func(name string) client.FieldMeta {
		return client.FieldMeta{Name: name, Type: "string", Sample: name + "<&"}
	}
	list := client.FieldMeta{Name: "a", List: true, Type: "string", Sample: "x"}
	flag := client.FieldMeta{Name: "active", Type: "boolean"}
	for name, in := range map[string]struct {
		body *client.FieldMeta
		want string
	}{
		"the required fields only": {
			&client.FieldMeta{
				Type: "object", Required: []string{"b", "count", "gone"},
				Fields: []client.FieldMeta{text("a"), text("b"), {Name: "count", Type: "integer"}},
			},
			`{"b":"b<&","count":1}`,
		},
		"nested lists": {
			&client.FieldMeta{Type: "object", Required: []string{"a", "items"}, Fields: []client.FieldMeta{list, {
				Name: "items", List: true, Type: "object", Required: []string{"c"},
				Fields: []client.FieldMeta{text("b"), text("c")},
			}}},
			`{"a":["x"],"items":[{"c":"c<&"}]}`,
		},
		"a name before another text": {
			&client.FieldMeta{Type: "object", Fields: []client.FieldMeta{text("a"), text("notes"), text("title")}},
			`{"title":"title<&"}`,
		},
		"a text before a list and a boolean": {
			&client.FieldMeta{Type: "object", Fields: []client.FieldMeta{list, flag, text("b")}}, `{"b":"b<&"}`,
		},
		"the first field without a text": {
			&client.FieldMeta{Type: "object", Fields: []client.FieldMeta{flag, list}}, `{"active":false}`,
		},
		"a date as the name": {
			&client.FieldMeta{Type: "object", Fields: []client.FieldMeta{{Name: "2025-08-01", Type: "string", Sample: "1.2"}}},
			`{"2026-01-31":"1.2"}`,
		},
		"IDs": {
			&client.FieldMeta{Type: "object", Required: []string{"id", "tag_id", "bill_id"}, Fields: []client.FieldMeta{
				{Name: "bill_id", Type: "integer", Sample: "5"},
				{Name: "id", Type: "string"},
				{Name: "tag_id", Type: "string", Sample: "5"},
			}},
			`{"bill_id":999999999,"id":"999999999","tag_id":"999999999"}`,
		},
		"no fields": {&client.FieldMeta{Type: "object"}, `{}`},
	} {
		s.Run(name, func() {
			s.Equal(in.want, bodyExample(&client.OperationMeta{BodyField: in.body}))
		})
	}

	s.Run("no JSON body", func() {
		s.Empty(bodyExample(&client.OperationMeta{}))
	})
}

// TestOperations checks the bodies of the real operations. That they pass the check of their operation is tested with
// the whole line, in cmd/internal/compose.
func (s *ExampleSuite) TestOperations() {
	s.Run("only an operation with a JSON body has one, and it is not empty", func() {
		for id, create := range client.Bindings() {
			b := binding(create())
			operation := describe(&b)

			s.Equal(operation.Body == port.BodyJSON, operation.BodyExample != "", id)
			s.NotEqual("{}", operation.BodyExample, id)
		}
	})

	s.Run("an enum shows the example of the spec only if it is one of its values", func() {
		for id, want := range map[string]string{
			"storeRule":       `"triggers":[{"type":"from_account_starts",`,
			"storeRecurrence": `"repetitions":[{"moment":"3","type":"weekly"}]`,
			"storeAttachment": `"attachable_type":"Bill"`,
		} {
			b := binding(client.Bindings()[id]())
			s.Contains(describe(&b).BodyExample, want)
		}
		b := binding(client.Bindings()["storeRule"]())
		s.Contains(describe(&b).BodyExample, `"actions":[{"type":"set_category",`)
	})

	s.Run("a change of an object has placeholders for its values", func() {
		for id, want := range map[string]string{
			"updateUser":                       `{"blocked":"<blocked>","email":"<email>","role":"<role>"}`,
			"setConfiguration":                 `{"value":null}`,
			"updateAccount":                    `{"name":"<name>"}`,
			"updateTransaction":                `{"group_title":"<group_title>"}`,
			"storeBudgetLimit":                 `{"amount":"<amount>","end":"2026-01-31","start":"2026-01-01"}`,
			"storeCurrencyExchangeRatesByPair": `{"2026-01-31":"<rate>"}`,
			"storeCurrencyExchangeRatesByDate": `{"from":"<from>","rates":{"GBP":"<rate>"}}`,
		} {
			b := binding(client.Bindings()[id]())

			s.JSONEq(want, describe(&b).BodyExample, id)
		}
	})

	s.Run("a new preference does not replace a real one", func() {
		b := binding(client.Bindings()["storePreference"]())

		s.JSONEq(`{"data":false,"name":"<name>"}`, describe(&b).BodyExample)
	})
}

func TestExample(t *testing.T) {
	suite.Run(t, new(ExampleSuite))
}
