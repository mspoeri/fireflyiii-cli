//go:build unit

package firefly

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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
	for name, in := range map[string]struct {
		t    reflect.Type
		want string
	}{
		"scalars, sorted by name": {
			reflect.TypeFor[struct {
				Z string                 `json:"z"`
				A *int                   `json:"a,omitempty"`
				B bool                   `json:"b"`
				C *client.AttachableType `json:"c"`
				D string                 `json:"-"`
			}](), `{"a":true,"b":true,"c":true,"z":true}`,
		},
		"values that are not looked into": {
			reflect.TypeFor[struct {
				Any   any             `json:"any"`
				Map   map[string]any  `json:"map"`
				Raw   json.RawMessage `json:"raw"`
				Union *shapeUnion     `json:"union"`
			}](), `{"any":true,"map":true,"raw":true,"union":true}`,
		},
		"a list of objects": {
			reflect.TypeFor[struct {
				Items *[]shapeItem `json:"items"`
			}](), `{"items":[{"name":true}]}`,
		},
		"a list as the whole body":  {reflect.TypeFor[[]shapeItem](), `[{"name":true}]`},
		"a list of values":          {reflect.TypeFor[[]string](), `[true]`},
		"a map as the whole body":   {reflect.TypeFor[map[string]shapeItem](), `true`},
		"an object without a field": {reflect.TypeFor[struct{}](), `{}`},
		"a type inside itself, and one used twice": {
			reflect.TypeFor[shapeNode](),
			`{"children":[true],"item":{"name":true},"next":true,"other":{"name":true}}`,
		},
	} {
		s.Run(name, func() {
			s.Equal(in.want, bodyShape(in.t))
		})
	}
}

// TestOperations checks the shapes of the real operations against the fields of the help and the body check.
func (s *ShapeSuite) TestOperations() {
	count := 0
	for id, create := range client.Bindings() {
		b := binding(create())
		operation := describe(&b)
		if operation.Body != port.BodyJSON {
			s.Empty(operation.BodyShape, id)

			continue
		}
		count++
		var shape any
		s.Require().NoError(json.Unmarshal([]byte(operation.BodyShape), &shape), id)
		if fields, ok := shape.(map[string]any); ok {
			s.Equal(operation.BodyFields, slices.Sorted(maps.Keys(fields)), id)
		} else {
			s.Equal(true, shape, id)
			s.Empty(operation.BodyFields, id)
		}
	}
	s.Positive(count)
}

// TestBodyCheck compares the shapes with the body check at every depth. A failure after a change of the spec can mean a
// type that the shape cuts short with true although the check looks into it: a type inside itself or a map of objects.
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
	var shape any
	s.Require().NoError(json.Unmarshal([]byte(bodyShape(t)), &shape))

	return shapeMismatches(t, shape, rootPath, "%s")
}

// shapeMismatches walks the shape at path. The format body puts a value at that path into a whole body.
func shapeMismatches(t reflect.Type, shape any, path, body string) []string {
	const unknown = "no such field"
	check := func(value string) error { return checkBody(fmt.Appendf(nil, body, value), t, nil) }
	var found []string
	switch shape := shape.(type) {
	case map[string]any:
		fields := make([]string, 0, len(shape)+1)
		for name, inner := range shape {
			fields = append(fields, fmt.Sprintf("%q:null", name))
			found = append(found, shapeMismatches(t, inner, fieldPath(path, name),
				fmt.Sprintf(body, fmt.Sprintf("{%q:%%s}", name)))...)
		}
		if err := check("{" + strings.Join(fields, ",") + "}"); err != nil {
			found = append(found, fmt.Sprintf("the printed fields of %q: %v", path, err))
		}
		fields = append(fields, fmt.Sprintf("%q:null", unknown))
		want := &port.InvalidRequestError{Reason: "unknown fields: " + fieldPath(path, unknown)}
		if err := check("{" + strings.Join(fields, ",") + "}"); err == nil || err.Error() != want.Error() {
			found = append(found, fmt.Sprintf("an unknown field in %q: %v", path, err))
		}
	case []any:
		for _, inner := range shape {
			found = append(found, shapeMismatches(t, inner, itemPath(path, 0), fmt.Sprintf(body, "[%s]"))...)
		}
	default:
		for _, probe := range []string{`{"zz":{"zz":null}}`, `[{"zz":null}]`, `{"zz":[{"zz":null}]}`} {
			var invalid *port.InvalidRequestError
			if errors.As(check(probe), &invalid) && strings.HasPrefix(invalid.Reason, "unknown fields") {
				found = append(found, fmt.Sprintf("true at %q: %v", path, invalid))

				break
			}
		}
	}

	return found
}

func TestShape(t *testing.T) {
	suite.Run(t, new(ShapeSuite))
}
