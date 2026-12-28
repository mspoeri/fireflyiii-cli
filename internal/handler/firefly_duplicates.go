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
	s := duplicateScan{dec: json.NewDecoder(bytes.NewReader(raw)), topOnly: topOnly, found: map[string]bool{}}
	s.dec.UseNumber() // without it, a number too large for a float64 would end the scan
	s.value()

	return slices.Sorted(maps.Keys(s.found))
}

// duplicateScan reads a valid JSON value token by token, so its errors are not reachable; they would end the scan.
type duplicateScan struct {
	dec     *json.Decoder
	topOnly bool      // skip the values of the outermost object
	open    []segment // the way to the current value; a path is built from it only for a duplicate
	found   map[string]bool
}

// segment is one step of a path: the key of an object or, if isItem is set, the index in an array.
type segment struct {
	key    string
	index  int
	isItem bool
}

func (s *duplicateScan) value() {
	token, err := s.dec.Token()
	if err != nil {
		return
	}
	switch token {
	case json.Delim('{'):
		s.object()
	case json.Delim('['):
		for i := 0; s.dec.More(); i++ {
			s.member(segment{index: i, isItem: true})
		}
		s.closing()
	default: // a scalar has no keys
	}
}

func (s *duplicateScan) object() {
	seen := map[string]bool{}
	for s.dec.More() {
		token, err := s.dec.Token()
		key, ok := token.(string)
		if err != nil || !ok {
			return
		}
		step := segment{key: key}
		if seen[key] {
			s.found[s.path(step)] = true
		}
		seen[key] = true
		s.member(step)
	}
	s.closing()
}

// member reads the value behind step.
func (s *duplicateScan) member(step segment) {
	if s.topOnly {
		s.skip()

		return
	}
	s.open = append(s.open, step)
	s.value()
	s.open = s.open[:len(s.open)-1]
}

// skip passes over a value.
func (s *duplicateScan) skip() {
	if err := s.dec.Decode(new(json.RawMessage)); err != nil {
		return
	}
}

// path returns the path of step in the open value, such as transactions[0].amount.
func (s *duplicateScan) path(step segment) string {
	var path strings.Builder
	for _, open := range append(s.open, step) {
		switch {
		case open.isItem:
			path.WriteString("[" + strconv.Itoa(open.index) + "]")
		case path.Len() > 0:
			path.WriteString("." + open.key)
		default:
			path.WriteString(open.key)
		}
	}

	return path.String()
}

// closing skips the bracket at the end of an object or array.
func (s *duplicateScan) closing() {
	if _, err := s.dec.Token(); err != nil {
		return
	}
}
