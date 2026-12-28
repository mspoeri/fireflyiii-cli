package handler

import (
	"encoding/json"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// exampleLine returns an envelope as [parseEnvelope] reads it, with the parts that the operation uses. Its values are
// the examples of the operation. If confirm is set, the operation deletes data in bulk: a parameter with limited values
// is then a placeholder, which is refused, because a copied line must not delete anything.
func exampleLine(operation *port.FireflyOperation, confirm bool) string {
	var query, parts []string
	path := make([]string, 0, len(operation.Args))
	for _, arg := range operation.Args {
		path = append(path, member(arg.Name, quoted(arg.Example)))
	}
	for i := range operation.Params {
		param := operation.Params[i]
		if param.Example == "" {
			continue
		}
		if confirm && len(param.Enum) > 0 {
			param.Example = "<" + param.Name + ">"
		}
		query = append(query, member(param.Name, exampleValue(&param)))
	}
	if len(path) > 0 {
		parts = append(parts, member("path", object(path)))
	}
	if len(query) > 0 {
		parts = append(parts, member("query", object(query)))
	}
	if operation.BodyExample != "" {
		parts = append(parts, member("body", operation.BodyExample))
	}

	return object(parts)
}

// exampleValue returns the example of param as JSON. A placeholder is a text, whatever the parameter takes.
func exampleValue(param *port.FireflyParam) string {
	value := param.Example
	if param.Kind == port.ValueString || !json.Valid([]byte(value)) {
		value = quoted(value)
	}
	if param.List {
		return "[" + value + "]"
	}

	return value
}

func object(members []string) string { return "{" + strings.Join(members, ",") + "}" }

func member(name, value string) string { return quoted(name) + ":" + value }

// quoted returns text as a JSON string.
func quoted(text string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(text); err != nil {
		return `""` // not reachable: every string can be encoded
	}

	return strings.TrimSpace(b.String())
}
