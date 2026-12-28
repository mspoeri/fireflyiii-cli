package handler

import (
	"bytes"
	"strconv"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// utf8BOM is the byte order mark that some editors write at the start of a UTF-8 file.
const utf8BOM = "\ufeff"

// checkJSONText refuses text that is no interchangeable JSON (RFC 8259), although encoding/json accepts it: bytes
// that are not UTF-8 and unpaired surrogates. Decoding would silently put U+FFFD in their place, and the decoder of
// Firefly III, that of PHP, takes such a body as empty, after which the server can still report success. It also
// refuses a byte order mark at the start, which encoding/json would report as an invalid character. The error is a
// [*port.InvalidRequestError]. Any other mistake in data, such as a syntax error, is left to the decoder.
func checkJSONText(data []byte) error {
	if !utf8.Valid(data) {
		return &port.InvalidRequestError{
			Reason: "invalid JSON: not valid UTF-8; save the input as UTF-8 without a byte order mark",
		}
	}
	if bytes.HasPrefix(data, []byte(utf8BOM)) {
		return &port.InvalidRequestError{
			Reason: "invalid JSON: starts with a byte order mark; save the input as UTF-8 without it",
		}
	}
	if escape := unpairedSurrogate(data); escape != "" {
		return &port.InvalidRequestError{Reason: "invalid JSON: unpaired surrogate " + escape}
	}

	return nil
}

// Lengths of the escape sequences in a JSON string.
const (
	shortEscapeLen   = 2 // \n
	unicodeEscapeLen = 6 // \u00fc
)

// unpairedSurrogate returns the first \u escape in data that is one half of a surrogate pair without the other half, or
// an empty string. In valid JSON, backslashes only occur in strings, keys included.
func unpairedSurrogate(data []byte) string {
	for {
		start := bytes.IndexByte(data, '\\')
		if start < 0 {
			return ""
		}
		data = data[start:]
		unit := escapedUnit(data)
		switch {
		case !utf16.IsSurrogate(unit):
			// Of a \u escape, the digits are left, which do no harm. Invalid JSON can end after the backslash.
			data = data[min(shortEscapeLen, len(data)):]
		case utf16.DecodeRune(unit, escapedUnit(data[unicodeEscapeLen:])) == unicode.ReplacementChar:
			return string(data[:unicodeEscapeLen])
		default:
			data = data[2*unicodeEscapeLen:]
		}
	}
}

// escapedUnit returns the UTF-16 code unit of the \u escape that data begins with, or 0 if there is none.
func escapedUnit(data []byte) rune {
	if len(data) < unicodeEscapeLen || !bytes.HasPrefix(data, []byte(`\u`)) {
		return 0
	}
	unit, err := strconv.ParseUint(string(data[shortEscapeLen:unicodeEscapeLen]), 16, 16)
	if err != nil {
		return 0
	}

	return rune(unit)
}
