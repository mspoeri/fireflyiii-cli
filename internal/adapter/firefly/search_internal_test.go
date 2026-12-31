//go:build unit

package firefly

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

type SearchSuite struct {
	suite.Suite
}

func TestSearch(t *testing.T) {
	suite.Run(t, new(SearchSuite))
}

func (*SearchSuite) ignored(query string) []string {
	return ignoredSearchOperators(query)
}

func (s *SearchSuite) TestKnownOperators() {
	names := strings.Fields(searchOperators)

	s.Len(names, 235)
	s.True(slices.IsSorted(names), "sorted, so that a new name has one place")
	s.Len(slices.Compact(slices.Clone(names)), len(names), "no name twice")
	for _, name := range names {
		if slices.Contains(strings.Fields(operatorsWithoutEffect), name) {
			continue
		}
		s.Empty(s.ignored(name+":x"), name)
		s.Empty(s.ignored("-"+strings.ToUpper(name)+`:"x"`), name)
	}
}

// TestOperatorsWithoutEffect has the names that Firefly III knows but never applies, whatever follows.
func (s *SearchSuite) TestOperatorsWithoutEffect() {
	s.Equal([]string{"user_action"}, strings.Fields(operatorsWithoutEffect))
	s.Contains(strings.Fields(searchOperators), "user_action")
	for name, query := range map[string]string{
		"with a value":        "user_action:x type:withdrawal",
		"negated":             "type:withdrawal -user_action:x",
		"upper case":          "User_Action:x",
		"quoted value":        `user_action:"x"`,
		"in brackets":         "(user_action:x) type:withdrawal",
		"end of the query":    "type:withdrawal user_action:",
		"before another name": "user_action: type:withdrawal",
	} {
		s.Equal([]string{"user_action"}, s.ignored(query), "%s: %q", name, query)
	}
}

// TestSplit has the rules of QueryParser.php. Names that are not known show how a query is split.
func (s *SearchSuite) TestSplit() {
	for name, in := range map[string]struct {
		query string
		want  []string
	}{
		"empty query":                      {"", nil},
		"only spaces":                      {"   ", nil},
		"words":                            {"foo bar", nil},
		"unknown next to known":            {"tag_is:x tagg_is:y", []string{"tagg_is"}},
		"query order, each once":           {"zeta:1 alpha:2 zeta:3", []string{"zeta", "alpha"}},
		"lower case, each once":            {"Foo:1 FOO:2 foo:3", []string{"foo"}},
		"only ASCII is lowered":            {"TAG_\u0130S:1 \u00c4B:2", []string{"tag_\u0130s", "\u00c4b"}},
		"no value":                         {"foo:", []string{"foo"}},
		"no value before a space":          {"foo: ", []string{"foo"}},
		"several spaces":                   {"  foo:1   bar:2", []string{"foo", "bar"}},
		"space after the colon":            {"tag: x foo:1", []string{"foo"}},
		"space before the colon":           {"foo :1", nil},
		"minus":                            {"-foo:1 --bar:2 - baz:3", []string{"foo", "bar", "baz"}},
		"minus inside a token":             {"a-foo:1", []string{"a-foo"}},
		"minus after the colon":            {`tag:-"foo:1"`, nil},
		"later colon":                      {"tag:foo:1", []string{"tag", "foo"}},
		"later colon with a known name":    {"foo:tag:1", []string{"foo"}},
		"colon at the start":               {":foo", nil},
		"colon at the start, then a name":  {":foo:1", []string{":foo"}},
		"two colons":                       {"foo::1", []string{"foo"}},
		"two colons, then another":         {"tag::foo:1", []string{"tag", ":foo"}},
		"quoted words":                     {`"foo:1 bar:2"`, nil},
		"quoted value":                     {`tag:"foo:1 bar:2" baz:3`, []string{"baz"}},
		"unknown name with a quoted value": {`foo:"bar:1"`, []string{"foo"}},
		"empty quotes":                     {`foo:"" ""bar:1`, []string{"foo", "bar"}},
		"no space after a quote":           {`tag:"x"foo:1`, []string{"foo"}},
		"colon after a quote":              {`"foo":bar`, nil},
		"quote is not closed":              {`foo:"bar:1 baz:2`, []string{"foo"}},
		"quote inside a token":             {`a"foo:1 b"bar:2`, []string{`a"foo`, `b"bar`}},
		"escaped quote":                    {`"a\" foo:1" bar:2`, []string{"bar"}},
		"escaped quote at the start":       {`"\" foo:1" bar:2`, []string{"bar"}},
		"escaped quotes in a row":          {`"\"\" foo:1" bar:2`, []string{"bar"}},
		"escaped backslash":                {`"a\\" foo:1`, []string{"foo"}},
		"backslash inside quotes":          {`"a\b" foo:1`, []string{"foo"}},
		"backslash outside quotes":         {`\"foo:1`, []string{`\"foo`}},
		"brackets":                         {"(foo:1 bar:2) baz:3", []string{"foo", "bar", "baz"}},
		"bracket ends a term":              {"(tag:1)foo:2", []string{"foo"}},
		"negated brackets":                 {"-(foo:1)", []string{"foo"}},
		"empty brackets":                   {"() foo:1", []string{"foo"}},
		"nested brackets":                  {"((foo:1) bar:2)baz:3)x:4", []string{"foo", "bar", "baz", "3)x"}},
		"closing bracket outside":          {"a)foo:1 )bar:2", []string{"a)foo", ")bar"}},
		"opening bracket inside a token":   {"a(foo:1)b:2", []string{"a(foo", "1)b"}},
		"bracket in quotes":                {`("a)foo:1" b)bar:2`, []string{"bar"}},
		"brackets are not closed":          {"(foo:1", []string{"foo"}},
	} {
		s.Equal(in.want, s.ignored(in.query), "%s: %q", name, in.query)
	}
}

