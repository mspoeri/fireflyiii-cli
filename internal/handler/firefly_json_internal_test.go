//go:build unit

package handler

import (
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

func TestJSON(t *testing.T) {
	suite.Run(t, new(JSONSuite))
}
