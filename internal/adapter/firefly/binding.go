package firefly

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/oapi-codegen/runtime"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

var errMissingArgs = errors.New("wrong number of path values")

// binding adds the parsing of path and query values to the generated values of one call.
type binding client.Binding

func (b *binding) meta() *operationMeta { return (*operationMeta)(&b.Meta) }

// bindPath parses the path values into their typed variables, in path order.
func (b *binding) bindPath(values []string) error {
	if len(values) != len(b.Path) {
		return fmt.Errorf("%w: %s takes %d, got %d", errMissingArgs, b.Meta.ID, len(b.Path), len(values))
	}
	for i, value := range values {
		name := b.Meta.Args[i].Name
		if isPathID(name) {
			if reason := invalidPathID(value); reason != "" {
				return &port.InvalidRequestError{Arg: name, Reason: reason}
			}
		}
		// An empty or dot segment would address another resource: "tags/." is the list of tags.
		if value == "" || value == "." || value == ".." {
			return &port.InvalidRequestError{Arg: name, Reason: fmt.Sprintf("invalid value %q", value)}
		}
		if reason := invalidDate(value, reflect.TypeOf(b.Path[i]).Elem()); reason != "" {
			return &port.InvalidRequestError{Arg: name, Reason: reason}
		}
		err := runtime.BindStyledParameterWithOptions("simple", name, value, b.Path[i],
			runtime.BindStyledParameterOptions{ValueIsUnescaped: true, Required: true})
		if err != nil {
			return &port.InvalidRequestError{
				Arg: name, Reason: wrongType(value, valueKind(reflect.TypeOf(b.Path[i]).Elem())),
			}
		}
	}

	return nil
}

// The names of the query parameters for the two days of a period.
const (
	paramStart = "start"
	paramEnd   = "end"
)

// bindQuery parses the query values into the Params struct: first the names and the presence of the required
// parameters, then the values in spec order, and then [checkQueryContent]. A parameter that is not given gets its value
// from queryDefault, if it has one.
func (b *binding) bindQuery(query map[string][]string) error {
	if err := b.checkQueryNames(query); err != nil {
		return err
	}
	for _, param := range b.Meta.Query {
		values, given := query[param.Name]
		if !given {
			value := b.meta().queryDefault(param.Name)
			if value == "" {
				continue
			}
			values = []string{value}
		}
		if len(values) == 0 {
			return &port.InvalidRequestError{
				Param: param.Name, Reason: "empty list; leave the key out to send no filter",
			}
		}
		if err := b.bindParam(param, values); err != nil {
			return err
		}
	}

	return checkQueryContent(b.Meta.ID, query)
}

// reversedPeriod refuses a start later than the end. Some lists of Firefly III 6.7.25 swap the two dates, others return
// nothing. Both values are bound, so each one is a day YYYY-MM-DD, and their texts sort like the days.
func reversedPeriod(query map[string][]string) error {
	start, end := strings.Join(query[paramStart], ""), strings.Join(query[paramEnd], "")
	if end == "" || start <= end {
		return nil
	}

	return &port.InvalidRequestError{Param: paramStart, Reason: start + " is later than the end " + end}
}

func (b *binding) checkQueryNames(query map[string][]string) error {
	var unknown, missing []string
	for name := range query {
		if !slices.ContainsFunc(b.Meta.Query, func(p client.QueryMeta) bool { return p.Name == name }) {
			unknown = append(unknown, name)
		}
	}
	for _, param := range b.Meta.Query {
		if param.Required && len(query[param.Name]) == 0 {
			missing = append(missing, param.Name)
		}
	}
	slices.Sort(unknown)
	switch {
	case len(unknown) > 0:
		return &port.InvalidRequestError{Reason: plural("unknown query parameter", unknown)}
	case len(missing) > 0:
		return &port.InvalidRequestError{Reason: plural("missing query parameter", missing)}
	default:
		return nil
	}
}

// bindParam parses the values one by one, so that an error names the value, and sets the field of the Params struct.
func (b *binding) bindParam(param client.QueryMeta, values []string) error {
	field := b.paramField(param.Name)
	elem, list := elemType(field.Type())
	switch {
	case list && !param.Explode:
		// The API reads one comma-separated value; repeated values and lists within a value mean the same.
		values = strings.Split(strings.Join(values, ","), ",")
	case !list && len(values) != 1:
		return &port.InvalidRequestError{
			Param: param.Name, Reason: fmt.Sprintf("expected one value, got %d", len(values)),
		}
	default: // the values are complete
	}
	parsed := reflect.MakeSlice(reflect.SliceOf(elem), 0, len(values))
	for _, value := range values {
		v, reason := parseValue(value, elem, param)
		if reason != "" {
			return &port.InvalidRequestError{Param: param.Name, Value: value, Reason: reason}
		}
		parsed = reflect.Append(parsed, v)
	}

	if field.Kind() == reflect.Pointer { // optional parameter
		field.Set(reflect.New(field.Type().Elem()))
		field = field.Elem()
	}
	if list {
		field.Set(parsed)
	} else {
		field.Set(parsed.Index(0))
	}

	return nil
}