// TestLostOperators has names that Firefly III knows but drops, and the ones next to them that it applies.
func (s *SearchSuite) TestLostOperators() {
	for name, in := range map[string]struct {
		query string
		want  []string
	}{
		"another name after a space":      {"tag_is: type:withdrawal", []string{"tag_is"}},
		"another name directly":           {"tag_is:type:withdrawal", []string{"tag_is"}},
		"another name after a minus":      {"tag_is: -type:withdrawal", []string{"tag_is"}},
		"unknown, then a known name":      {"tagg_is:type:withdrawal", []string{"tagg_is"}},
		"several":                         {"Tag: type: from: x", []string{"tag", "type"}},
		"applied before it is lost":       {"tag:x tag: type:y", []string{"tag"}},
		"lost twice":                      {"tag: type: tag: from:x", []string{"tag", "type"}},
		"opening bracket":                 {"tag:(a b)", []string{"tag"}},
		"opening bracket after a space":   {"tag: -(a b)", []string{"tag"}},
		"unknown, with a bracket":         {"foo:(a bar:1)", []string{"foo", "bar"}},
		"closing bracket":                 {"(tag:)", []string{"tag"}},
		"closing bracket after a space":   {"(tag: ) type:x", []string{"tag"}},
		"unknown, with a closing bracket": {"(foo:)bar:1", []string{"foo", "bar"}},
		"value before a closing bracket":  {"(tag:x)", nil},
		"closing bracket as the value":    {"tag:)", nil},
		"colon as the value":              {"tag:: type:x", nil},
		"empty quotes as the value":       {`tag_is:"" type:x`, nil},
		"end of the query":                {"type:x tag_is:", nil},
		"spaces at the end":               {"type:x tag_is:  ", nil},
		"minus at the end":                {"tag_is:-", nil},
		"end of the query in brackets":    {"(tag_is:", nil},
	} {
		s.Equal(in.want, s.ignored(in.query), "%s: %q", name, in.query)
	}
}

