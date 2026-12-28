package firefly

import (
	"context"
	"log/slog"
	"strings"
	"unicode"
)

// opSearchTransactions is the ID of the operation whose query has search operators.
const opSearchTransactions = "searchTransactions"

// searchOperators holds the names of the search operators of Firefly III 6.7.23, aliases included, separated by white
// space: the keys of operators in config/search.php of firefly-iii/firefly-iii. The API does not list them. The
// end-to-end check search-operators compares them with the server.
const searchOperators = `
account_contains account_ends account_id account_is account_is_cash account_nr_contains account_nr_ends account_nr_is
account_nr_starts account_starts after amount amount_exactly amount_is amount_less amount_max amount_min amount_more
any_external_id any_external_url any_notes attachment attachment_is attachment_name attachment_name_contains
attachment_name_ends attachment_name_is attachment_name_starts attachment_notes attachment_notes_are
attachment_notes_contain attachment_notes_contains attachment_notes_end attachment_notes_ends attachment_notes_start
attachment_notes_starts before bill bill_contains bill_ends bill_is bill_starts book_date book_date_after
book_date_before book_date_is book_date_on budget budget_contains budget_ends budget_is budget_starts category
category_contains category_ends category_is category_starts created_at created_at_after created_at_before
created_at_is created_at_on created_on created_on_after created_on_before created_on_on currency_is date date_after
date_before date_is date_on description description_contains description_ends description_is description_starts
destination destination_account_contains destination_account_ends destination_account_id destination_account_is
destination_account_nr_contains destination_account_nr_ends destination_account_nr_is destination_account_nr_starts
destination_account_starts destination_balance_gt destination_balance_gte destination_balance_is
destination_balance_lt destination_balance_lte destination_is_cash due_date due_date_after due_date_before due_date_is
due_date_on exists external_id external_id_contains external_id_ends external_id_is external_id_starts external_url
external_url_contains external_url_ends external_url_is external_url_starts foreign_amount foreign_amount_is
foreign_amount_less foreign_amount_max foreign_amount_min foreign_amount_more foreign_currency_is from
from_account_contains from_account_ends from_account_is from_account_nr_contains from_account_nr_ends
from_account_nr_is from_account_nr_starts from_account_starts has_any_bill has_any_budget has_any_category
has_any_external_id has_any_external_url has_any_notes has_any_subscription has_any_tag has_attachments
has_foreign_amount has_no_attachments has_no_bill has_no_budget has_no_category has_no_subscription has_no_tag
has_notes id interest_date interest_date_after interest_date_before interest_date_is interest_date_on
internal_reference internal_reference_contains internal_reference_ends internal_reference_is internal_reference_starts
invoice_date invoice_date_after invoice_date_before invoice_date_is invoice_date_on journal_id less more
no_external_id no_external_url no_notes notes notes_are notes_contain notes_contains notes_end notes_ends notes_is
notes_start notes_starts on payment_date payment_date_after payment_date_before payment_date_is payment_date_on
process_date process_date_after process_date_before process_date_is process_date_on reconciled recurrence_id
sepa_ct_is source source_account_contains source_account_ends source_account_id source_account_is
source_account_nr_contains source_account_nr_ends source_account_nr_is source_account_nr_starts source_account_starts
source_balance_gt source_balance_gte source_balance_is source_balance_lt source_balance_lte source_is_cash
subscription subscription_contains subscription_ends subscription_is subscription_starts tag tag_contains tag_ends
tag_is tag_is_not tag_starts to to_account_contains to_account_ends to_account_is to_account_nr_contains
to_account_nr_ends to_account_nr_is to_account_nr_starts to_account_starts transaction_type type updated_at
updated_at_after updated_at_before updated_at_is updated_at_on updated_on updated_on_after updated_on_before
updated_on_on user_action
`

// operatorsWithoutEffect holds the names in searchOperators that Firefly III 6.7.23 knows but never applies, separated
// by white space: their branch in updateCollector of OperatorQuerySearch.php only writes a log line.
const operatorsWithoutEffect = `user_action`

// spaceLike holds the characters that Firefly III replaces by a space, besides the control characters below U+0020.
const spaceLike = "\u007f\u00a0\u1680\u180e\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u200b" +
	"\u202f\u3000\ufeff"

// invisible holds the characters that Laravel trims from both ends of a query, besides those of [unicode.IsSpace]: NUL
// and the rest of INVISIBLE_CHARACTERS in Str.php of Laravel 13.48.
const invisible = "\x00\u00ad\u034f\u061c\u115f\u1160\u17b4\u17b5\u180e\u200b\u200c\u200d\u200e\u200f" +
	"\u2060\u2061\u2062\u2063\u2064\u2065\u206a\u206b\u206c\u206d\u206e\u206f\u2800\u3164\ufeff\uffa0" +
	"\U0001d159\U0001d173\U0001d174\U0001d175\U0001d176\U0001d177\U0001d178\U0001d179\U0001d17a\U000e0020"