// paramField returns the field of the Params struct for a query parameter. The generator writes the struct and the
// descriptor from the same spec entry, so the field exists.
func (b *binding) paramField(name string) reflect.Value {
	params := reflect.ValueOf(b.Params).Elem()
	for field, value := range params.Fields() {
		if tag, _, _ := strings.Cut(field.Tag.Get("form"), ","); tag == name {
			return value
		}
	}

	return reflect.Value{}
}

// parseValue returns a value of param as the type t, or the reason why it is none.
func parseValue(value string, t reflect.Type, param client.QueryMeta) (reflect.Value, string) {
	if strings.TrimSpace(value) == "" {
		return reflect.Value{}, emptyValue(param.Required)
	}
	if reason := invalidDate(value, t); reason != "" {
		return reflect.Value{}, reason
	}
	target := reflect.New(t)
	if err := runtime.BindStringToObject(value, target.Interface()); err != nil {
		return reflect.Value{}, wrongType(value, valueKind(t))
	}
	if reason := invalidQueryID(param.Name, value); reason != "" {
		return reflect.Value{}, reason
	}
	if checked, ok := reflect.TypeAssert[enum](target); ok && !checked.Valid() {
		return reflect.Value{}, notInEnum(value, param.Enum)
	}

	return target.Elem(), ""
}

// invalidDate returns the reason to refuse the path or query value as a t, or an empty string: t is [client.Date], and
// value is not an existing day YYYY-MM-DD. Firefly III would ignore some other values and read some as another day, for
// example 2026-01-0x as 2025-12-31. Bodies have only the check of missingDay.
func invalidDate(value string, t reflect.Type) string {
	if reason := missingDay(value, t); reason != "" {
		return reason
	}
	if t != reflect.TypeFor[client.Date]() {
		return ""
	}
	if _, err := time.Parse(time.DateOnly, value); err != nil {
		return fmt.Sprintf("invalid value %q, expected a date YYYY-MM-DD", value)
	}

	return ""
}

// dayForm matches a text that starts with a day in the form YYYY-MM-DD.
var dayForm = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(\D|$)`)

// missingDay returns the reason to refuse value as a t, or an empty string: t is [client.Date], and value starts with a
// day YYYY-MM-DD that does not exist. Firefly III would ignore 2026-13-01 and read 2026-02-30 as 2026-03-02, with or
// without a time. Any other form passes, because a body also takes a time, and the server reads "today" and more there.
// Spaces around the date do not count, because the server drops them.
func missingDay(value string, t reflect.Type) string {
	day := strings.TrimSpace(value)
	if t != reflect.TypeFor[client.Date]() || !dayForm.MatchString(day) {
		return ""
	}
	if _, err := time.Parse(time.DateOnly, day[:len(time.DateOnly)]); err != nil {
		return fmt.Sprintf("invalid value %q, this day does not exist", value)
	}

	return ""
}

// emptyValue returns the reason to refuse a query value that is empty or only spaces: Firefly III trims it and takes it
// as no value, so a filter would silently not apply.
func emptyValue(required bool) string {
	if required {
		return "empty value"
	}

	return "empty value; leave it out to send no filter"
}

// enum is implemented by every generated enum type.
type enum interface {
	Valid() bool
	Values() []string
}

// enumValues returns the values of the enum type t as text, sorted, or nothing if t is no enum.
func enumValues(t reflect.Type) []string {
	e, ok := reflect.TypeAssert[enum](reflect.Zero(t))
	if !ok {
		return nil
	}

	return slices.Sorted(slices.Values(e.Values()))
}

func notInEnum(value string, allowed []string) string {
	return fmt.Sprintf("invalid value %q, expected one of %s", value, strings.Join(allowed, ", "))
}

func wrongType(value string, kind port.ValueKind) string {
	return fmt.Sprintf("invalid value %q, expected %s", value, kind)
}

// elemType returns the type of a single value of a query field and whether the field takes a list.
func elemType(t reflect.Type) (reflect.Type, bool) {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Slice {
		return t.Elem(), true
	}

	return t, false
}

func valueKind(t reflect.Type) port.ValueKind {
	switch t.Kind() {
	case reflect.Int, reflect.Int32, reflect.Int64:
		return port.ValueInteger
	case reflect.Float32, reflect.Float64:
		return port.ValueNumber
	case reflect.Bool:
		return port.ValueBoolean
	default:
		return port.ValueString
	}
}

// plural returns the noun, with an s for several names, and the names.
func plural(noun string, names []string) string {
	if len(names) > 1 {
		noun += "s"
	}

	return noun + " " + strings.Join(names, ", ")
}
