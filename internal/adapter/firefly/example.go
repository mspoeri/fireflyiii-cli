package firefly

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// maxSample is the length up to which an example of the spec is used. Some are whole sentences.
const maxSample = 50

// unknownID is a valid ID that no object has: the server would have to count that far.
const unknownID = "999999999"

// noDay looks like a date, and the check of the operation refuses it.
const noDay = "0000-00-00"

// storePreferenceOperation replaces a preference that has the name already, see [exampleBody].
const storePreferenceOperation = "storePreference"

// setConfigurationOperation takes any value that is not empty, and turns a text into false or 0. For single_user_mode,
// that would let anybody register. It refuses null.
const setConfigurationOperation = "setConfiguration"

// rateField is the name for the value of an object with free keys. All of them hold exchange rates.
const rateField = "rate"

// datePattern matches the start of a date. Some dates have no format in the spec.
var datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

// argExample returns a value for a path argument. If the operation changes something, it is a placeholder that names no
// object, because a copied example would change a real one.
func argExample(arg client.ArgMeta, kind port.ValueKind, changes bool) string {
	field := client.FieldMeta{Name: arg.Name, Type: string(kind), Format: arg.Format, Sample: arg.Sample}
	if changes {
		return placeholder(arg.Name)
	}

	return exampleText(field)
}

// placeholder returns a value for the field called name that is the ID or the name of no object.
func placeholder(name string) string {
	if isID(name) {
		return unknownID
	}

	return "<" + name + ">"
}

// paramExample returns a value for a query parameter, for a list that of one item. If the operation changes something,
// an ID or a date is one that its check refuses: with any other, a copied example would book a transaction on that day,
// or run a rule on that account.
func paramExample(param client.QueryMeta, kind port.ValueKind, changes bool) string {
	field := client.FieldMeta{Name: param.Name, Type: string(kind), Format: param.Format, Sample: param.Sample}
	switch {
	case changes && isDate(field):
		return noDay
	case changes && isID(field.Name):
		return "<" + field.Name + ">"
	default:
		return exampleText(field)
	}
}

// keepExampleParams removes the examples of the parameters that an example of a call leaves out. It keeps the required
// ones, or one other if there are none. A start and an end go together, because most operations need both or none, and
// are the last choice.
func keepExampleParams(params []port.FireflyParam) {
	isPeriod := func(p port.FireflyParam) bool { return p.Name == paramStart || p.Name == paramEnd }
	keep := func(p port.FireflyParam) bool { return p.Required }
	if !slices.ContainsFunc(params, keep) {
		keep = isPeriod
		if i := slices.IndexFunc(params, func(p port.FireflyParam) bool { return !isPeriod(p) }); i >= 0 {
			keep = func(p port.FireflyParam) bool { return p.Name == params[i].Name }
		}
	}
	for i := range params {
		if !keep(params[i]) {
			params[i].Example = ""
		}
	}
}

// exampleText returns a value for a field without fields of its own, as text. It is the example of the spec, except
// where that one is long, a placeholder, or different from operation to operation.
func exampleText(field client.FieldMeta) string {
	switch {
	case isDate(field):
		return exampleDate(field.Name)
	case isID(field.Name):
		return "1"
	case field.Format == "json":
		return "{}"
	case field.Format == "email":
		return "user@example.com"
	case field.Sample == "" || field.Sample == field.Type || len(field.Sample) > maxSample:
		return exampleOfType(field.Type)
	default:
		return field.Sample
	}
}

// isDate tells whether the example has to be a date: by the example of the spec, or by the format without one. A field
// with the format can have other values too, and then the spec has one as its example.
func isDate(field client.FieldMeta) bool {
	return datePattern.MatchString(field.Sample) || field.Sample == "" && strings.HasPrefix(field.Format, "date")
}

// isID tells whether the name is that of an ID. Its example in the spec can be a sentence.
func isID(name string) bool { return isPathID(name) || isQueryID(name) || isBodyID(name) }

