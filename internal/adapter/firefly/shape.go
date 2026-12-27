package firefly

import (
	"cmp"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// bodyFields returns the fields that the body check accepts for the type of a body, sorted by name; none for a map,
// which takes any key.
func bodyFields(b *binding) []port.FireflyField {
	fields := typeShape(reflect.TypeOf(b.Body).Elem(), b.Meta.Method, nil).Fields
	for i := range fields {
		if slices.Contains(b.Meta.BodyRequired, fields[i].Name) {
			fields[i].Required = true
		}
	}

	return fields
}

// typeShape describes a value of the type t inside the types of open. The kind is [port.ValueAny] for maps, for the
// values that the body check does not look into, and for a type inside itself, or the description would not end.
func typeShape(t reflect.Type, method string, open []reflect.Type) port.FireflyField {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if isOpaque(t) || t.Kind() == reflect.Map || slices.Contains(open, t) {
		return port.FireflyField{Kind: port.ValueAny}
	}
	open = append(open, t)
	switch t.Kind() {
	case reflect.Struct:
		return port.FireflyField{Kind: port.ValueObject, Fields: structShape(t, method, open)}
	case reflect.Slice:
		item := typeShape(t.Elem(), method, open)
		if item.List {
			item = port.FireflyField{Kind: port.ValueAny} // no body has a list of lists
		}
		item.List = true

		return item
	default:
		return port.FireflyField{Kind: valueKind(t), Enum: enumValues(t)}
	}
}

func structShape(t reflect.Type, method string, open []reflect.Type) []port.FireflyField {
	fields := make([]port.FireflyField, 0, t.NumField())
	for field := range t.Fields() {
		if name := jsonName(field); name != "" {
			shape := typeShape(field.Type, method, open)
			shape.Name, shape.Required = name, isRequired(t, field, method)
			fields = append(fields, shape)
		}
	}
	slices.SortFunc(fields, func(a, b port.FireflyField) int { return cmp.Compare(a.Name, b.Name) })

	return fields
}

// isRequired tells whether a field of the object type t counts as required by the spec. Only a POST needs whole
// objects; an update sends the fields that change, whatever the spec requires. [bodyFields] adds the fields that the
// overlay requires.
func isRequired(t reflect.Type, field reflect.StructField, method string) bool {
	return method == http.MethodPost && requiredInSpec(field) && !slices.Contains(sometimesRequired()[t], jsonName(field))
}

// requiredInSpec tells whether the generated field is required. The generator writes a field as a pointer or with
// omitempty if it is optional, nullable, read-only or write-only.
func requiredInSpec(field reflect.StructField) bool {
	_, options, _ := strings.Cut(field.Tag.Get("json"), ",")

	return field.Type.Kind() != reflect.Pointer && !slices.Contains(strings.Split(options, ","), "omitempty")
}

// sometimesRequired returns, by object type, the JSON names of the fields that the spec always requires, but Firefly
// III only in some cases. They do not count as required, or users would send values that they do not need.
func sometimesRequired() map[reflect.Type][]string {
	return map[reflect.Type][]string{
		// A daily repetition has no moment.
		reflect.TypeFor[client.RecurrenceRepetitionStore](): {"moment"},
		// Without its source, a deposit comes from the cash account; without its destination, a withdrawal goes there.
		reflect.TypeFor[client.RecurrenceTransactionStore](): {"source_id", "destination_id"},
		// rule_group_title can name the group instead.
		reflect.TypeFor[client.RuleStore](): {"rule_group_id"},
		// Triggers such as has_no_category need no value.
		reflect.TypeFor[client.RuleTriggerStore](): {"value"},
		// It is enough if another split has a description.
		reflect.TypeFor[client.TransactionSplitStore](): {"description"},
	}
}
