package firefly

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// checkBody checks that data is a JSON value of the generated type t. All unknown fields are reported together; without
// any, all missing fields of required are, then the first value of a wrong JSON type, then the first invalid enum
// value, then the first invalid ID, and then the first date whose day does not exist. required holds the fields whose
// values are lost without an error when they are absent. The required lists of the spec are not enforced, because
// several are wrong; the server enforces its own.
func checkBody(data []byte, t reflect.Type, required []string) error {
	// The handler has checked the text and says what is wrong with it. The walk would panic on input that nobody checked.
	if !json.Valid(data) {
		return &port.InvalidRequestError{Reason: "not exactly one JSON value"}
	}
	raw := json.RawMessage(bytes.TrimSpace(data))

	var c bodyCheck
	if isNull(raw) {
		c.wrongType(rootPath, t, raw)
	} else {
		c.value(rootPath, noName, raw, t)
	}
	missing := missingFields(raw, required)
	values := slices.Concat(c.types, c.enums, c.ids, c.days)

	switch {
	case len(c.unknown) > 0:
		slices.Sort(c.unknown)

		return &port.InvalidRequestError{Reason: "unknown fields: " + strings.Join(c.unknown, ", ")}
	case len(missing) > 0:
		return &port.InvalidRequestError{
			Reason: "missing fields: " + strings.Join(missing, ", ") +
				"; without them Firefly III loses the current values",
		}
	case len(values) > 0:
		return &port.InvalidRequestError{Reason: values[0]}
	default:
		return nil
	}
}

// missingFields returns the names of required that the JSON object raw does not contain, in the order of required. A
// null counts as present. A value of another type has no missing fields, because its type is the mistake.
func missingFields(raw json.RawMessage, required []string) []string {
	if jsonTypeOf(raw) != wordObject {
		return nil
	}
	missing := slices.Clone(required)
	members(raw, func(key string, _ json.RawMessage) {
		missing = slices.DeleteFunc(missing, func(name string) bool { return name == key })
	})

	return missing
}

// rootPath is the path of the body itself.
const rootPath = ""

// noName is the field name of a value that no field holds: the body itself, and the values of a map with free keys.
const noName = ""

// JSON type names in error texts, next to those of the parameter values.
const (
	wordObject = "object"
	wordArray  = "array"
	wordNull   = "null"
)

// bodyCheck collects the findings of a walk through a JSON value along its Go type, in the order of the input.
type bodyCheck struct {
	unknown []string // paths of the fields the type does not have
	types   []string // values of a wrong JSON type
	enums   []string // values outside their enum
	ids     []string // values that are no ID, in a field for one
	days    []string // dates whose day does not exist
}

// value checks raw against t. name is the field that holds raw, directly or in a list. null passes everywhere below the
// root but for the field id: it is sent, and the server decides.
func (c *bodyCheck) value(path, name string, raw json.RawMessage, t reflect.Type) {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if isNull(raw) {
		c.id(path, invalidBodyNull(name))

		return
	}
	if isOpaque(t) {
		return
	}
	if jsonTypeOf(raw) != jsonTypeFor(t) {
		c.wrongType(path, t, raw)

		return
	}
	switch t.Kind() {
	case reflect.Struct:
		c.object(path, raw, t)
	case reflect.Map:
		// The spec cannot tell which keys are dates. The other keys are currency codes, which never look like one.
		members(raw, func(key string, value json.RawMessage) {
			c.day(fieldPath(path, key), key, reflect.TypeFor[client.Date]())
			c.value(fieldPath(path, key), noName, value, t.Elem())
		})
	case reflect.Slice:
		c.array(path, name, raw, t)
	default:
		c.scalar(path, name, raw, t)
	}
}

func (c *bodyCheck) object(path string, raw json.RawMessage, t reflect.Type) {
	members(raw, func(key string, value json.RawMessage) {
		for field := range t.Fields() {
			if jsonName(field) == key {
				c.value(fieldPath(path, key), key, value, field.Type)

				return
			}
		}
		c.unknown = append(c.unknown, fieldPath(path, key))
	})
}

