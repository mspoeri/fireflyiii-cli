package firefly

import (
	"fmt"
	"strconv"
	"strings"
)

// maxID is the highest ID that Firefly III looks up. It reads a larger number as this one.
const maxID = 2147483646

// isID tells whether a path argument is the ID of an object. Firefly III converts these with PHP's (int), which reads
// "12abc" as 12 and "abc" as 0, and knows no word for any of them. TestPathArgs lists all path arguments of the API
// with their kind.
func isID(arg string) bool {
	switch arg {
	case "id", "limitId", "messageId", "attemptId", "transactionId":
		return true
	default:
		return false
	}
}

// invalidID returns the reason to refuse value as an ID, or an empty string. Zeros at the start pass, because PHP reads
// 007 as 7 too. The reason does not repeat the value, which can be anything that a variable of the shell holds.
func invalidID(value string) string {
	digits := strings.Trim(value, "0123456789") == ""
	if number, err := strconv.ParseInt(value, 10, 64); !digits || err != nil || number < 1 || number > maxID {
		return fmt.Sprintf("an ID is a number from 1 to %d, written in digits only", maxID)
	}

	return ""
}