// TestCleanedQuery has the rules of clearString in ConvertsDataTypes.php.
func (s *SearchSuite) TestCleanedQuery() {
	s.Run("characters that become a space", func() {
		spaces := []rune{0x7f, 0xa0, 0x1680, 0x180e, 0x202f, 0x3000, 0xfeff}
		for r := range ' ' {
			if r != '\t' && r != '\n' {
				spaces = append(spaces, r)
			}
		}
		for r := rune(0x2000); r <= 0x200b; r++ {
			spaces = append(spaces, r)
		}
		for _, r := range spaces {
			s.Equal([]string{"foo"}, s.ignored("tag:x"+string(r)+"foo:1"), "%U", r)
		}
	})

	s.Run("other characters stay", func() {
		for _, r := range []rune{'!', '~', 0x80, 0x85, 0x9f, 0xa1, 0x200c, 0x2028, 0x205f, 0x2060} {
			name := "x" + string(r) + "tag"
			s.Equal([]string{name}, s.ignored(name+":x"), "%U", r)
		}
	})

	s.Run("characters that are trimmed at both ends", func() {
		trimmed := []rune{
			0, '\t', '\n', '\v', '\f', '\r', ' ', 0x85, 0xa0, 0xad, 0x34f, 0x61c, 0x115f, 0x1160, 0x1680, 0x17b4, 0x17b5,
			0x180e, 0x2028, 0x2029, 0x202f, 0x205f, 0x2800, 0x3000, 0x3164, 0xfeff, 0xffa0, 0x1d159, 0xe0020,
		}
		for _, span := range [][2]rune{{0x2000, 0x200f}, {0x2060, 0x2065}, {0x206a, 0x206f}, {0x1d173, 0x1d17a}} {
			for r := span[0]; r <= span[1]; r++ {
				trimmed = append(trimmed, r)
			}
		}
		for _, r := range trimmed {
			s.Empty(s.ignored(string(r)+"tag:1"), "%U in front", r)
			s.Equal([]string{"tag"}, s.ignored(string(r)+"(a tag:)"+string(r)), "%U around", r)
			s.Empty(s.ignored("type:x (tag:"+string(r)), "%U at the end", r)
		}
	})

	for name, in := range map[string]struct {
		query string
		want  []string
	}{
		"bracket after an invisible one":   {"\u200e(a tag:)", []string{"tag"}},
		"quote after an invisible one":     {"\u200e\"a \" foo:1\"", []string{"foo"}},
		"bracket after U+FEFF":             {"\ufeff\u200e(a tag:)", []string{"tag"}},
		"bracket after NUL":                {"\x00\u200e(a tag:)", []string{"tag"}},
		"bracket after U+180E":             {"\u180e\u200e(a tag:)", []string{"tag"}},
		"bracket after a zero-width space": {"\u200b\u200e(a tag:)", []string{"tag"}},
		"name after an invisible one":      {"\u200etag:1", nil},
		"several invisible ones":           {"\u200e \u2060\n\u200etag:1", nil},
		"invisible one inside":             {"a \u200etag:1", []string{"\u200etag"}},
		"line feed joins words":            {"word\ntag:1", []string{"wordtag"}},
		"tab joins words":                  {"word\ttag:1", []string{"wordtag"}},
		"line feed in a name":              {"ta\ng:1", nil},
		"line break of Windows":            {"tag:1\r\ntype:x", nil},
		"white space around the query":     {" \t\n tag:1 \n\t ", nil},
		"only white space":                 {" \t\r\n\u00a0", nil},
		"only white space before a colon":  {"\t:1", nil},
		"quote after a line feed":          {"tag:\n\"foo:1\"", nil},
		"quote after a no-break space":     {"x\u00a0\"foo:1\"", nil},
		"two combining marks":              {"a\u0301\u0302:1", []string{"a\u0301\u0302"}},
		"four combining marks":             {"a\u0301\u0302\u0303\u0304:1", []string{"a\u0301\u0302"}},
		"combining marks on two letters":   {"a\u0301\u0302b\u0301\u0302:1", []string{"a\u0301\u0302b\u0301\u0302"}},
		"combining marks after a tab":      {"a\u0301\u0302\t\u0303:1", []string{"a\u0301\u0302\u0303"}},
	} {
		s.Run(name, func() { s.Equal(in.want, s.ignored(in.query), "%q", in.query) })
	}
}

