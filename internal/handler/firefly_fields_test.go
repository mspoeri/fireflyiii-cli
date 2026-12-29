//go:build unit

package handler_test

import (
	"cmp"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/handler"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// FieldsSuite covers the output of --print-fields.
type FieldsSuite struct {
	suite.Suite
}

func (s *FieldsSuite) shape(fields ...port.FireflyField) string {
	s.T().Helper()
	specs := handler.FireflySpecs([]port.FireflyOperation{
		{ID: "storeAccount", Resource: "accounts", Body: port.BodyJSON, BodyFields: fields},
	})
	s.Require().Len(specs, 1)
	s.True(json.Valid([]byte(specs[0].BodyShape)), specs[0].BodyShape)

	return specs[0].BodyShape
}

func (s *FieldsSuite) TestShape() {
	enum := []string{"a", "b"}
	item := []port.FireflyField{{Name: "x", Kind: port.ValueString, Required: true}, {Name: "y", Kind: port.ValueInteger}}
	for name, in := range map[string]struct {
		field port.FireflyField
		want  string
	}{
		"text":                {port.FireflyField{}, `"string"`},
		"integer":             {port.FireflyField{Kind: port.ValueInteger}, `"integer"`},
		"number":              {port.FireflyField{Kind: port.ValueNumber}, `"number"`},
		"boolean":             {port.FireflyField{Kind: port.ValueBoolean}, `"boolean"`},
		"any value":           {port.FireflyField{Kind: port.ValueAny}, `"any"`},
		"required":            {port.FireflyField{Kind: port.ValueAny, Required: true}, `"any, required"`},
		"enum":                {port.FireflyField{Enum: enum}, `"string, one of: a, b"`},
		"required enum":       {port.FireflyField{Enum: enum, Required: true}, `"string, required, one of: a, b"`},
		"list":                {port.FireflyField{List: true}, `["string"]`},
		"required list":       {port.FireflyField{List: true, Required: true}, `["string"]`},
		"required list, enum": {port.FireflyField{List: true, Required: true, Enum: enum}, `["string, one of: a, b"]`},
		"object": {
			port.FireflyField{Kind: port.ValueObject, Required: true, Fields: item}, `{"x":"string, required","y":"integer"}`,
		},
		"list of objects": {
			port.FireflyField{Kind: port.ValueObject, List: true, Fields: item}, `[{"x":"string, required","y":"integer"}]`,
		},
		"object without a field": {port.FireflyField{Kind: port.ValueObject}, `{}`},
	} {
		s.Run(name, func() {
			in.field.Name = "f"
			in.field.Kind = cmp.Or(in.field.Kind, port.ValueString)
			want := `{"f":` + in.want + `}`

			s.Equal(want, s.shape(in.field))
		})
	}

	for name, in := range map[string]struct {
		fields []port.FireflyField
		want   string
	}{
		"the fields keep their order": {
			[]port.FireflyField{{Name: "b", Kind: port.ValueString}, {Name: "a", Kind: port.ValueString}},
			`{"b":"string","a":"string"}`,
		},
		"a body with free keys": {nil, `"any"`},
	} {
		s.Run(name, func() {
			s.Equal(in.want, s.shape(in.fields...))
		})
	}

	s.Run("an operation without a JSON body has none", func() {
		specs := handler.FireflySpecs([]port.FireflyOperation{
			{ID: "uploadAttachment", Resource: "attachments", Body: port.BodyBinary},
		})

		s.Empty(specs[0].BodyShape)
		s.Empty(specs[0].BodyFields)
	})
}

func TestFields(t *testing.T) {
	suite.Run(t, new(FieldsSuite))
}
