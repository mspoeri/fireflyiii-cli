//go:build unit

package firefly

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

type ShapeSuite struct {
	suite.Suite
}

type (
	shapeItem struct {
		Name *string `json:"name,omitempty"`
	}
	shapeNode struct {
		Children []shapeNode `json:"children"`
		Next     *shapeNode  `json:"next"`
		Item     shapeItem   `json:"item"`
		Other    *shapeItem  `json:"other"`
	}
	shapeUnion struct{ union []byte }
)

func (u *shapeUnion) UnmarshalJSON(data []byte) error {
	u.union = data

	return nil
}

func (s *ShapeSuite) TestTypes() {
	name := port.FireflyField{Name: "name", Kind: port.ValueString}
	directions := []string{"credit", "debit"}
	object := func(fields ...port.FireflyField) port.FireflyField {
		return port.FireflyField{Kind: port.ValueObject, Fields: fields}
	}
	for title, in := range map[string]struct {
		t    reflect.Type
		want port.FireflyField
	}{
		"scalars, sorted by name": {
			reflect.TypeFor[struct {
				Z string      `json:"z"`
				A *int        `json:"a,omitempty"`
				B bool        `json:"b"`
				C client.Date `json:"c"`
				D string      `json:"-"`
				N float64     `json:"n"`
			}](), object(
				port.FireflyField{Name: "a", Kind: port.ValueInteger}, port.FireflyField{Name: "b", Kind: port.ValueBoolean},
				port.FireflyField{Name: "c", Kind: port.ValueString}, port.FireflyField{Name: "n", Kind: port.ValueNumber},
				port.FireflyField{Name: "z", Kind: port.ValueString},
			),
		},
		"enums, without the null of the spec": {
			reflect.TypeFor[struct {
				Direction *client.LiabilityDirectionProperty `json:"direction"`
				Default   *client.CurrencyUpdateDefault      `json:"default,omitempty"`
			}](), object(
				port.FireflyField{Name: "default", Kind: port.ValueBoolean, Enum: []string{"true"}},
				port.FireflyField{Name: "direction", Kind: port.ValueString, Enum: directions},
			),
		},
		"values that are not looked into": {
			reflect.TypeFor[struct {
				Any   any             `json:"any"`
				Map   map[string]any  `json:"map"`
				Raw   json.RawMessage `json:"raw"`
				Union *shapeUnion     `json:"union"`
			}](), object(
				port.FireflyField{Name: "any", Kind: port.ValueAny}, port.FireflyField{Name: "map", Kind: port.ValueAny},
				port.FireflyField{Name: "raw", Kind: port.ValueAny}, port.FireflyField{Name: "union", Kind: port.ValueAny},
			),
		},
		"a list of objects": {
			reflect.TypeFor[struct {
				Items *[]shapeItem `json:"items"`
			}](), object(port.FireflyField{
				Name: "items", Kind: port.ValueObject, List: true, Fields: []port.FireflyField{name},
			}),
		},
		"a list of values": {reflect.TypeFor[[]string](), port.FireflyField{Kind: port.ValueString, List: true}},
		"a list of enum values": {
			reflect.TypeFor[[]client.LiabilityDirectionProperty](),
			port.FireflyField{Kind: port.ValueString, List: true, Enum: directions},
		},
		"a list of lists": {reflect.TypeFor[[][]string](), port.FireflyField{Kind: port.ValueAny, List: true}},
		"a map":           {reflect.TypeFor[map[string]shapeItem](), port.FireflyField{Kind: port.ValueAny}},
		"a type inside itself, and one used twice": {
			reflect.TypeFor[shapeNode](), object(
				port.FireflyField{Name: "children", Kind: port.ValueAny, List: true},
				port.FireflyField{Name: "item", Kind: port.ValueObject, Fields: []port.FireflyField{name}},
				port.FireflyField{Name: "next", Kind: port.ValueAny},
				port.FireflyField{Name: "other", Kind: port.ValueObject, Fields: []port.FireflyField{name}},
			),
		},
	} {
		s.Run(title, func() {
			s.Equal(in.want, typeShape(in.t, http.MethodPut, nil))
		})
	}
}

// requiredPaths returns the paths of all required fields, for example "list[].name".
func requiredPaths(path string, fields []port.FireflyField) []string {
	var paths []string
	for _, field := range fields {
		inner := fieldPath(path, field.Name)
		if field.Required {
			paths = append(paths, inner)
		}
		if field.List {
			inner += "[]"
		}
		paths = append(paths, requiredPaths(inner, field.Fields)...)
	}

	return paths
}