// TestEmptyTerms has the queries that Firefly III applies with an empty value. Where TestLostOperators has a query too,
// its operator is in exactly one of the two results.
func (s *SearchSuite) TestEmptyTerms() {
	word := []string{""}
	for name, in := range map[string]struct {
		query string
		want  []string
	}{
		"empty query":                       {"", nil},
		"only spaces":                       {"   ", nil},
		"only a minus":                      {"-", nil},
		"words":                             {`foo "bar baz" -"x"`, nil},
		"values":                            {`tag_is:x type:"y" -from:-z`, nil},
		"end of the query":                  {"type:x tag_is:", []string{"tag_is"}},
		"spaces at the end":                 {"type:x tag_is:  ", []string{"tag_is"}},
		"minus at the end":                  {"tag_is:-", []string{"tag_is"}},
		"end of the query in brackets":      {"(tag_is:", []string{"tag_is"}},
		"negated and in upper case":         {"-TAG_IS:", []string{"tag_is"}},
		"empty quotes":                      {`tag_is:"" type:x`, []string{"tag_is"}},
		"space in quotes":                   {`tag_is:"  " type:x`, []string{"tag_is"}},
		"space before the quotes":           {`tag_is: "" type:x`, []string{"tag_is"}},
		"colon in quotes":                   {`tag_is:":"`, []string{"tag_is"}},
		"colons and quotes in quotes":       {`tag_is:"::" type:x`, []string{"tag_is"}},
		"colon behind the colon":            {"tag:: type:x", []string{"tag"}},
		"quote that is not closed":          {`type:x tag:"`, []string{"tag"}},
		"escaped quote":                     {`tag:"\""`, nil},
		"colon behind a space in quotes":    {`tag:" :"`, nil},
		"colon in front of a value":         {"tag:::x", nil},
		"invisible at the end":              {"tag:\u200e", []string{"tag"}},
		"invisible in quotes":               {"tag:\"\u200e\"", []string{"tag"}},
		"no-break space at the end":         {"tag:\u00a0", []string{"tag"}},
		"control character at the end":      {"tag:\x01", []string{"tag"}},
		"line feed in quotes":               {"tag:\"\n\"", []string{"tag"}},
		"empty word":                        {`""`, word},
		"empty word next to others":         {`type:x "" y`, word},
		"negated empty word":                {`-""`, word},
		"quote at the end":                  {`type:x "`, nil},
		"quote at the end of brackets":      {`(type:x -"`, nil},
		"empty word in brackets":            {`type:x ("")`, word},
		"space as a word":                   {`" " type:x`, word},
		"empty word in front of a name":     {`""tag:x`, word},
		"colon as a word":                   {`":"`, nil},
		"empty brackets":                    {"() type:x", nil},
		"several, each once":                {`tag:"" "" from:"" TAG:"" ""`, []string{"tag", "", "from"}},
		"unknown operator":                  {`foo:""`, []string{"foo"}},
		"lost to another name":              {"tag_is: type:x", nil},
		"lost to a bracket":                 {"tag_is:(a b)", nil},
		"lost to a closing bracket":         {"(tag_is:) type:x", nil},
		"lost, and the next one is empty":   {"tag_is: type:", []string{"type"}},
		"value before a closing bracket":    {"(tag:x)", nil},
		"closing bracket as the value":      {"tag:)", nil},
		"empty quotes before a bracket end": {`(tag:"")`, []string{"tag"}},
	} {
		s.Equal(in.want, emptySearchTerms(in.query), "%s: %q", name, in.query)
	}

	s.Run("a long query", func() {
		const n = 1 << 20
		s.Equal([]string{"foo"}, emptySearchTerms(strings.Repeat(`-("x" a:b `, n)+"foo:"))
	})
}

