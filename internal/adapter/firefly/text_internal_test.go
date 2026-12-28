//go:build unit

package firefly

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

type TextSuite struct {
	suite.Suite
}

func TestText(t *testing.T) {
	suite.Run(t, new(TextSuite))
}

func (s *TextSuite) TestTexts() {
	for name, tc := range map[string]struct{ text, trimmed, cleaned, line string }{
		"empty":                      {"", "", "", ""},
		"plain":                      {"a b", "a b", "a b", "a b"},
		"white space at both ends":   {" \t\r\n\u00a0a \n", "a", "a", "a"},
		"invisible at both ends":     {"\u200e\u2060a\u200b\ufeff", "a", "a", "a"},
		"only invisible":             {"\u200e \u00ad", "", "", ""},
		"control characters":         {"\x01a\x1fb\x7f", "\x01a\x1fb\x7f", "a b", "a b"},
		"only control characters":    {"\x01\x02", "\x01\x02", "", ""},
		"line breaks of Windows":     {"a\r\nb", "a\r\nb", "a \nb", "a b"},
		"line feeds and tabs":        {"a\n\n\tb", "a\n\n\tb", "a\n\n\tb", "ab"},
		"line feed behind a control": {"\x01\na", "\x01\na", "a", "a"},
		"space left by a line feed":  {"a \x01\n\x01", "a \x01\n\x01", "a", "a"},
		"special spaces":             {"a\u00a0\u3000b", "a\u00a0\u3000b", "a  b", "a  b"},
		"invisible inside":           {"a\u200eb\u200cc", "a\u200eb\u200cc", "a\u200eb\u200cc", "a\u200eb\u200cc"},
		"two combining marks":        {"a\u0301\u0302", "a\u0301\u0302", "a\u0301\u0302", "a\u0301\u0302"},
		"four combining marks": {
			"a\u0301\u0302\u0303\u0304b", "a\u0301\u0302\u0303\u0304b", "a\u0301\u0302b", "a\u0301\u0302b",
		},
		// The next ones change again if they are cleaned again.
		"combining marks after a tab": {
			"a\u0301\u0302\t\u0303", "a\u0301\u0302\t\u0303", "a\u0301\u0302\t\u0303", "a\u0301\u0302\u0303",
		},
		"invisible before a control character": {"a\u200e\x01", "a\u200e\x01", "a\u200e", "a\u200e"},
	} {
		s.Equal(tc.trimmed, trimText(tc.text), "trimText: %s", name)
		s.Equal(tc.cleaned, cleanText(tc.text), "cleanText: %s", name)
		s.Equal(tc.line, cleanLine(tc.text), "cleanLine: %s", name)
	}
}

func (s *TextSuite) TestStoredText() {
	api := New(slog.New(slog.DiscardHandler), Options{})
	// The first cleaning leaves the invisible character at the end, or a third combining mark.
	const text = " a\n\tb\x7f\u0301\u0302\t\u0303\u200e\x01 "
	for field, want := range map[port.TextField]string{
		port.TextTag:        "a\n\tb\x7f\u0301\u0302\t\u0303\u200e\x01",
		port.TextGroupTitle: "a\n\tb\x7f\u0301\u0302\t\u0303\u200e\x01",
		port.TextCategory:   "ab \u0301\u0302",
		port.TextQuery:      "ab \u0301\u0302",
		port.TextNote:       "a\n\tb \u0301\u0302\t\u0303",
	} {
		stored := api.StoredText(field, text)

		s.Equal(want, stored, field)
		s.Equal(want, api.StoredText(field, stored), "again: %d", field)
	}
}

func (s *TextSuite) TestMaxLength() {
	for field, want := range map[port.TextField]int{
		port.TextTag: 255, port.TextCategory: 255, port.TextNote: 0, port.TextGroupTitle: 0, port.TextQuery: 0,
	} {
		s.Equal(want, new(API).MaxLength(field), field)
	}
}
