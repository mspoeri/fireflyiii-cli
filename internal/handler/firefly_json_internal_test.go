//go:build unit

package handler

import (
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

type JSONSuite struct {
	suite.Suite
}

func (s *JSONSuite) TestCheckJSONText() {
	const notUTF8 = "not valid UTF-8; save the input as UTF-8 without a byte order mark"
	const mark = "starts with a byte order mark; save the input as UTF-8 without it"
	for name, in := range map[string]struct {
		body string
		want string // empty for a readable text
	}{
		"Latin-1 value":                              {"{\"a\":\"K\xfcche\"}", notUTF8},
		"Latin-1 key":                                {"{\"\xfc\":1}", notUTF8},
		"Latin-1 below the top":                      {"{\"a\":[{\"b\":\"\xfc\"}]}", notUTF8},
		"surrogate as bytes":                         {"{\"a\":\"\xed\xa0\x80\"}", notUTF8},
		"UTF-16 with a byte order mark":              {"\xff\xfe{\x00}\x00", notUTF8},
		"UTF-8 with a byte order mark":               {"\xef\xbb\xbf{\"a\":1}", mark},
		"byte order mark only":                       {"\ufeff", mark},
		"byte order mark in a string":                {"{\"a\":\"\ufeffx\"}", ""},
		"high surrogate at the end":                  {`{"a":"x\ud800"}`, `unpaired surrogate \ud800`},
		"high surrogate before text":                 {`{"a":"\uD83Dxxxxxx"}`, `unpaired surrogate \uD83D`},
		"high surrogate before a letter":             {`{"a":"\ud800\u0041"}`, `unpaired surrogate \ud800`},
		"high surrogate before another":              {`{"a":"\ud800\ud801\udc00"}`, `unpaired surrogate \ud800`},
		"high surrogate before an escaped backslash": {`{"a":"\ud800\\udc00"}`, `unpaired surrogate \ud800`},
		"low surrogate":                              {`{"a":"\udfff"}`, `unpaired surrogate \udfff`},
		"halves in the wrong order":                  {`{"a":"\udc00\ud800"}`, `unpaired surrogate \udc00`},
		"halves in two values":                       {`{"a":["\ud800","\udc00"]}`, `unpaired surrogate \ud800`},
		"surrogate in a key":                         {`{"\ud800":1}`, `unpaired surrogate \ud800`},
		"surrogate after a pair":                     {`{"a":"\ud83d\ude00\ud800"}`, `unpaired surrogate \ud800`},
		"surrogate after an escaped one":             {`{"a":"\\\ud800"}`, `unpaired surrogate \ud800`},
		"UTF-8":                                      {`{"ü":"Küche 😀"}`, ""},
		"replacement character":                      {`{"a":"\ufffd �"}`, ""},
		"surrogate pair":                             {`{"a":"\ud83d\ude00"}`, ""},
		"first and last pair":                        {`{"\uD800\uDC00":"\uDBFF\uDFFF"}`, ""},
		"escapes next to the surrogates":             {`{"a":"\ud7ff\ue000"}`, ""},
		"escaped backslash":                          {`{"a":"\\ud800"}`, ""},
		"escaped backslash behind another":           {`{"a":"\\\\ud800"}`, ""},
		"other escapes":                              {`{"a":"\n\"\u00fc\/"}`, ""},
		"empty":                                      {"", ""},
		"cut off after a backslash":                  {`{"a":"\`, ""},
		"cut off escape":                             {`{"a":"\ud8`, ""},
		"no hexadecimal digits":                      {`{"a":"\uzzzz"}`, ""},
		"cut off pair":                               {`{"a":"\ud83d\ude`, `unpaired surrogate \ud83d`},
	} {
		s.Run(name, func() {
			err := checkJSONText([]byte(in.body))
			if in.want == "" {
				s.Require().NoError(err)

				return
			}

			s.Require().ErrorIs(err, port.ErrInvalidRequest)
			s.Require().EqualError(err, "invalid request: invalid JSON: "+in.want)
		})
	}
}

func (s *JSONSuite) TestCheckJSONValue() {
	for name, in := range map[string]struct {
		body string
		want string // empty for a valid body
	}{
		"object":                             {`{"name":"x"}`, ""},
		"any other value":                    {`null`, ""},
		"surrounding space":                  {" \n{}\n ", ""},
		"empty":                              {``, "no JSON value"},
		"space only":                         {" \n", "no JSON value"},
		"two values":                         {`{} {}`, "more than one JSON value"},
		"trailing garbage":                   {`{} x`, "invalid JSON: invalid character 'x' looking for beginning of value"},
		"no JSON":                            {`x`, "invalid JSON: invalid character 'x' looking for beginning of value"},
		"cut off":                            {`{"name":`, "invalid JSON: unexpected EOF"},
		"two values before duplicate fields": {`{"a":1,"a":2} {}`, "more than one JSON value"},
	} {
		s.Run(name, func() { s.checkValue(in.body, in.want) })
	}
}

// checkValue requires that the check of body fails with want, or passes if want is empty.
func (s *JSONSuite) checkValue(body, want string) {
	s.T().Helper()
	err := checkJSONValue([]byte(body))
	if want == "" {
		s.Require().NoError(err)

		return
	}

	s.Require().ErrorIs(err, port.ErrInvalidRequest)
	s.Require().EqualError(err, "invalid request: "+want)
}

func (s *JSONSuite) TestDuplicateFields() {
	for name, in := range map[string]struct {
		body string
		want string // empty without a duplicate
	}{
		"one field":                 {`{"name":"A","name":"B"}`, "name"},
		"the same value":            {`{"name":"A","name":"A"}`, "name"},
		"three times, named once":   {`{"name":"A","name":"B","name":"C"}`, "name"},
		"an escaped key":            {`{"name":"A","n\u0061me":"B"}`, "name"},
		"another case is no repeat": {`{"Name":"A","name":"B"}`, ""},
		"map":                       {`{"2026-04-01":"1","2026-04-01":"2"}`, "2026-04-01"},
		"every level, sorted": {
			`{"transactions":[{"amount":"1","amount":"2"}],"group_title":"a","group_title":"b"}`,
			"group_title, transactions[0].amount",
		},
		"the same field of two items":        {`{"transactions":[{"amount":"1"},{"amount":"2"}]}`, ""},
		"both values of a field are scanned": {`{"a":{"b":1,"b":2},"a":{"c":1,"c":2}}`, "a, a.b, a.c"},
		"below empty keys":                   {`{"":{"":1,"":2,"b":1,"b":2}}`, ", b"},
		"inside a value of any type":         {`{"a":[[],[1,{"b":{"c":1,"c":2}}]]}`, "a[1][1].b.c"},
		"after a number beyond a float":      {`{"a":1e999,"b":1,"b":2}`, "b"},
		"after nested values":                {`{"a":{"x":[{}]},"b":[],"a":1}`, "a"},
	} {
		s.Run(name, func() {
			want := in.want
			if want != "" {
				want = "duplicate fields: " + want
			}
			s.checkValue(in.body, want)
		})
	}

	for _, body := range []string{`{1:2}`, `{"a" 1}`, `{"a":1 "b":2}`, `{"a":1,`, `[1 2]`, `[tru]`} {
		s.Run("the scan ends on invalid JSON "+body, func() {
			s.Empty(duplicateFields([]byte(body)))
			s.Empty(duplicateKeys([]byte(body)))
		})
	}

	s.Run("a deeply nested value takes memory in proportion to its size", func() {
		const levels = 9_999 // the JSON decoder allows 10,000
		key := strings.Repeat("k", 100)
		body := []byte(strings.Repeat(`{"`+key+`":`, levels-1) + `{"a":1,"a":2}` + strings.Repeat("}", levels-1))
		var before, after runtime.MemStats

		runtime.ReadMemStats(&before)
		found := duplicateFields(body)
		runtime.ReadMemStats(&after)

		s.Equal([]string{strings.Repeat(key+".", levels-1) + "a"}, found)
		// About 15 times the input is allocated; a path per level would take some thousand times.
		s.Less(after.TotalAlloc-before.TotalAlloc, uint64(100*len(body)))
	})
}

func TestJSON(t *testing.T) {
	suite.Run(t, new(JSONSuite))
}