// TestFailingOperators has queries that were sent to Firefly III 6.7.25: it answered with a server error if there is an
// operator, and with a result if there is none.
func (s *SearchSuite) TestFailingOperators() {
	for query, operator := range map[string]string{
		"created_on:x":                         operatorCreatedOn,
		"-Created_On:x":                        operatorCreatedOn,
		"type:x (updated_on:x)":                operatorUpdatedOn,
		"-(updated_on:x)":                      operatorUpdatedOn,
		"created_on:":                          operatorCreatedOn,
		"-sepa_ct_is:x":                        operatorSepaCT,
		"-user_action:x":                       operatorUserAction,
		"-sepa_ct_is:":                         operatorSepaCT,
		`-sepa_ct_is:"x"`:                      operatorSepaCT,
		"--sepa_ct_is:x":                       operatorSepaCT,
		"- \u00a0sepa_ct_is:x":                 operatorSepaCT,
		"sepa_ct_is:-x":                        operatorSepaCT,
		"sepa_ct_is:- x":                       operatorSepaCT,
		"-foo:sepa_ct_is:x":                    operatorSepaCT,
		"-foo: sepa_ct_is:x":                   operatorSepaCT,
		"sepa_ct_is: -user_action:x":           operatorUserAction,
		"-(sepa_ct_is:x)":                      operatorSepaCT,
		"-((sepa_ct_is:x))":                    operatorSepaCT,
		"-(a sepa_ct_is:x":                     operatorSepaCT,
		"() -sepa_ct_is:x":                     operatorSepaCT,
		"(a )-sepa_ct_is:x":                    operatorSepaCT,
		"-(a (b) sepa_ct_is:x)":                operatorSepaCT,
		"sepa_ct_is:x":                         "",
		"user_action:x":                        "",
		"-(-sepa_ct_is:x)":                     "",
		"-(-(sepa_ct_is:x))":                   "",
		"-(foo -(sepa_ct_is:x))":               "",
		"-(user_action:-x)":                    "",
		"-type:x sepa_ct_is:y":                 "",
		`-"foo"sepa_ct_is:y`:                   "",
		"-(a)sepa_ct_is:x":                     "",
		"-() sepa_ct_is:x":                     "",
		"(type:x -) sepa_ct_is:x":              "",
		"a )-sepa_ct_is:x":                     "",
		`sepa_ct_is:"-x"`:                      "",
		"-sepa_ct_is:(a)":                      "",
		"created_on:(a)":                       "",
		"created_on: type:withdrawal":          "",
		`"created_on:x"`:                       "",
		"created_on":                           "",
		"created_on_on:x created_at_on:x -a:b": "",
	} {
		reason := misreadOperator(query)
		if operator == "" {
			s.Empty(reason, "%q", query)

			continue
		}
		s.Contains(reason, fmt.Sprintf("%q", operator), "%q", query)
	}
}

// TestMisreadValues has values that were sent to Firefly III 6.7.25.
func (s *SearchSuite) TestMisreadValues() {
	const (
		amount  = "needs a number"
		yesOrNo = "needs true or false"
		missing = "cannot search for a missing external ID or URL"
	)
	for query, want := range map[string]string{
		"amount_more:abc":                   amount,
		`amount:"1,234.56"`:                 amount,
		"less:1e1":                          amount,
		`foreign_amount_max:"12.5 EUR"`:     amount,
		"Amount_Is:€12":                     amount,
		"-amount:.":                         amount,
		"more:+":                            amount,
		"amount:- 12":                       "",
		`amount:"- 12"`:                     amount,
		"amount_min:12)":                    amount,
		"(amount_min:12)":                   "",
		"amount:12,5":                       "",
		"amount:.5":                         "",
		"amount:+12.":                       "",
		`amount:"-12"`:                      "",
		`amount:" 12 "`:                     "",
		"amount:":                           "",
		"source_balance_gt:abc":             "",
		"amount:(abc)":                      "",
		"has_any_tag:no":                    yesOrNo,
		"has_any_tag:yes":                   yesOrNo,
		"-reconciled:False":                 yesOrNo,
		`has_no_bill:"true "`:               yesOrNo,
		`has_any_tag:"false"`:               "",
		"-reconciled:true exists:true":      "",
		"has_any_tag:":                      "",
		"tag_is:no":                         "",
		"no_external_url:true":              missing,
		"no_external_id:true":               missing,
		"any_external_url:false":            missing,
		"has_any_external_id:false":         missing,
		"-any_external_id:true":             missing,
		"-has_any_external_url:true":        missing,
		"-no_external_url:false":            missing,
		"-(any_external_url:true)":          missing,
		"no_external_url:false":             "",
		"-no_external_id:true":              "",
		"any_external_url:true":             "",
		"-any_external_url:false":           "",
		"no_notes:true":                     "",
		"tag_is:x amount:abc reconciled:no": amount,
	} {
		reason := misreadOperator(query)
		if want == "" {
			s.Empty(reason, query)

			continue
		}
		s.Contains(reason, want, query)
	}
}

