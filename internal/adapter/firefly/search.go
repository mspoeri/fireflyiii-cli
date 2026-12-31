package firefly

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// opSearchTransactions is the ID of the operation whose query has search operators.
const opSearchTransactions = "searchTransactions"

// paramQuery is the name of its query parameter for the text of the search.
const paramQuery = "query"

// searchOperators holds the names of the search operators of Firefly III 6.7.25, aliases included, separated by white
// space: the keys of operators in config/search.php of firefly-iii/firefly-iii. The API does not list them. The
// contract test search-operators compares them with the server.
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

// operatorsWithoutEffect holds the names in searchOperators that Firefly III 6.7.25 knows but never applies, separated
// by white space: their branch in updateCollector of OperatorQuerySearch.php only writes a log line.
const operatorsWithoutEffect = `user_action`

// yesOrNoOperators holds the names in searchOperators whose value Firefly III 6.7.25 takes for true unless it is false,
// separated by white space: needs_context is false in config/search.php. The contract test search-operators compares
// them with the server.
const yesOrNoOperators = `
account_is_cash any_external_id any_external_url any_notes destination_is_cash exists has_any_bill has_any_budget
has_any_category has_any_external_id has_any_external_url has_any_notes has_any_subscription has_any_tag
has_attachments has_foreign_amount has_no_attachments has_no_bill has_no_budget has_no_category has_no_subscription
has_no_tag has_notes no_external_id no_external_url no_notes reconciled source_is_cash
`

// amountOperators holds the names in searchOperators whose value is an amount, separated by white space.
const amountOperators = `
amount amount_exactly amount_is amount_less amount_max amount_min amount_more foreign_amount foreign_amount_is
foreign_amount_less foreign_amount_max foreign_amount_min foreign_amount_more less more
`

// amountValue matches what Firefly III 6.7.25 reads as an amount. It takes any other text for 0, or fails on it.
var amountValue = regexp.MustCompile(`^ *[+-]?(\d+[.,]?\d*|[.,]\d+) *$`)

// The names in searchOperators on which Firefly III 6.7.25 ends with a server error: updateCollector of
// OperatorQuerySearch.php has no branch for them, or none for the negated operator.
const (
	operatorCreatedOn  = "created_on"
	operatorUpdatedOn  = "updated_on"
	operatorSepaCT     = "sepa_ct_is"
	operatorUserAction = "user_action"
)

// misreadOperator says which operator in query makes Firefly III fail or find something else, and what to use instead.
// It is empty if there is none. An operator that Firefly III loses does no harm.
func misreadOperator(query string) string {
	reason := ""
	searchNames(query, func(t searchTerm) bool {
		if reason == "" && t.applied {
			if reason = failingTerm(t); reason == "" {
				reason = misreadValue(t)
			}
		}

		return false
	})

	return reason
}

// failingTerm returns the reason if Firefly III ends with a server error on t.
func failingTerm(t searchTerm) string {
	reason := fmt.Sprintf("Firefly III fails on the operator %q", t.name)
	switch {
	case t.name == operatorCreatedOn:
		return reason + "; use created_at_on"
	case t.name == operatorUpdatedOn:
		return reason + "; use updated_at_on"
	case t.negated && (t.name == operatorSepaCT || t.name == operatorUserAction):
		return reason + " if a dash negates it; put a value that starts with a dash in quotes"
	default:
		return ""
	}
}

// misreadValue returns the reason if Firefly III 6.7.25 takes the value of t for another one. An empty value only leads
// to a warning, see emptySearchTerms.
func misreadValue(t searchTerm) string {
	switch {
	case trimText(t.value) == "":
		return ""
	case isOneOf(t.name, amountOperators) && !amountValue.MatchString(t.value):
		return fmt.Sprintf("the operator %q needs a number such as 1234.56, and Firefly III does not read %q as one",
			t.name, t.value)
	case !isOneOf(t.name, yesOrNoOperators):
		return ""
	case t.value != "true" && t.value != "false":
		return fmt.Sprintf("the operator %q needs true or false, and Firefly III takes %q for true", t.name, t.value)
	}
	if (strings.HasSuffix(t.name, "_external_id") || strings.HasSuffix(t.name, "_external_url")) &&
		(strings.HasPrefix(t.name, "no_") == (t.value == "true")) != t.negated {
		return fmt.Sprintf("Firefly III cannot search for a missing external ID or URL: with the operator %q, it also "+
			"finds transactions that have one", t.name)
	}

	return ""
}

