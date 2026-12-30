package firefly

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
)

// object is a JSON object that keeps the order of its members and the bytes of their values. A map would sort the
// members, and [json.Marshal] would write the values anew.
type object []member

type member struct {
	name  string
	value json.RawMessage
}

// parseObject returns the object in raw, and false if raw is not a JSON object.
func parseObject(raw json.RawMessage) (object, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return nil, false
	}
	var o object
	for dec.More() {
		token, err := dec.Token()
		name, ok := token.(string)
		if err != nil || !ok {
			return nil, false
		}
		var value json.RawMessage
		if dec.Decode(&value) != nil {
			return nil, false
		}
		o = append(o, member{name: name, value: value})
	}

	return o, true
}

// get returns the value of a member, or nil if there is none.
func (o object) get(name string) json.RawMessage {
	for _, m := range o {
		if m.name == name {
			return m.value
		}
	}

	return nil
}

// has tells whether a member has a value other than null.
func (o object) has(name string) bool {
	value := o.get(name)

	return value != nil && !isNull(value)
}

// object returns the object in a member, and false if there is none.
func (o object) object(name string) (object, bool) { return parseObject(o.get(name)) }

// integer returns the integer in a member, and false if there is none.
func (o object) integer(name string) (int, bool) {
	value, err := strconv.Atoi(string(o.get(name)))

	return value, err == nil
}

// text returns the string in a member, and false if there is none.
func (o object) text(name string) (string, bool) {
	var value *string
	if json.Unmarshal(o.get(name), &value) != nil || value == nil {
		return "", false
	}

	return *value, true
}

// texts returns the strings in several members, and false if one is missing.
func (o object) texts(names ...string) ([]string, bool) {
	values, complete := make([]string, 0, len(names)), true
	for _, name := range names {
		value, ok := o.text(name)
		values, complete = append(values, value), complete && ok
	}

	return values, complete
}

// with returns a copy of o in which the member has the value. A new member is the last one.
func (o object) with(name string, value json.RawMessage) object {
	changed := slices.Clone(o)
	for i := range changed {
		if changed[i].name == name {
			changed[i].value = value

			return changed
		}
	}

	return append(changed, member{name: name, value: value})
}

// without returns a copy of o that lacks the member.
func (o object) without(name string) object {
	return slices.DeleteFunc(slices.Clone(o), func(m member) bool { return m.name == name })
}

// encode returns o as JSON text.
func (o object) encode() json.RawMessage {
	members := make([]json.RawMessage, 0, len(o))
	for _, m := range o {
		// A string can always be encoded; the names of the API have no characters that change.
		name, err := json.Marshal(m.name)
		if err != nil {
			continue
		}
		members = append(members, slices.Concat(name, json.RawMessage(":"), m.value))
	}

	return enclose('{', members, '}')
}

// encodeArray returns the array of the items as JSON text.
func encodeArray(items []json.RawMessage) json.RawMessage { return enclose('[', items, ']') }

func enclose(start byte, parts []json.RawMessage, end byte) json.RawMessage {
	size := len(parts) + 2
	for _, part := range parts {
		size += len(part)
	}
	text := append(make(json.RawMessage, 0, size), start)
	for i, part := range parts {
		if i > 0 {
			text = append(text, ',')
		}
		text = append(text, part...)
	}

	return append(text, end)
}
