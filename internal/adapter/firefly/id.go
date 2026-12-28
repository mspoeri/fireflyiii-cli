package firefly

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// maxPathID is the highest ID that Firefly III looks up from a path. It reads a larger number as this one, except for
// the ID of a user. In a body and in the query, it takes every number that fits into 64 bits.
const maxPathID = 2147483646

// The API description does not say which values are IDs of objects, so their names decide. Firefly III converts them
// with PHP's (int), which reads "12abc" as 12 and "abc" as 0, and knows no word for any of them. A name can mean
// different things in different places: tags[] in the query holds IDs, tags in a body holds names. TestPathArgs,
// TestQueryNames and TestBodyNames list the names of the API with their kinds.

// ownID is the body field with the ID of the object itself: of a transaction of a recurrence.
const ownID = "id"

// isPathID tells whether the path argument with this name is an ID.
func isPathID(name string) bool {
	switch name {
	case "id", "limitId", "messageId", "attemptId", "transactionId":
		return true
	default:
		return false
	}
}

// isQueryID tells whether the entries of the query parameter with this name are IDs.
func isQueryID(name string) bool {
	switch name {
	case "accounts[]", "bills[]", "budgets[]", "categories[]", "tags[]":
		return true
	default:
		return false
	}
}

// isQueryIDList tells whether the query parameter with this name takes several IDs in one text.
func isQueryIDList(name string) bool { return name == "accounts" }

// isBodyID tells whether the body field with this name is an ID. The exceptions are IDs of other systems, which are any
// text.
func isBodyID(name string) bool {
	switch name {
	case "external_id", "sepa_ct_id", "sepa_batch_id":
		return false
	default:
		return name == ownID || strings.HasSuffix(name, "_id")
	}
}

// invalidPathID returns the reason to refuse value as an ID in a path, or an empty string. The reason does not repeat
// the value, which can be anything that a variable of the shell holds.
func invalidPathID(value string) string {
	if !isNumber(value, 1, maxPathID) {
		return fmt.Sprintf("an ID is a number from 1 to %d, written in digits only", maxPathID)
	}

	return ""
}

// invalidQueryID returns the reason to refuse value in the query parameter with this name, or an empty string. The
// server drops 0 like any text, and without another ID it does not filter.
func invalidQueryID(name, value string) string {
	switch {
	case isQueryID(name) && !isNumber(value, 1, math.MaxInt64):
		return noID(strconv.Quote(value))
	case isQueryIDList(name) && !areIDs(value):
		return fmt.Sprintf("invalid value %q, expected IDs separated by commas, written in digits only", value)
	default:
		return ""
	}
}

// invalidBodyID returns the reason to refuse value in the body field with this name, or an empty string. An empty text
// and 0 remove a link to another object. For the ID of the object itself, 0 means a new one, and an empty text is a
// mistake that would delete the object.
func invalidBodyID(name, value string) string {
	if !isBodyID(name) || value == "" && name != ownID || isNumber(value, 0, math.MaxInt64) {
		return ""
	}

	return noID(strconv.Quote(value))
}

// invalidBodyNull does the same as invalidBodyID for the value null.
func invalidBodyNull(name string) string {
	if name != ownID {
		return ""
	}

	return noID(wordNull)
}

func noID(value string) string {
	return "invalid value " + value + ", expected an ID, written in digits only, of at most 64 bits"
}

// areIDs tells whether value has at least one ID and nothing else but commas and spaces around the IDs, which the
// server skips. It also skips what is no ID, and without any it does not filter.
func areIDs(value string) bool {
	found := false
	for id := range strings.SplitSeq(value, ",") {
		if id = strings.TrimSpace(id); id == "" {
			continue
		}
		if !isNumber(id, 1, math.MaxInt64) {
			return false
		}
		found = true
	}

	return found
}

// isNumber tells whether value has only digits and is in the range. Zeros at the start pass, because PHP reads 007 as 7
// too.
func isNumber(value string, lowest, highest int64) bool {
	number, err := strconv.ParseInt(value, 10, 64)

	return err == nil && strings.Trim(value, "0123456789") == "" && number >= lowest && number <= highest
}