// isOneOf tells whether names, separated by white space, contain name.
func isOneOf(name, names string) bool { return slices.Contains(strings.Fields(names), name) }

// ignoredSearchOperators returns the operators in query that Firefly III drops: names that it does not know or never
// applies, and any name that it loses because another name or a bracket follows before a value. Each name is there
// once, in the order of the query and in lower case.
func ignoredSearchOperators(query string) []string {
	effective := effectiveOperators()

	return searchNames(query, func(t searchTerm) bool {
		return t.name != "" && (!t.applied || !effective[t.name])
	})
}

// effectiveOperators returns the operators that Firefly III applies.
func effectiveOperators() map[string]bool {
	effective := map[string]bool{}
	for name := range strings.FieldsSeq(searchOperators) {
		effective[name] = true
	}
	for name := range strings.FieldsSeq(operatorsWithoutEffect) {
		delete(effective, name)
	}

	return effective
}

// emptySearchTerms returns the operators in query that Firefly III applies with an empty value, and "" for an empty
// word in quotes. Each one is there once, in the order of the query, and names are in lower case. A value of only
// invisible characters counts as empty too, because a database can take it for that.
func emptySearchTerms(query string) []string {
	return searchNames(query, func(t searchTerm) bool {
		return t.applied && (t.name != "" || t.quoted) && trimText(t.value) == ""
	})
}

// hasLoneQuote tells whether query ends with an opening quote that belongs to no operator. Firefly III drops it, so it
// changes nothing, but something is missing.
func hasLoneQuote(query string) bool {
	return len(searchNames(query, func(t searchTerm) bool { return t.quoted && !t.applied })) > 0
}

// CheckQuery is [port.TextRules.CheckQuery].
func (*API) CheckQuery(query string) error {
	if reason := misreadOperator(query); reason != "" {
		return &port.QueryError{Reason: reason}
	}
	if ignored := ignoredSearchOperators(query); len(ignored) > 0 {
		// The same name with a value tells whether the name or the missing value is the reason.
		if len(ignoredSearchOperators(ignored[0]+":x")) == 0 {
			return &port.QueryError{Reason: fmt.Sprintf("the operator %q has no value in front of the next operator or "+
				"bracket, so Firefly III ignores it", ignored[0])}
		}

		return &port.QueryError{Reason: fmt.Sprintf("this version of ff3 does not know the operator %q, "+
			"or knows that Firefly III ignores it", ignored[0])}
	}
	if hasLoneQuote(query) {
		return &port.QueryError{Reason: "the quote at the end has no text behind it"}
	}
	switch empty := emptySearchTerms(query); {
	case len(empty) == 0:
		return nil
	case empty[0] == "":
		return &port.QueryError{Reason: "an empty word in quotes matches every transaction, or none if a dash negates it"}
	default:
		return &port.QueryError{Reason: fmt.Sprintf("the operator %q has an empty value", empty[0])}
	}
}

// searchNames returns the names of the terms in query that match, each once, in the order of the query.
func searchNames(query string, match func(t searchTerm) bool) []string {
	var names []string
	seen := map[string]bool{}
	scan := queryScan{query: cleanLine(query)}
	for scan.pos < len(scan.query) {
		scan.term(func(t searchTerm) {
			t.name = strings.Map(lowerASCII, t.name)
			if !seen[t.name] && match(t) {
				seen[t.name] = true
				names = append(names, t.name)
			}
		})
	}

	return names
}

// warnSearch logs the parts of a transaction search that make it find something else than intended: the operators that
// Firefly III drops without an error, and the operators and words that it applies with an empty value.
func (a *API) warnSearch(ctx context.Context, operationID string, query map[string][]string) {
	if operationID != opSearchTransactions {
		return
	}
	text := strings.Join(query[paramQuery], " ")
	for _, name := range ignoredSearchOperators(text) {
		a.logger.WarnContext(ctx, "search operator ignored by Firefly III", slog.String("operator", name))
	}
	effective := effectiveOperators()
	for _, name := range emptySearchTerms(text) {
		switch {
		case name == "":
			a.logger.WarnContext(ctx, "empty word in quotes matches every transaction, or none if a dash negates it")
		case effective[name]:
			a.logger.WarnContext(ctx, "search operator with an empty value, which can match every transaction",
				slog.String("operator", name))
		default: // ignored, whatever its value is
		}
	}
}