func exampleOfType(word string) string {
	switch word {
	case string(port.ValueInteger), string(port.ValueNumber):
		return "1"
	case string(port.ValueBoolean):
		return "false"
	default:
		return "text"
	}
}

// exampleDate returns a date for the field called name, so that a period does not end before it starts.
func exampleDate(name string) string {
	if name == paramStart {
		return "2026-01-01"
	}

	return "2026-01-31"
}

// bodyExample returns a small JSON body for an operation: the required fields of every object, or one other field if
// there are none. IDs are placeholders, as in [argExample]. If the operation has arguments, it changes the object that
// they name, and all values are placeholders: any other would be stored if somebody replaces only the arguments. It is
// empty without a JSON body. The server can ask for more, because the required lists of the spec are not complete.
func bodyExample(meta *client.OperationMeta) string {
	if meta.BodyField == nil {
		return ""
	}
	var text bytes.Buffer
	enc := json.NewEncoder(&text)
	enc.SetEscapeHTML(false)
	value := exampleValue(exampleBody(meta), len(meta.Args) > 0)
	if meta.ID == setConfigurationOperation {
		value = map[string]any{"value": nil}
	}
	if err := enc.Encode(value); err != nil {
		return "" // not reachable: a number is one in the spec, too
	}

	return strings.TrimSpace(text.String())
}

// exampleBody returns the body of an operation, with everything that its check requires.
func exampleBody(meta *client.OperationMeta) client.FieldMeta {
	body := *meta.BodyField
	body.Required = slices.Concat(body.Required, meta.BodyRequired)
	if meta.ID == storePreferenceOperation {
		body.Fields = slices.Clone(body.Fields)
		for i := range body.Fields {
			if field := &body.Fields[i]; field.Name == keyName {
				field.Sample = placeholder(field.Name)
			}
		}
	}

	return body
}

// exampleValue returns a value for field. If blank is set, every value in it is a placeholder, except for dates.
func exampleValue(field client.FieldMeta, blank bool) any {
	var value any
	switch {
	case field.Type == string(port.ValueObject):
		value = exampleObject(field, blank)
	case blank && !isDate(field) && !isID(field.Name):
		value = placeholder(field.Name)
	case field.Type == string(port.ValueString):
		value = fieldText(field)
	default:
		value = json.RawMessage(fieldText(field))
	}
	if field.List {
		return []any{value}
	}

	return value
}

func exampleObject(object client.FieldMeta, blank bool) map[string]any {
	values := map[string]any{}
	for _, field := range exampleFields(object) {
		key := field.Name
		if datePattern.MatchString(key) { // the key of a rate
			key = exampleDate(key)
		}
		if object.FreeKeys {
			field.Name = rateField
		}
		values[key] = exampleValue(field, blank)
	}

	return values
}

// fieldText returns a value for a field of a body without fields of its own.
func fieldText(field client.FieldMeta) string {
	if isID(field.Name) {
		return placeholder(field.Name)
	}

	return exampleText(field)
}

// exampleFields returns the required fields of an object, or one other field if there are none.
func exampleFields(object client.FieldMeta) []client.FieldMeta {
	var required []client.FieldMeta
	for _, field := range object.Fields {
		if slices.Contains(object.Required, field.Name) {
			required = append(required, field)
		}
	}
	if len(required) > 0 || len(object.Fields) == 0 {
		return required
	}

	return []client.FieldMeta{optionalField(object.Fields)}
}

// optionalField returns the field that shows best what a change looks like: a text for people. Lists are the last
// choice, because an update replaces the whole list.
func optionalField(fields []client.FieldMeta) client.FieldMeta {
	for _, name := range []string{keyName, "title", keyDescription, keyNotes} {
		if i := slices.IndexFunc(fields, func(f client.FieldMeta) bool { return f.Name == name }); i >= 0 {
			return fields[i]
		}
	}
	isText := func(f client.FieldMeta) bool { return f.Type == string(port.ValueString) && !f.List }
	if i := slices.IndexFunc(fields, isText); i >= 0 {
		return fields[i]
	}

	return fields[0]
}