func (s *SearchSuite) TestCheckQuery() {
	const (
		unknown = `this version of ff3 does not know the operator "%s", or knows that Firefly III ignores it`
		lost    = `the operator "%s" has no value in front of the next operator or bracket, so Firefly III ignores it`
	)
	for name, tc := range map[string]struct{ query, want string }{
		"no code in the server": {
			"foo:1 created_on:x", `Firefly III fails on the operator "created_on"; use created_at_on`,
		},
		"no code in the server, negated": {
			"-updated_on:x", `Firefly III fails on the operator "updated_on"; use updated_at_on`,
		},
		"no code for the negated operator": {
			"-(user_action:x)", `Firefly III fails on the operator "user_action" if a dash negates it; ` +
				"put a value that starts with a dash in quotes",
		},
		"a value that is no amount": {
			"amount_more:abc",
			`the operator "amount_more" needs a number such as 1234.56, and Firefly III does not read "abc" as one`,
		},
		"a value that is neither true nor false": {
			"has_any_tag:no", `the operator "has_any_tag" needs true or false, and Firefly III takes "no" for true`,
		},
		"a missing URL": {
			"no_external_url:true", "Firefly III cannot search for a missing external ID or URL: " +
				`with the operator "no_external_url", it also finds transactions that have one`,
		},
		"unknown, in front of a lost one": {"foo:1 tag: type:x", fmt.Sprintf(unknown, "foo")},
		"known, but never applied":        {"USER_ACTION:x", fmt.Sprintf(unknown, "user_action")},
		"unknown and lost":                {"foo:(a)", fmt.Sprintf(unknown, "foo")},
		"lost, in front of an empty":      {"tag:(a) type:", fmt.Sprintf(lost, "tag")},
		"lost, behind an empty":           {`type:"" tag: from:x`, fmt.Sprintf(lost, "tag")},
		"empty value":                     {`tag:"" ""`, `the operator "tag" has an empty value`},
		"empty word": {
			`type:x ""`, "an empty word in quotes matches every transaction, or none if a dash negates it",
		},
		"quote at the end": {`type:x "`, "the quote at the end has no text behind it"},
		"only a quote":     {`"`, "the quote at the end has no text behind it"},
	} {
		s.Run(name, func() {
			s.Require().EqualError(new(API).CheckQuery(tc.query), "query refused: "+tc.want)
		})
	}
	s.Require().NoError(new(API).CheckQuery(`type:withdrawal "a b" -tag_is:x`))
}

// TestLongQueries has queries that take minutes if the work grows with the square of the length, and that end the
// process if every bracket needs a stack frame of its own.
func (s *SearchSuite) TestLongQueries() {
	const n = 1 << 20
	for name, query := range map[string]string{
		"open brackets":   strings.Repeat("(", n) + "foo:1",
		"nested brackets": strings.Repeat("-(", n) + "foo:1" + strings.Repeat(")", n),
		"dashes":          strings.Repeat("-", n) + "foo:1",
		"colons":          strings.Repeat("a:", n) + " foo:1",
		"quotes":          strings.Repeat(`"`, 2*n) + "foo:1",
		"terms":           strings.Repeat("tag:1 ", n) + "foo:1",
	} {
		ignored := s.ignored(query)

		s.Require().NotEmpty(ignored, name)
		s.Equal("foo", ignored[len(ignored)-1], name)
	}
}

