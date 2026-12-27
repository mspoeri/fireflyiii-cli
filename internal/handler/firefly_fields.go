package handler

import (
	"fmt"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// fieldNames returns the names of the fields, in their order.
func fieldNames(fields []port.FireflyField) []string {
	names := make([]string, 0, len(fields))
	for i := range fields {
		names = append(names, fields[i].Name)
	}

	return names
}

// bodyShape returns the output of --print-fields for the fields of a body, as JSON text: an object has the shapes of
// its fields, a list has the shape of its items, and any other value is a text that describes it, see [valueText].
func bodyShape(fields []port.FireflyField) string {
	if len(fields) == 0 {
		return valueText(&port.FireflyField{Kind: port.ValueAny})
	}

	return objectShape(fields)
}

func objectShape(fields []port.FireflyField) string {
	members := make([]string, 0, len(fields))
	for i := range fields {
		members = append(members, fmt.Sprintf("%q:%s", fields[i].Name, fieldShape(&fields[i])))
	}

	return "{" + strings.Join(members, ",") + "}"
}

func fieldShape(field *port.FireflyField) string {
	var shape string
	if field.Kind == port.ValueObject {
		shape = objectShape(field.Fields)
	} else {
		shape = valueText(field)
	}
	if field.List {
		shape = "[" + shape + "]"
	}

	return shape
}

// valueText returns the JSON text for a value without fields of its own, for example
// "string, required, one of: a, b". The items of a list are not required, whatever holds for the list.
func valueText(field *port.FireflyField) string {
	text := typeWord(field.Kind)
	if field.Required && !field.List {
		text += ", required"
	}
	if len(field.Enum) > 0 {
		text += ", one of: " + strings.Join(field.Enum, ", ")
	}

	return fmt.Sprintf("%q", text)
}