func (s *ShapeSuite) TestRequired() {
	type item struct {
		Name string  `json:"name"`
		Note *string `json:"note,omitempty"`
	}
	type body struct {
		Enum     client.LiabilityDirectionProperty `json:"enum"`
		List     []item                            `json:"list"`
		Map      map[string]string                 `json:"map"`
		Nullable *string                           `json:"nullable"`
		Object   item                              `json:"object"`
		Omitted  string                            `json:"omitted,omitempty"`
		Optional *string                           `json:"optional,omitempty"`
		Text     string                            `json:"text"`
		Union    shapeUnion                        `json:"union"`
	}

	s.Run("in a POST, fields that are neither optional nor nullable, at every level", func() {
		s.Equal([]string{"enum", "list", "list[].name", "map", "object", "object.name", "text", "union"},
			requiredPaths(rootPath, typeShape(reflect.TypeFor[body](), http.MethodPost, nil).Fields))
	})

	s.Run("in other methods, none", func() {
		for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
			s.Empty(requiredPaths(rootPath, typeShape(reflect.TypeFor[body](), method, nil).Fields), method)
		}
	})

	s.Run("in an update, the fields that the overlay requires, at the top only", func() {
		b := binding{Body: new(shapeNode)}
		b.Meta.Method, b.Meta.BodyRequired = http.MethodPut, []string{"name", "next"}

		s.Equal([]string{"next"}, requiredPaths(rootPath, bodyFields(&b)))
	})

	s.Run("generated types", func() {
		for name, in := range map[string]struct {
			id, field string
			want      bool
		}{
			"required":                {"storeCategory", "name", true},
			"not in an update":        {"updateCategory", "name", false},
			"required and nullable":   {"storeRecurrence", "repeat_until", false},
			"required and write-only": {"storeTransactionLink", "link_type_id", false},
			"required in some cases":  {"storeRule", "rule_group_id", false},
			"required by the overlay": {"updateUser", "role", true},
			"required by both":        {"storePreference", "data", true},
		} {
			s.Run(name, func() {
				b := binding(client.Bindings()[in.id]())

				s.Equal(in.want, slices.Contains(requiredPaths(rootPath, bodyFields(&b)), in.field))
			})
		}
	})
}

// TestStoreRequired lists the required fields of new entries. They come from the spec, so a new version of it can add a
// field that Firefly III does not always need. If this test fails, send a request without the field. If the server
// then stores a valid entry, the field belongs into sometimesRequired, otherwise into this list.
func (s *ShapeSuite) TestStoreRequired() {
	for id, want := range map[string][]string{
		"storeAccount":                     {"name", "type"},
		"storeAttachment":                  {"attachable_id", "attachable_type", "filename"},
		"storeBudgetLimit":                 {"amount", "end", "start"},
		"storeCategory":                    {"name"},
		"storeCurrencyExchangeRatesByDate": {"from", "rates"},
		"storePreference":                  {"data", "name"},
		"storeRecurrence": {
			"first_date", "repetitions", "repetitions[].type", "title", "transactions", "transactions[].amount",
			"transactions[].description", "type",
		},
		"storeRule":        {"actions", "actions[].type", "title", "trigger", "triggers", "triggers[].type"},
		"storeTransaction": {"transactions", "transactions[].amount", "transactions[].date", "transactions[].type"},
		"storeWebhook":     {"title", "url"},
	} {
		s.Run(id, func() {
			b := binding(client.Bindings()[id]())

			s.Equal(want, requiredPaths(rootPath, bodyFields(&b)))
		})
	}
}

// TestSometimesRequired fails for an entry that has no effect: after a change of the spec, the field may be gone,
// optional or in a type that no POST sends. Remove the entry then.
func (s *ShapeSuite) TestSometimesRequired() {
	s.Run("every entry is a field that would be marked without it", func() {
		marked := map[reflect.Type][]string{}
		for _, create := range client.Bindings() {
			b := binding(create())
			if b.Meta.Method == http.MethodPost && b.Body != nil {
				collectRequired(reflect.TypeOf(b.Body).Elem(), marked)
			}
		}
		s.Require().NotEmpty(sometimesRequired())
		for t, fields := range sometimesRequired() {
			s.NotEmpty(fields, t)
			s.Subset(marked[t], fields, t)
		}
	})

	s.Run("the entry leaves out its field only", func() {
		s.Equal([]string{"type"},
			requiredPaths(rootPath, typeShape(reflect.TypeFor[client.RecurrenceRepetitionStore](), http.MethodPost, nil).Fields))
	})
}