func (s *APISuite) TestIgnoredOperatorWarning() {
	call := func(transport http.RoundTripper, operationID string, query map[string][]string) error {
		api := s.api(transport)
		api.table = client.Bindings()
		_, err := api.Call(s.T().Context(), port.FireflyRequest{OperationID: operationID, Query: query})

		return err
	}
	const query = "Foo:1\u00a0tag:2 bar:3 foo:4 type: from:x"

	s.Run("one line per operator before the request, which is sent unchanged", func() {
		sent := 0
		err := call(roundTrip(func(r *http.Request) (*http.Response, error) {
			sent++
			s.Equal(query, r.URL.Query().Get("query"))
			lines := strings.Split(strings.TrimSpace(s.logs.String()), "\n")
			s.Require().Len(lines, 3)
			for i, operator := range []string{"foo", "bar", "type"} {
				_, line, _ := strings.Cut(lines[i], " ")
				s.Equal(`level=WARN msg="search operator ignored by Firefly III" operator=`+operator, line)
			}

			return answer(http.StatusNoContent, "", ""), nil
		}), "searchTransactions", map[string][]string{"query": {query}})

		s.Require().NoError(err)
		s.Equal(1, sent)
	})

	s.Run("nothing for a request that is refused", func() {
		err := call(s.noTransport(), "searchTransactions", map[string][]string{"query": {query}, "page": {"x"}})

		s.Require().ErrorIs(err, port.ErrInvalidRequest)
		s.Empty(s.logs.String())
	})

	s.Run("nothing from Validate", func() {
		api := s.api(s.noTransport())
		api.table = client.Bindings()

		s.Require().NoError(api.Validate(port.FireflyRequest{
			OperationID: "searchTransactions", Query: map[string][]string{"query": {query}},
		}))
		s.Empty(s.logs.String())
	})

	s.Run("nothing for another search", func() {
		err := call(roundTrip(func(*http.Request) (*http.Response, error) {
			return answer(http.StatusNoContent, "", ""), nil
		}), "searchAccounts", map[string][]string{"query": {query}, "field": {"name"}})

		s.Require().NoError(err)
		s.NotContains(s.logs.String(), "level=WARN")
	})

	s.Run("warns once about a list of several pages", func() {
		server := answers(
			pageOf(1, 3, 3, transaction("1", "1")), pageOf(2, 3, 3, transaction("1", "1")),
			pageOf(1, 3, 3, transaction("1", "1")), pageOf(3, 3, 3, transaction("2", "2")),
		)
		api := s.api(server)
		api.table = client.Bindings()

		_, err := api.CallAll(s.T().Context(), port.FireflyRequest{
			OperationID: opSearchTransactions, Query: map[string][]string{"query": {"foo:1 bar:2 foo:3"}},
		})

		s.Require().NoError(err)
		s.Len(server.queries, 4)
		s.Equal(2, strings.Count(s.logs.String(), "level=WARN"))
		s.Equal(1, strings.Count(s.logs.String(), "operator=foo"))
		s.Equal(1, strings.Count(s.logs.String(), "operator=bar"))
	})
}

// TestEmptyValueWarning has queries that Firefly III applies with an empty value.
func (s *APISuite) TestEmptyValueWarning() {
	const (
		ignored  = `msg="search operator ignored by Firefly III" operator=`
		operator = `msg="search operator with an empty value, which can match every transaction" operator=`
		word     = `msg="empty word in quotes matches every transaction, or none if a dash negates it"`
	)
	for query, want := range map[string][]string{
		"type:withdrawal description_contains:":   {operator + "description_contains"},
		`type:withdrawal -Description_Is:"" x`:    {operator + "description_is"},
		`type:withdrawal ""`:                      {word},
		`"" tag_is:"" " " type:`:                  {word, operator + "tag_is", operator + "type"},
		`type:withdrawal "`:                       nil,
		"foo:1 tag_is: type:":                     {ignored + "foo", ignored + "tag_is", operator + "type"},
		`tag_is: type:x tag_is:""`:                {ignored + "tag_is", operator + "tag_is"},
		"foo:":                                    {ignored + "foo"},
		"user_action:":                            {ignored + "user_action"},
		`type:withdrawal "a b" tag_is:x -notes:0`: nil,
	} {
		s.Run(query, func() {
			api := s.api(roundTrip(func(*http.Request) (*http.Response, error) {
				return answer(http.StatusNoContent, "", ""), nil
			}))
			api.table = client.Bindings()

			_, err := api.Call(s.T().Context(), port.FireflyRequest{
				OperationID: opSearchTransactions, Query: map[string][]string{"query": {query}},
			})

			s.Require().NoError(err)
			var warnings []string
			for line := range strings.Lines(s.logs.String()) {
				if _, text, ok := strings.Cut(strings.TrimSpace(line), "level=WARN "); ok {
					warnings = append(warnings, text)
				}
			}
			s.Equal(want, warnings)
		})
	}
}