func (c *bodyCheck) array(path, name string, raw json.RawMessage, t reflect.Type) {
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return // not reachable: raw is a valid array
	}
	for i, item := range items {
		c.value(itemPath(path, i), name, item, t.Elem())
	}
}

// scalar decodes a value of the right JSON type, which fails for numbers only: fractions and overflows of integers.
func (c *bodyCheck) scalar(path, name string, raw json.RawMessage, t reflect.Type) {
	target := reflect.New(t)
	if err := json.Unmarshal(raw, target.Interface()); err != nil {
		c.types = append(c.types, prefixed(path, fmt.Sprintf("expected %s, got number %s", kindWord(valueKind(t)), raw)))

		return
	}
	// The generated Valid is not used here: it takes the text "<nil>" for the null of the spec.
	value, allowed := fmt.Sprint(target.Elem()), enumValues(t)
	if len(allowed) > 0 && !slices.Contains(allowed, value) {
		c.enums = append(c.enums, prefixed(path, notInEnum(value, allowed)))
	}
	c.id(path, invalidBodyID(name, value))
	c.day(path, value, t)
}

func (c *bodyCheck) id(path, reason string) {
	if reason != "" {
		c.ids = append(c.ids, prefixed(path, reason))
	}
}

func (c *bodyCheck) day(path, value string, t reflect.Type) {
	if reason := missingDay(value, t); reason != "" {
		c.days = append(c.days, prefixed(path, reason))
	}
}

func (c *bodyCheck) wrongType(path string, t reflect.Type, raw json.RawMessage) {
	c.types = append(c.types, prefixed(path, "expected "+jsonTypeFor(t)+", got "+jsonTypeOf(raw)))
}

// members calls fn for every member of the JSON object raw, in input order, which a map would lose.
func members(raw json.RawMessage, fn func(key string, value json.RawMessage)) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil {
		return // not reachable: raw is a valid object
	}
	for dec.More() {
		token, err := dec.Token()
		key, ok := token.(string)
		var value json.RawMessage
		if err != nil || !ok || dec.Decode(&value) != nil {
			return // not reachable: raw is a valid object
		}
		fn(key, value)
	}
}

// isOpaque tells whether the walk stops at t: a union, which decodes itself, or any value.
func isOpaque(t reflect.Type) bool {
	return t.Kind() == reflect.Interface || reflect.PointerTo(t).Implements(reflect.TypeFor[json.Unmarshaler]())
}

func isNull(raw json.RawMessage) bool { return jsonTypeOf(raw) == wordNull }

// jsonTypeOf returns the JSON type name of a valid JSON value without leading whitespace.
func jsonTypeOf(raw json.RawMessage) string {
	switch raw[0] {
	case '{':
		return wordObject
	case '[':
		return wordArray
	case '"':
		return wordString
	case 't', 'f':
		return wordBoolean
	case 'n':
		return wordNull
	default:
		return wordNumber
	}
}

// jsonTypeFor returns the name of the JSON type that decodes into t.
func jsonTypeFor(t reflect.Type) string {
	switch t.Kind() {
	case reflect.Struct, reflect.Map:
		return wordObject
	case reflect.Slice:
		return wordArray
	case reflect.Bool:
		return wordBoolean
	case reflect.String:
		return wordString
	default:
		return wordNumber
	}
}

// jsonName returns the JSON name of a struct field, or an empty string if it has none.
func jsonName(field reflect.StructField) string {
	name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
	if name == "-" {
		return ""
	}

	return name
}

func fieldPath(path, key string) string {
	if path == rootPath {
		return key
	}

	return path + "." + key
}

func itemPath(path string, index int) string { return path + "[" + strconv.Itoa(index) + "]" }

func prefixed(path, reason string) string {
	if path == rootPath {
		return reason
	}

	return path + ": " + reason
}