// collectRequired adds the fields without a structure of their own that the spec requires in t and the types inside it.
func collectRequired(t reflect.Type, found map[reflect.Type][]string) {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		t = t.Elem()
	}
	if _, seen := found[t]; seen || t.Kind() != reflect.Struct || isOpaque(t) {
		return
	}
	found[t] = []string{}
	for field := range t.Fields() {
		collectRequired(field.Type, found)
		if kind := field.Type.Kind(); requiredInSpec(field) && kind != reflect.Struct && kind != reflect.Slice {
			found[t] = append(found[t], jsonName(field))
		}
	}
}

// TestOperations checks that the port can describe every body: an object with known fields or one with free keys. Any
// other type of body, such as a list, needs a field of its own in the port.
func (s *ShapeSuite) TestOperations() {
	count := 0
	for id, create := range client.Bindings() {
		b := binding(create())
		operation := describe(&b)
		if operation.Body != port.BodyJSON {
			s.Empty(operation.BodyFields, id)

			continue
		}
		count++
		kind := reflect.TypeOf(b.Body).Elem().Kind()
		s.Contains([]reflect.Kind{reflect.Struct, reflect.Map}, kind, id)
		s.Equal(kind == reflect.Struct, len(operation.BodyFields) > 0, id)
	}
	s.Positive(count)
}

// TestBodyCheck compares the shapes with the body check at every depth. A failure after a change of the spec can mean a
// type that the shape cuts short as any although the check looks into it: a type inside itself or a map of objects.
func (s *ShapeSuite) TestBodyCheck() {
	s.Run("the real operations", func() {
		count := 0
		for id, create := range client.Bindings() {
			b := binding(create())
			if describe(&b).Body != port.BodyJSON {
				continue
			}
			count++
			s.Empty(s.mismatches(reflect.TypeOf(b.Body).Elem()), id)
		}
		s.Positive(count)
	})

	s.Run("types that are cut short are found", func() {
		s.Len(s.mismatches(reflect.TypeFor[shapeNode]()), 2, "children and next")
		s.Len(s.mismatches(reflect.TypeFor[map[string]shapeItem]()), 1)
		s.Len(s.mismatches(reflect.TypeFor[struct {
			Lists map[string][]shapeItem `json:"lists"`
			Items []map[string]shapeItem `json:"items"`
			Plain map[string]string      `json:"plain"`
		}]()), 2, "lists and items")
	})
}

// mismatches returns the differences between the shape of t and the body check of t.
func (s *ShapeSuite) mismatches(t reflect.Type) []string {
	s.T().Helper()

	return shapeMismatches(t, typeShape(t, http.MethodPut, nil), rootPath, "%s")
}

// shapeMismatches walks the shape at path. The format body puts a value at that path into a whole body.
func shapeMismatches(t reflect.Type, shape port.FireflyField, path, body string) []string {
	const unknown = "no such field"
	check := func(value string) error { return checkBody(fmt.Appendf(nil, body, value), t, nil) }
	if shape.List {
		path, body = itemPath(path, 0), fmt.Sprintf(body, "[%s]")
	}
	var found []string
	if shape.Kind != port.ValueObject {
		for _, probe := range []string{`{"zz":{"zz":null}}`, `[{"zz":null}]`, `{"zz":[{"zz":null}]}`} {
			var invalid *port.InvalidRequestError
			if errors.As(check(probe), &invalid) && strings.HasPrefix(invalid.Reason, "unknown fields") {
				return []string{fmt.Sprintf("no fields at %q: %v", path, invalid)}
			}
		}

		return nil
	}
	fields := make([]string, 0, len(shape.Fields)+1)
	for _, inner := range shape.Fields {
		value := "null"
		if inner.Name == ownID { // the only field that refuses null
			value = `"0"`
		}
		fields = append(fields, fmt.Sprintf("%q:%s", inner.Name, value))
		found = append(found, shapeMismatches(t, inner, fieldPath(path, inner.Name),
			fmt.Sprintf(body, fmt.Sprintf("{%q:%%s}", inner.Name)))...)
	}
	if err := check("{" + strings.Join(fields, ",") + "}"); err != nil {
		found = append(found, fmt.Sprintf("the described fields of %q: %v", path, err))
	}
	fields = append(fields, fmt.Sprintf("%q:null", unknown))
	want := &port.InvalidRequestError{Reason: "unknown fields: " + fieldPath(path, unknown)}
	if err := check("{" + strings.Join(fields, ",") + "}"); err == nil || err.Error() != want.Error() {
		found = append(found, fmt.Sprintf("an unknown field in %q: %v", path, err))
	}

	return found
}

func TestShape(t *testing.T) {
	suite.Run(t, new(ShapeSuite))
}