// lowerASCII is strtolower of PHP for one character. [strings.ToLower] would also turn other letters, such as the
// Turkish İ, into ASCII, and an unknown name into a known one.
func lowerASCII(r rune) rune {
	if 'A' <= r && r <= 'Z' {
		return r - 'A' + 'a'
	}

	return r
}

// searchTerm is a part of a search query: an operator with its value, or a word.
type searchTerm struct {
	// name is the operator, empty for a word, a bracket and the end of the query.
	name string
	// value is the value of the operator or the word.
	value string
	// quoted tells whether value was in quotes.
	quoted bool
	// applied is false for an operator that Firefly III loses, for a bracket, and for an opening quote at the end of the
	// query that belongs to no operator.
	applied bool
	// negated tells whether Firefly III excludes what the term finds. A dash in front of any name or of the value of a
	// term negates the term, and one in front of a bracket turns around everything in it.
	negated bool
}

// fieldValue removes what createNode in QueryParser.php removes from the value of an operator, except for a backslash
// in front of a quote. The result is empty if the value of Firefly III is empty.
func fieldValue(token string) string {
	return strings.TrimRight(strings.TrimLeft(token, `:"`), `"`)
}

// queryScan splits a search query into terms as QueryParser.php of Firefly III 6.7.25 does. An open bracket is only an
// entry in a list, so a deep query needs no stack. Every special character is ASCII, so the scan can go byte by byte.
type queryScan struct {
	query string
	pos   int
	// groups tells for each open bracket whether its content is negated, with the brackets around it.
	groups []bool
}

// term reads up to the end of the next term and calls report for every name in it, or once without a name. A name is
// applied if a value or the end of the query follows. Firefly III loses it if another name or a bracket comes first.
func (s *queryScan) term(report func(t searchTerm)) {
	t := searchTerm{}
	group := len(s.groups) > 0 && s.groups[len(s.groups)-1]
	dash := false
	for s.pos < len(s.query) {
		dash = s.skip() || dash
		t.negated = dash != group
		start := s.pos
		opened, text := s.open()
		if opened != 0 {
			if opened == '(' {
				s.groups = append(s.groups, t.negated)
			}
			t.value, t.quoted = text, opened == '"'
			t.applied = t.quoted && (t.name != "" || s.query[start:s.pos] != `"`)
			report(t.changed())

			return
		}
		token, end := s.token()
		if end != ':' {
			t.value, t.applied = token, token != "" || end == 0
			report(t.changed())

			return
		}
		report(t)
		t.name = token
	}
	t.applied = true
	report(t)
}

// changed returns t with the value as Firefly III applies it.
func (t searchTerm) changed() searchTerm {
	if t.name != "" {
		t.value = fieldValue(t.value)
	}

	return t
}

// skip moves behind the characters that do not belong to a token, and tells whether a dash was among them.
func (s *queryScan) skip() bool {
	rest := s.query[s.pos:]
	skipped := rest[:len(rest)-len(strings.TrimLeft(rest, " -"))]
	s.pos += len(skipped)

	return strings.Contains(skipped, "-")
}

// open moves behind an opening bracket or a quoted text and returns the first character of it, or 0 if there is
// neither. The text is returned without its quotes.
func (s *queryScan) open() (byte, string) {
	switch {
	case strings.HasPrefix(s.query[s.pos:], "("):
		s.pos++

		return '(', ""
	case strings.HasPrefix(s.query[s.pos:], `"`):
		return '"', s.quoted()
	default:
		return 0, ""
	}
}

// token returns the text up to the character that ends it, and this character, or 0 at the end of the query. A colon
// makes the text a name. It moves behind the character.
func (s *queryScan) token() (string, byte) {
	start := s.pos
	for ; s.pos < len(s.query); s.pos++ {
		char := s.query[s.pos]
		switch {
		case char == ')' && len(s.groups) > 0:
			s.groups = s.groups[:len(s.groups)-1]
		case char == ' ', char == ':' && s.pos > start:
		default:
			continue
		}
		s.pos++

		return s.query[start : s.pos-1], char
	}

	return s.query[start:], 0
}

// quoted moves from an opening quote to behind the closing one, or to the end of the query without one, and returns the
// text between them. A quote after a single backslash does not close; after two backslashes it does.
func (s *queryScan) quoted() string {
	start := s.pos + 1
	for s.pos++; s.pos < len(s.query); s.pos++ {
		if s.query[s.pos] == '"' && (s.query[s.pos-1] != '\\' || s.query[s.pos-2] == '\\') {
			s.pos++

			return s.query[start : s.pos-1]
		}
	}

	return s.query[start:]
}
