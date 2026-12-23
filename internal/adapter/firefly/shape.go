package firefly

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// shapeValue is the shape of every value without fields of its own.
const shapeValue = "true"

// bodyShape returns the fields that the body check accepts for the type t, as JSON text: an object has the shapes of
// its fields, sorted by name, an array has the shape of its items, and any other value is true. The latter includes
// maps, which take any key, and the values that the body check does not look into.
func bodyShape(t reflect.Type) string { return typeShape(t, nil) }

// typeShape returns the shape of t inside the types of open. A type inside itself is true, or the shape would not end.
func typeShape(t reflect.Type, open []reflect.Type) string {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if isOpaque(t) || slices.Contains(open, t) {
		return shapeValue
	}
	open = append(open, t)
	switch t.Kind() {
	case reflect.Struct:
		return structShape(t, open)
	case reflect.Slice:
		return "[" + typeShape(t.Elem(), open) + "]"
	default:
		return shapeValue
	}
}

func structShape(t reflect.Type, open []reflect.Type) string {
	shapes := map[string]string{}
	for field := range t.Fields() {
		if name := jsonName(field); name != "" {
			shapes[name] = typeShape(field.Type, open)
		}
	}
	members := make([]string, 0, len(shapes))
	for _, name := range slices.Sorted(maps.Keys(shapes)) {
		members = append(members, fmt.Sprintf("%q:%s", name, shapes[name]))
	}

	return "{" + strings.Join(members, ",") + "}"
}