// IgnoredSearchOperators returns the operators in query that Firefly III drops: names that it does not know or never
// applies, and any name that it loses because another name or a bracket follows before a value. Each name is there
// once, in the order of the query and in lower case.
func (*API) IgnoredSearchOperators(query string) []string {
	effective := map[string]bool{}
	for name := range strings.FieldsSeq(searchOperators) {
		effective[name] = true
	}
	for name := range strings.FieldsSeq(operatorsWithoutEffect) {
		delete(effective, name)
	}

	var ignored []string
	seen := map[string]bool{}
	report := func(name string, applied bool) {
		name = strings.Map(lowerASCII, name)
		if name == "" || seen[name] || applied && effective[name] {
			return
		}
		seen[name] = true
		ignored = append(ignored, name)
	}
	scan := queryScan{query: cleanQuery(query)}
	for scan.pos < len(scan.query) {
		scan.term(report)
	}

	return ignored
}

// warnIgnoredOperators logs the ignored operators in the query of a transaction search. Firefly III drops them without
// an error, so the search finds something else than intended.
func (a *API) warnIgnoredOperators(ctx context.Context, operationID string, query map[string][]string) {
	if operationID != opSearchTransactions {
		return
	}
	for _, name := range a.IgnoredSearchOperators(strings.Join(query["query"], " ")) {
		a.logger.WarnContext(ctx, "search operator ignored by Firefly III", slog.String("operator", name))
	}
}

// cleanQuery changes a query as Firefly III 6.7.23 does before the search reads it. TrimStrings of Laravel removes
// white space and invisible characters at both ends. Then clearString in ConvertsDataTypes.php turns many characters
// into a space, removes tabs and line feeds, and leaves only two of several combining marks in a row. The spaces that
// this makes at both ends stay here, because the scan skips them.
func cleanQuery(query string) string {
	query = strings.TrimFunc(query, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(invisible, r)
	})
	marks := 0

	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.M, r) {
			marks++
			if marks > 2 {
				return -1
			}

			return r
		}
		marks = 0
		switch {
		case r == '\t' || r == '\n':
			return -1
		case r < ' ' || strings.ContainsRune(spaceLike, r):
			return ' '
		default:
			return r
		}
	}, query)
}

// lowerASCII is strtolower of PHP for one character. [strings.ToLower] would also turn other letters, such as the
// Turkish İ, into ASCII, and an unknown name into a known one.
func lowerASCII(r rune) rune {
	if 'A' <= r && r <= 'Z' {
		return r - 'A' + 'a'
	}

	return r
}

// queryScan splits a search query into terms as QueryParser.php of Firefly III 6.7.23 does. Brackets are only counted,
// so their depth costs nothing. Every special character is ASCII, so the scan can go byte by byte.
type queryScan struct {
	query string
	pos   int
	// depth is the number of open brackets.
	depth int
}

// term reads up to the end of the next term and calls report for every name in it, or for "" without one. A name is
// applied if a value or the end of the query follows. Firefly III loses it if another name or a bracket comes first.
func (s *queryScan) term(report func(name string, applied bool)) {
	name := ""
	for s.pos < len(s.query) {
		if opened := s.open(); opened != 0 {
			report(name, opened == '"')

			return
		}
		token, end := s.token()
		if end != ':' {
			report(name, token != "" || end == 0)

			return
		}
		report(name, false)
		name = token
	}
	report(name, true)
}

// open skips the characters that do not belong to a token. If a bracket or a quoted text follows, it moves behind the
// bracket or the text and returns the first character of it, otherwise 0.
func (s *queryScan) open() byte {
	rest := s.query[s.pos:]
	s.pos += len(rest) - len(strings.TrimLeft(rest, " -"))
	switch {
	case strings.HasPrefix(s.query[s.pos:], "("):
		s.depth++
		s.pos++

		return '('
	case strings.HasPrefix(s.query[s.pos:], `"`):
		s.skipQuoted()

		return '"'
	default:
		return 0
	}
}

// token returns the text up to the character that ends it, and this character, or 0 at the end of the query. A colon
// makes the text a name. It moves behind the character.
func (s *queryScan) token() (string, byte) {
	start := s.pos
	for ; s.pos < len(s.query); s.pos++ {
		char := s.query[s.pos]
		switch {
		case char == ')' && s.depth > 0:
			s.depth--
		case char == ' ', char == ':' && s.pos > start:
		default:
			continue
		}
		s.pos++

		return s.query[start : s.pos-1], char
	}

	return s.query[start:], 0
}

// skipQuoted moves from an opening quote to behind the closing one, or to the end of the query without one. A quote
// after a single backslash does not close; after two backslashes it does.
func (s *queryScan) skipQuoted() {
	for s.pos++; s.pos < len(s.query); s.pos++ {
		if s.query[s.pos] == '"' && (s.query[s.pos-1] != '\\' || s.query[s.pos-2] == '\\') {
			s.pos++

			return
		}
	}
}
