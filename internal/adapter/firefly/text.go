package firefly

import (
	"strings"
	"unicode"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// The functions of this file change a text as Firefly III 6.7.23 does before it uses or stores it.

// spaceLike holds the characters that Firefly III replaces by a space, besides the control characters below U+0020.
const spaceLike = "\u007f\u00a0\u1680\u180e\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u200b" +
	"\u202f\u3000\ufeff"

// invisible holds the characters that Laravel trims from both ends of a text, besides those of [unicode.IsSpace]: NUL
// and the rest of INVISIBLE_CHARACTERS in Str.php of Laravel 13.48.
const invisible = "\x00\u00ad\u034f\u061c\u115f\u1160\u17b4\u17b5\u180e\u200b\u200c\u200d\u200e\u200f" +
	"\u2060\u2061\u2062\u2063\u2064\u2065\u206a\u206b\u206c\u206d\u206e\u206f\u2800\u3164\ufeff\uffa0" +
	"\U0001d159\U0001d173\U0001d174\U0001d175\U0001d176\U0001d177\U0001d178\U0001d179\U0001d17a\U000e0020"

// maxMarks is the number of combining marks in a row that Firefly III leaves.
const maxMarks = 2

// maxNameLength is the number of characters that Firefly III accepts in the name of a tag or a category.
const maxNameLength = 255

// StoredText returns the form of a text that Firefly III keeps as it is. Some texts change again if they are cleaned a
// second time, for example one that ends with an invisible character in front of a control character. So it cleans
// until nothing changes.
func (*API) StoredText(field port.TextField, text string) string {
	clean := trimText
	switch field {
	case port.TextCategory, port.TextQuery:
		clean = cleanLine
	case port.TextNote:
		clean = cleanText
	default: // a tag and a group title are only trimmed
	}
	for {
		next := clean(text)
		if next == text {
			return text
		}
		text = next
	}
}

// MaxLength returns the number of characters that Firefly III accepts in a field, or 0 if that is left to the server.
func (*API) MaxLength(field port.TextField) int {
	switch field {
	case port.TextTag, port.TextCategory:
		return maxNameLength
	default:
		return 0
	}
}

// trimText removes white space and invisible characters at both ends, as TrimStrings of Laravel does with every value
// of a request. Nothing else happens to the name of a tag.
func trimText(text string) string {
	return strings.TrimFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(invisible, r)
	})
}

// cleanText changes a text of several lines, such as a note, as clearStringKeepNewlines in ConvertsDataTypes.php does:
// after [trimText], many characters become a space, and only two of several combining marks in a row stay.
func cleanText(text string) string {
	marks := 0
	text = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.M, r) {
			marks++
			if marks > maxMarks {
				return -1
			}

			return r
		}
		marks = 0
		if r < ' ' && r != '\t' && r != '\n' || strings.ContainsRune(spaceLike, r) {
			return ' '
		}

		return r
	}, trimText(text))

	return strings.Trim(text, " \t\n")
}

// cleanLine changes a text of one line, such as the name of a category or a search query, as clearString in
// ConvertsDataTypes.php does: like [cleanText], but without tabs and line feeds.
func cleanLine(text string) string {
	return strings.NewReplacer("\t", "", "\n", "").Replace(cleanText(text))
}
