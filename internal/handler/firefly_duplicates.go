package handler

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// duplicateFields returns the paths of all keys that an object has more than once, at every level of the valid JSON
// value raw, sorted and each path once. Keys match exactly, as in the check of the field names by the adapter.
func duplicateFields(raw json.RawMessage) []string { return scanDuplicates(raw, false) }

// duplicateKeys returns the keys that a valid JSON object has more than once, sorted, without those of the objects in
// it. A map keeps the last value only, which would silently change the request.
func duplicateKeys(object json.RawMessage) []string { return scanDuplicates(object, true) }

func scanDuplicates(raw json.RawMessage, topOnly bool) []string {
	d := duplicates{dec: json.NewDecoder(bytes.NewReader(raw)), topOnly: topOnly, found: map[string]bool{}}
	d.dec.UseNumber() // without it, a number too large for a float64 would end the scan
	d.value(nil)

	return slices.Sorted(maps.Keys(d.found))
}

// duplicates reads a valid JSON value token by token, so its errors are not reachable; the first one ends the scan.
type duplicates struct {
	dec     *json.Decoder
	topOnly bool // skip the values of the outermost object
	found   map[string]bool
	failed  bool // the value is not valid
}

// token reads the next token. It is nil after an error.
func (d *duplicates) token() json.Token {
	token, err := d.dec.Token()
	d.failed = d.failed || err != nil

	return token
}

// value reads the next value. path has the steps to it, such as .transactions, [0] and .amount. They are joined only
// for a duplicate, because the paths of all values can be much longer than the input.
func (d *duplicates) value(path []string) {
	open := d.token()
	if open != json.Delim('{') && open != json.Delim('[') {
		return
	}
	seen := map[string]bool{}
	path = slices.Grow(path, 1) // for all steps of the loop, so that not each one copies the path
	for i := 0; !d.failed && d.dec.More(); i++ {
		step := "[" + strconv.Itoa(i) + "]"
		if open == json.Delim('{') {
			step = d.key(path, seen)
		}
		if !d.topOnly {
			d.value(append(path, step))
		} else if d.dec.Decode(new(json.RawMessage)) != nil {
			return
		}
	}
	d.token() // the closing bracket
}

// key reads the next key of the object at path and returns its step.
func (d *duplicates) key(path []string, seen map[string]bool) string {
	key, ok := d.token().(string)
	if !ok {
		return ""
	}
	step := "." + key
	if len(path) == 0 || path[len(path)-1] == "" { // nothing but empty keys in front
		step = key
	}
	if seen[key] {
		d.found[strings.Join(append(path, step), "")] = true
	}
	seen[key] = true

	return step
}
