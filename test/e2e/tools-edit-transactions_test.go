//go:build e2e

package e2e_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// This file has the tests of `tools edit-transactions`, further methods of [ToolsSuite]. The command changes every
// transaction that a search finds, so a test on the shared instance searches for a marker that only its own
// transactions have. The queries that find more than intended run on an instance of their own, see
// [ToolsSuite.TestEditQueryRefused].

const (
	// editCommand is the command `tools edit-transactions` as it appears in messages.
	editCommand = "tools edit-transactions"
	// The keys of a change in an output line.
	keyTags     = "tags"
	keyCategory = "category"
	keyNotes    = "notes"
	// maxNoteLength is the number of characters that Firefly III accepts in a note.
	maxNoteLength = 32768
	// maxNameLength is the number of characters that Firefly III accepts in the name of a tag or a category.
	maxNameLength = 255
	// defaultPageSize is the number of entries on a page without a limit; tagPages is a number of tags that needs two.
	defaultPageSize = 50
	tagPages        = defaultPageSize + 10
	// accessLogTimeout is the longest wait for a request in the log of the web server.
	accessLogTimeout = 10 * time.Second
)

// edit is the change of one field of a split: the value before and after it, as the command prints it and as the server
// has it. A value is nil, a string or, for tags, a list.
type edit struct {
	Old any `json:"old"`
	New any `json:"new"`
}

// edits are the changes of one split by [keyTags], [keyCategory] and [keyNotes].
type edits map[string]edit

// texts returns values as a list decoded from JSON has them.
func texts(values ...string) []any {
	list := make([]any, 0, len(values))
	for _, value := range values {
		list = append(list, value)
	}

	return list
}

// bookGroup books a transaction on date in December 2026 on f through the API, not the CLI, with one withdrawal for
// each of splits, whose fields are added to the ones that the server needs. They share a new asset account. It returns
// the splits in the order given; each split must have a description of its own.
func (s *ToolsSuite) bookGroup(f *firefly, date string, splits ...map[string]any) []ownTransaction {
	s.T().Helper()

	account, body := s.storeAccount(f), make([]any, 0, len(splits))
	for _, fields := range splits {
		split := map[string]any{
			"type": "withdrawal", "date": date, "amount": "1", "source_id": account, "destination_name": "e2e edit shop",
		}
		maps.Copy(split, fields)
		body = append(body, split)
	}
	group := s.apiStore(f, "/v1/transactions", s.jsonBody(map[string]any{
		"apply_rules": false, "group_title": "e2e group " + randomSuffix(), "transactions": body,
	}))

	stored := map[string]ownTransaction{}
	for _, split := range s.items(group, "attributes", "transactions") {
		description := s.str(split, "description")
		stored[description] = ownTransaction{
			id: s.str(group, "id"), journal: s.str(split, "transaction_journal_id"), description: description,
			date: s.str(split, "date"), amount: s.str(split, "amount"),
		}
	}
	s.Require().Len(stored, len(splits), "every split needs a description of its own")
	booked := make([]ownTransaction, 0, len(splits))
	for _, fields := range splits {
		booked = append(booked, stored[s.str(fields, "description")])
	}

	return booked
}

// bookOne books a transaction of one split, see [ToolsSuite.bookGroup].
func (s *ToolsSuite) bookOne(f *firefly, date string, fields map[string]any) ownTransaction {
	s.T().Helper()

	return s.bookGroup(f, date, fields)[0]
}

// edit runs `ff3 tools edit-transactions --query query flags...` against f.
func (s *ToolsSuite) edit(f *firefly, query string, flags ...string) dockerResult {
	s.T().Helper()

	return s.run(f, append([]string{"tools", "edit-transactions", "--query", query}, flags...)...)
}

// found returns the journal ids of the splits that the query finds on f, in the order of the search, read through the
// API.
func (s *ToolsSuite) found(f *firefly, query string) []string {
	s.T().Helper()

	var journals []string
	for _, group := range s.apiAll(f, "/v1/search/transactions", url.Values{"query": {query}}) {
		for _, split := range s.items(group, "attributes", "transactions") {
			journals = append(journals, s.str(split, "transaction_journal_id"))
		}
	}

	return journals
}

// snapshot returns all that the API of f tells about the transaction id: its attributes with all splits in their order,
// its attachments, its piggy bank events and the links of its splits. Tags are sorted by name and the other lists by
// ID, because the server does not keep their order.
func (s *ToolsSuite) snapshot(f *firefly, id string) map[string]any {
	s.T().Helper()

	path := "/v1/transactions/" + id
	attributes := s.field(s.apiData(f, path), "attributes")
	links := map[string]any{}
	for _, split := range s.items(attributes, "transactions") {
		sortTexts(s.items(split, keyTags))
		journal := s.str(split, "transaction_journal_id")
		links[journal] = s.allByID(f, "/v1/transaction-journals/"+journal+"/links")
	}

	return map[string]any{
		"attributes":  attributes,
		"attachments": s.allByID(f, path+"/attachments"),
		"events":      s.allByID(f, path+"/piggy-bank-events"),
		"links":       links,
	}
}

// allByID returns the entries of the list path on f, sorted by ID.
func (s *ToolsSuite) allByID(f *firefly, path string) []any {
	s.T().Helper()

	items := s.apiAll(f, path, nil)
	slices.SortFunc(items, func(a, b any) int { return strings.Compare(s.str(a, "id"), s.str(b, "id")) })

	return items
}

// sortTexts sorts a list of strings decoded from JSON.
func sortTexts(list []any) {
	slices.SortFunc(list, func(a, b any) int {
		return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
	})
}

// requireEdited requires that the transaction id on f is as in before, a [ToolsSuite.snapshot], except for its time of
// change and for want, the changes by journal id. want must start from the values in before.
func (s *ToolsSuite) requireEdited(f *firefly, id string, before map[string]any, want map[string]edits) {
	s.T().Helper()

	after := s.snapshot(f, id)
	attributes, ok := s.field(before, "attributes").(map[string]any)
	s.Require().True(ok)
	attributes["updated_at"] = s.field(after, "attributes", "updated_at")
	left := maps.Clone(want)
	splitsAfter := s.items(after, "attributes", "transactions")
	for i, item := range s.items(before, "attributes", "transactions") {
		split, ok := item.(map[string]any)
		s.Require().True(ok)
		journal := s.str(split, "transaction_journal_id")
		for key, change := range want[journal] {
			field := key
			if key == keyCategory {
				field = "category_name"
				s.Require().Greater(len(splitsAfter), i, "splits after the change")
				split["category_id"] = s.field(splitsAfter[i], "category_id")
			}
			s.Require().Equal(sortedValue(change.Old), split[field], "old %s of the test", key)
			split[field] = sortedValue(change.New)
		}
		delete(left, journal)
	}
	s.Require().Empty(left, "journals that are not in the transaction")
	s.Require().Equal(before, after)
}

// sortedValue returns the value of an [edit], a list as a sorted copy.
func sortedValue(value any) any {
	list, ok := value.([]any)
	if !ok {
		return value
	}
	list = append([]any{}, list...)
	sortTexts(list)

	return list
}

// editLine returns the output line of the command for the result, the split and its changes.
func (s *ToolsSuite) editLine(result string, split ownTransaction, changes edits) string {
	s.T().Helper()

	return s.jsonBody(map[string]any{
		"command": editCommand, "result": result, "id": split.id, "journal_id": split.journal,
		"description": split.description, "date": split.date, "amount": split.amount, "changes": changes,
	})
}

// editLines returns the decoded lines of text, the output of the command. The tags in them are sorted, because their
// order has no meaning.
func (s *ToolsSuite) editLines(text string) []map[string]any {
	s.T().Helper()

	s.Require().True(text == "" || strings.HasSuffix(text, "\n"), "end of the output: %q", text)
	lines := []map[string]any{}
	for raw := range strings.Lines(text) {
		line, ok := s.decodeJSON([]byte(raw)).(map[string]any)
		s.Require().True(ok, "line %q", raw)
		changes, ok := s.field(line, "changes").(map[string]any)
		s.Require().True(ok, "changes in %q", raw)
		if _, ok := changes[keyTags]; ok {
			sortTexts(s.items(changes, keyTags, "old"))
			sortTexts(s.items(changes, keyTags, "new"))
		}
		lines = append(lines, line)
	}

	return lines
}

// requireEditLines requires exit code 0 and exactly the lines want on stdout, in their order. Without want, stdout must
// be empty.
func (s *ToolsSuite) requireEditLines(res dockerResult, want ...string) {
	s.T().Helper()

	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
	var text strings.Builder
	for _, line := range want {
		text.WriteString(line + "\n")
	}
	s.Require().Equal(s.editLines(text.String()), s.editLines(res.stdout), "stderr:\n%s", res.stderr)
}

// apiRequest matches a request to the API in the access log of the web server.
var apiRequest = regexp.MustCompile(`"([A-Z]+ /api/v1/\S*) HTTP/`)

// requestsDuring returns the requests to the API that f got while run was running, for example
// `PUT /api/v1/transactions/12`, from the access log of its web server.
func (s *ToolsSuite) requestsDuring(f *firefly, run func()) []string {
	s.T().Helper()

	first := s.markLog(f)
	run()
	last := s.markLog(f)

	var log string
	s.Require().Eventually(func() bool {
		res, err := docker(s.T().Context(), "logs", f.name)
		log = res.stdout

		return err == nil && strings.Contains(log, last)
	}, accessLogTimeout, 200*time.Millisecond, "no request with %s in the log", last)
	_, log, ok := strings.Cut(log, first)
	s.Require().True(ok, "no request with %s in the log", first)
	log, _, _ = strings.Cut(log, last)

	matches := apiRequest.FindAllStringSubmatch(log, -1)
	requests := make([]string, 0, len(matches))
	for _, match := range matches {
		requests = append(requests, match[1])
	}
	// The request with the second mark is cut off in its middle, so it does not match.
	return requests
}

// markLog sends a request to f that only leaves a unique text in its access log, and returns the text.
func (s *ToolsSuite) markLog(f *firefly) string {
	s.T().Helper()

	mark := "e2e-mark-" + randomSuffix()
	status, _ := s.api(f, http.MethodGet, "/v1/about?"+mark, "")
	s.Require().Equal(http.StatusOK, status)

	return mark
}

// changing returns the requests that are not a GET.
func changing(requests []string) []string {
	return slices.DeleteFunc(slices.Clone(requests), func(request string) bool {
		return strings.HasPrefix(request, http.MethodGet+" ")
	})
}

// requireSilent requires that the command with flags finds nothing to change on f: it prints nothing, ends with exit
// code 0 and sends no change, with and without `--dry-run`.
func (s *ToolsSuite) requireSilent(f *firefly, query string, flags ...string) {
	s.T().Helper()

	requests := s.requestsDuring(f, func() {
		for _, dry := range [][]string{{dryRun}, nil} {
			s.requireEditLines(s.edit(f, query, slices.Concat(dry, flags)...))
		}
	})
	s.Require().NotEmpty(requests, "the log must show at least the search")
	s.Require().Empty(changing(requests))
}

func (s *ToolsSuite) TestEdit() {
	shared := s.env.shared

	s.Run("one run changes tags, category and note, and prints the old and the new values", func() {
		marker := newSearchMarker()
		keep, drop, add := marker+" keep", marker+" drop", marker+" add"
		category := "e2e category " + marker
		categoryID := s.str(s.apiStore(shared, "/v1/categories", s.jsonBody(map[string]string{"name": category})), "id")
		split := s.bookOne(shared, "2026-12-07", map[string]any{
			"description": `"quoted" <ü> & ` + marker, "tags": []string{keep, drop},
			"category_name": category + " old", "notes": "first\nsecond",
		})
		before := s.snapshot(shared, split.id)
		want := edits{
			keyTags:     {Old: texts(keep, drop), New: texts(keep, add)},
			keyCategory: {Old: category + " old", New: category},
			keyNotes:    {Old: "first\nsecond", New: "first\nsecond\n\nchecked"},
		}

		res := s.edit(shared, marker, "--add-tag", add, "--remove-tag", drop, "--category", category, "--append-note",
			"checked")

		s.requireEditLines(res, s.editLine("ok", split, want))
		s.requireEdited(shared, split.id, before, map[string]edits{split.journal: want})
		stored := s.items(s.apiData(shared, "/v1/transactions/"+split.id), "attributes", "transactions")[0]
		s.Equal(categoryID, s.str(stored, "category_id"), "the category that is there must be used")
	})

	s.Run("a split without tags, category and note gets them, and several tags are added at once", func() {
		marker := newSearchMarker()
		split := s.bookOne(shared, "2026-12-07", map[string]any{"description": marker})
		before := s.snapshot(shared, split.id)
		want := edits{
			// A comma does not divide a tag, and a tag that is given twice is added once.
			keyTags:     {Old: texts(), New: texts(marker+" a", marker+" b, c")},
			keyCategory: {Old: nil, New: marker + " new"},
			keyNotes:    {Old: nil, New: "checked"},
		}

		res := s.edit(shared, marker, "--add-tag", marker+" a", "--add-tag", marker+" b, c", "--add-tag", marker+" a",
			"--category", marker+" new", "--append-note", "checked")

		s.requireEditLines(res, s.editLine("ok", split, want))
		s.requireEdited(shared, split.id, before, map[string]edits{split.journal: want})
	})

	s.Run("removing the only tag leaves an empty list", func() {
		marker := newSearchMarker()
		split := s.bookOne(shared, "2026-12-07", map[string]any{"description": marker, "tags": []string{marker}})
		before := s.snapshot(shared, split.id)
		want := edits{keyTags: {Old: texts(marker), New: texts()}}

		s.requireEditLines(s.edit(shared, marker, "--remove-tag", marker), s.editLine("ok", split, want))
		s.requireEdited(shared, split.id, before, map[string]edits{split.journal: want})
	})

	s.Run("only the values that change are printed", func() {
		marker := newSearchMarker()
		split := s.bookOne(shared, "2026-12-07", map[string]any{
			"description": marker, "tags": []string{marker}, "notes": "checked",
		})
		before := s.snapshot(shared, split.id)
		want := edits{keyCategory: {Old: nil, New: marker}}

		res := s.edit(shared, marker, "--add-tag", marker, "--remove-tag", marker+" none", "--category", marker,
			"--append-note", "checked")

		s.requireEditLines(res, s.editLine("ok", split, want))
		s.requireEdited(shared, split.id, before, map[string]edits{split.journal: want})
	})

	s.Run("a search without a hit prints nothing and changes nothing", func() {
		s.requireSilent(shared, newSearchMarker(), "--category", "e2e unused")
	})
}

// TestEditKeepsTheRest compares everything that the API knows about a transaction before and after the change.
func (s *ToolsSuite) TestEditKeepsTheRest() {
	shared := s.env.shared

	s.Run("splits that do not match, and all other values of the one that does, stay", func() {
		marker := newSearchMarker()
		splits, other := s.bookFullSplits(shared, marker)
		before, beforeOther := s.snapshot(shared, splits[0].id), s.snapshot(shared, other.id)
		s.Require().Equal([]string{splits[1].journal}, s.found(shared, marker), "the search finds only the one split")
		want := edits{
			keyTags:     {Old: texts(marker+"-1", marker+"-2"), New: texts(marker+"-2", marker+"-3")},
			keyCategory: {Old: marker + " old", New: marker + " new"},
			keyNotes:    {Old: "first\nsecond", New: "first\nsecond\n\nchecked"},
		}

		// The other splits have the tag that is removed, too.
		res := s.edit(shared, marker, "--add-tag", marker+"-3", "--remove-tag", marker+"-1",
			"--category", marker+" new", "--append-note", "checked")

		s.requireEditLines(res, s.editLine("ok", splits[1], want))
		s.requireEdited(shared, splits[0].id, before, map[string]edits{splits[1].journal: want})
		s.Equal(beforeOther, s.snapshot(shared, other.id), "a transaction that the search does not find")
	})

	s.Run("a transfer into a piggy bank with a foreign amount keeps both", func() {
		marker := newSearchMarker()
		saving := s.storeAccount(shared)
		piggy := s.storePiggyBank(shared, saving)
		split := s.bookOne(shared, "2026-12-07", map[string]any{
			"type": "transfer", "description": marker, "destination_id": saving, "destination_name": nil, "amount": "3",
			"foreign_amount": "4", "foreign_currency_code": "USD", "piggy_bank_id": json.Number(piggy),
		})
		before, beforePiggy := s.snapshot(shared, split.id), s.apiData(shared, "/v1/piggy-banks/"+piggy)
		s.Require().Len(s.items(before, "events"), 1, "the transfer must have a piggy bank event")
		want := edits{keyTags: {Old: texts(), New: texts(marker)}}

		s.requireEditLines(s.edit(shared, marker, "--add-tag", marker), s.editLine("ok", split, want))
		s.requireEdited(shared, split.id, before, map[string]edits{split.journal: want})
		s.Equal(beforePiggy, s.apiData(shared, "/v1/piggy-banks/"+piggy))
	})
}

// bookFullSplits books a transaction of three splits on f that have a value in every field a user can set, with an
// attachment and a link each. Only the second one has marker in its description, and it is reconciled. All have the
// tags marker-1 and marker-2. The other transaction that it returns is the one the links lead to.
func (s *ToolsSuite) bookFullSplits(f *firefly, marker string) ([]ownTransaction, ownTransaction) {
	s.T().Helper()

	budget := s.storeBudget(f)
	bill, _ := s.storeBill(f, "bills", "2026-01-01")
	full := func(description, amount string) map[string]any {
		return map[string]any{
			"description": description, "amount": amount, "foreign_amount": "15.55", "foreign_currency_code": "USD",
			"budget_id": budget, "bill_id": bill, "category_name": marker + " old", "notes": "first\nsecond",
			"tags": []string{marker + "-1", marker + "-2"}, "internal_reference": "ref " + amount,
			"external_id": "ext " + amount, "external_url": "https://example.com/" + amount,
			"interest_date": "2026-12-01", "book_date": "2026-12-02", "process_date": "2026-12-03",
			"due_date": "2026-12-04", "payment_date": "2026-12-05", "invoice_date": "2026-12-06", "sepa_cc": "cc",
		}
	}
	matching := full("e2e "+marker, "12.34")
	matching["reconciled"] = true
	splits := s.bookGroup(f, "2026-12-07T13:14:15+00:00",
		full("e2e first "+randomSuffix(), "1.01"), matching, full("e2e last "+randomSuffix(), "2.02"))
	other := s.bookOne(f, "2026-12-07", full("e2e other "+randomSuffix(), "3.03"))
	for _, split := range splits {
		s.storeAttachment(f, "TransactionJournal", split.journal)
		s.storeLink(f, refund, split, other)
	}

	return splits, other
}

// TestEditNames fixes how the names of tags and categories are compared. PostgreSQL, which the tests use, distinguishes
// upper and lower case, but other databases of Firefly III do not. So that a preview is true on all of them, the
// command refuses a name that exists only in another case.
func (s *ToolsSuite) TestEditNames() {
	shared := s.env.shared

	for flag, store := range map[string]func(name string){
		"--add-tag":  func(name string) { s.apiStore(shared, "/v1/tags", s.jsonBody(map[string]string{"tag": name})) },
		"--category": func(name string) { s.apiStore(shared, "/v1/categories", s.jsonBody(map[string]string{"name": name})) },
	} {
		s.Run(flag+" with a name that exists only in another case is refused, and nothing changes", func() {
			marker := newSearchMarker()
			existing := strings.ToUpper(marker)
			store(existing)
			split := s.bookOne(shared, "2026-12-07", map[string]any{"description": marker})

			// The other change is possible, but must not be made either.
			s.requireNameRefused(shared, split, marker, existing, flag, marker, "--append-note", "checked")
		})
	}

	s.Run("a tag in another case is found on every page of the tags", func() {
		marker := newSearchMarker()
		tags := make([]string, 0, tagPages)
		for range tagPages {
			tags = append(tags, "E2E tag "+randomSuffix())
		}
		split := s.bookOne(shared, "2026-12-07", map[string]any{"description": marker, "tags": tags})
		last := ""
		for i, item := range s.apiAll(shared, "/v1/tags", nil) {
			if name := s.str(item, "attributes", "tag"); i >= defaultPageSize && slices.Contains(tags, name) {
				last = name
			}
		}
		s.Require().NotEmpty(last, "a tag of the test after the first page")

		s.requireNameRefused(shared, split, marker, last, "--add-tag", strings.ToLower(last))
	})

	s.Run("the exact name is used if it exists in another case too", func() {
		marker := newSearchMarker()
		upper := strings.ToUpper(marker)
		s.apiStore(shared, "/v1/tags", s.jsonBody(map[string]string{"tag": marker}))
		s.apiStore(shared, "/v1/categories", s.jsonBody(map[string]string{"name": marker}))
		split := s.bookOne(shared, "2026-12-07", map[string]any{
			"description": "e2e " + marker, "tags": []string{upper}, "category_name": upper,
		})
		before := s.snapshot(shared, split.id)
		want := edits{
			keyTags:     {Old: texts(upper), New: texts(upper, marker)},
			keyCategory: {Old: upper, New: marker},
		}

		s.requireEditLines(s.edit(shared, marker, "--add-tag", marker, "--category", marker),
			s.editLine("ok", split, want))
		s.requireEdited(shared, split.id, before, map[string]edits{split.journal: want})
		s.requireSilent(shared, marker, "--add-tag", marker, "--category", marker)
	})

	s.Run("a tag is not removed if it is given in another case", func() {
		marker := newSearchMarker()
		split := s.bookOne(shared, "2026-12-07", map[string]any{
			"description": "e2e " + marker, "tags": []string{strings.ToUpper(marker)},
		})
		before := s.snapshot(shared, split.id)

		s.requireSilent(shared, marker, "--remove-tag", marker)
		s.Equal(before, s.snapshot(shared, split.id))
	})

	// Firefly III removes spaces at both ends, and a no-break space inside a category becomes a space.
	s.Run("the names are printed as the server stores them, and a second run finds them", func() {
		marker := newSearchMarker()
		split := s.bookOne(shared, "2026-12-07", map[string]any{"description": marker})
		before := s.snapshot(shared, split.id)
		flags := []string{"--add-tag", " " + marker + " ", "--category", " " + marker + "\u00a0x "}
		want := edits{
			keyTags:     {Old: texts(), New: texts(marker)},
			keyCategory: {Old: nil, New: marker + " x"},
		}

		s.requireEditLines(s.edit(shared, marker, append([]string{dryRun}, flags...)...),
			s.editLine("planned", split, want))
		s.requireEditLines(s.edit(shared, marker, flags...), s.editLine("ok", split, want))
		s.requireEdited(shared, split.id, before, map[string]edits{split.journal: want})
		s.requireSilent(shared, marker, flags...)
	})
}

// requireNameRefused requires that the command with flags fails on f with an error that shows existing, the spelling of
// a name that is there, and leaves split, which the query finds, as it is, with and without `--dry-run`.
func (s *ToolsSuite) requireNameRefused(f *firefly, split ownTransaction, query, existing string, flags ...string) {
	s.T().Helper()

	s.Require().Equal([]string{split.journal}, s.found(f, query))
	before := s.snapshot(f, split.id)
	requests := s.requestsDuring(f, func() {
		for _, dry := range [][]string{{dryRun}, nil} {
			s.requireFailure(s.edit(f, query, slices.Concat(dry, flags)...), 1, `(?m)^error: .*`+word(existing))
		}
	})
	s.Require().Empty(changing(requests))
	s.Require().Equal(before, s.snapshot(f, split.id))
}

func (s *ToolsSuite) TestEditNote() {
	shared := s.env.shared

	// noted is a note and what it becomes, nil if it stays.
	type noted struct{ note, want any }

	// The new note is printed as the server stores it, and a second run finds the text again.
	for name, tc := range map[string]struct {
		text  string
		notes []noted
	}{
		"after one empty line, unless it is the last paragraph already": {"checked", []noted{
			{nil, "checked"},
			{"line", "line\n\nchecked"},
			{"line\n\nchecked", nil},
			{"checked", nil},
			{"unchecked", "unchecked\n\nchecked"},
			{"last line\nchecked", "last line\nchecked\n" + "\nchecked"},
			{"checked\n\nline", "checked\n\nline\n\nchecked"},
		}},
		"with several paragraphs, Markdown and HTML as they are": {"**b** <i>c</i> &amp; d\n- e\n\ntwo", []noted{
			{"# Title\n- a", "# Title\n- a\n\n**b** <i>c</i> &amp; d\n- e\n\ntwo"},
			{"**b** <i>c</i> &amp; d\n- e\n\ntwo", nil},
			{"two", "two\n\n**b** <i>c</i> &amp; d\n- e\n\ntwo"},
		}},
		// Firefly III removes white space around a note and replaces a no-break space and a carriage return by a space.
		"as the server stores it": {" \na\u00a0b\r\nc \n\n", []noted{
			{nil, "a b \nc"},
			{"line", "line\n\na b \nc"},
			{"line\n\na b \nc", nil},
		}},
	} {
		s.Run("the text is appended "+name, func() {
			marker := newSearchMarker()
			wants, befores := map[string]edits{}, map[string]map[string]any{}
			splits := make([]ownTransaction, 0, len(tc.notes))
			for _, n := range tc.notes {
				split := s.bookOne(shared, "2026-12-07", map[string]any{
					"description": marker + " " + randomSuffix(), "notes": n.note,
				})
				splits = append(splits, split)
				befores[split.id] = s.snapshot(shared, split.id)
				if n.want != nil {
					wants[split.journal] = edits{keyNotes: {Old: n.note, New: n.want}}
				}
			}
			var planned, done []string
			for _, split := range s.inSearchOrder(shared, marker, splits...) {
				if want, ok := wants[split.journal]; ok {
					planned = append(planned, s.editLine("planned", split, want))
					done = append(done, s.editLine("ok", split, want))
				}
			}

			s.requireEditLines(s.edit(shared, marker, dryRun, "--append-note", tc.text), planned...)
			s.requireEditLines(s.edit(shared, marker, "--append-note", tc.text), done...)

			for _, split := range splits {
				want := map[string]edits{}
				if changes, ok := wants[split.journal]; ok {
					want[split.journal] = changes
				}
				s.requireEdited(shared, split.id, befores[split.id], want)
			}
			s.requireSilent(shared, marker, "--append-note", tc.text)
		})
	}
}

func (s *ToolsSuite) TestEditDryRun() {
	shared := s.env.shared

	s.Run("a dry run prints the changes of the real run and changes nothing, and a second run is silent", func() {
		marker := newSearchMarker()
		tag, category := marker+" tag", marker+" category"
		flags := []string{"--add-tag", tag, "--category", category}
		oldest := s.bookOne(shared, "2026-12-05", map[string]any{"description": marker + " oldest"})
		done := s.bookOne(shared, "2026-12-06", map[string]any{
			"description": marker + " done", "tags": []string{tag}, "category_name": category + " old",
		})
		newest := s.bookGroup(shared, "2026-12-07", map[string]any{"description": marker + " one"},
			map[string]any{"description": "e2e other " + randomSuffix()}, map[string]any{"description": marker + " two"})
		added := edits{keyTags: {Old: texts(), New: texts(tag)}, keyCategory: {Old: nil, New: category}}
		changed := map[string]edits{
			oldest.journal: added, newest[0].journal: added, newest[2].journal: added,
			done.journal: {keyCategory: {Old: category + " old", New: category}},
		}
		splits := s.inSearchOrder(shared, marker, oldest, done, newest[0], newest[2])
		lines := func(result string) []string {
			out := make([]string, 0, len(splits))
			for _, split := range splits {
				out = append(out, s.editLine(result, split, changed[split.journal]))
			}

			return out
		}
		before := map[string]map[string]any{}
		for _, id := range []string{oldest.id, done.id, newest[0].id} {
			before[id] = s.snapshot(shared, id)
		}

		planned := s.requestsDuring(shared, func() {
			s.requireEditLines(s.edit(shared, marker, append([]string{dryRun}, flags...)...), lines("planned")...)
		})

		s.NotEmpty(planned, "the dry run reads")
		s.Empty(changing(planned), "the dry run must send no change")
		for id, snapshot := range before {
			s.Equal(snapshot, s.snapshot(shared, id), "transaction %s after the dry run", id)
		}
		s.NotContains(s.categories(shared), category)

		sent := s.requestsDuring(shared, func() {
			s.requireEditLines(s.edit(shared, marker, flags...), lines("ok")...)
		})

		s.ElementsMatch([]string{
			"PUT /api/v1/transactions/" + oldest.id, "PUT /api/v1/transactions/" + done.id,
			"PUT /api/v1/transactions/" + newest[0].id,
		}, changing(sent), "one request for each transaction")
		for id, snapshot := range before {
			want := maps.Clone(changed)
			maps.DeleteFunc(want, func(journal string, _ edits) bool {
				return !slices.ContainsFunc(splits, func(split ownTransaction) bool {
					return split.id == id && split.journal == journal
				})
			})
			s.requireEdited(shared, id, snapshot, want)
		}
		s.requireSilent(shared, marker, flags...)
	})

	s.Run("--dry-run needs the address and the token, because it reads the transactions", func() {
		res := runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{},
			"tools", "edit-transactions", "--query", "e2e", "--category", "e2e", dryRun)

		s.requireFailure(res, 2, `(?m)^error: invalid configuration: firefly not configured: `)
	})
}

// foundCount matches the log line of a dry run with the number of splits that the search found.
var foundCount = regexp.MustCompile(`(?m) level=INFO msg="splits found" count=(\d+)$`)

// TestEditExpect takes the number of a dry run for the real run, and uses it again after the search finds more.
func (s *ToolsSuite) TestEditExpect() {
	shared := s.env.shared
	marker := newSearchMarker()
	group := s.bookGroup(shared, "2026-12-07", map[string]any{"description": marker + " one"},
		map[string]any{"description": "e2e other " + randomSuffix()}, map[string]any{"description": marker + " two"})
	single := s.bookOne(shared, "2026-12-06", map[string]any{"description": marker + " three"})
	added := edits{keyCategory: {Old: nil, New: marker}}
	splits := s.inSearchOrder(shared, marker, group[0], group[2], single)
	planned, done := make([]string, 0, len(splits)), make([]string, 0, len(splits))
	for _, split := range splits {
		planned = append(planned, s.editLine("planned", split, added))
		done = append(done, s.editLine("ok", split, added))
	}

	preview := s.edit(shared, marker, "--category", marker, dryRun)

	s.requireEditLines(preview, planned...)
	match := foundCount.FindStringSubmatch(preview.stderr)
	s.Require().NotNil(match, "no number of splits on stderr:\n%s", preview.stderr)
	s.Require().Equal("3", match[1])
	command := []string{"--category", marker, "--expect", match[1]}

	s.requireEditLines(s.edit(shared, marker, command...), done...)

	late := s.bookOne(shared, "2026-12-05", map[string]any{"description": marker + " late"})
	before := s.snapshot(shared, late.id)
	requests := s.requestsDuring(shared, func() {
		s.requireFailure(s.edit(shared, marker, command...), 1, `(?m)^error: .*found 4, expected 3`)
	})

	s.Empty(changing(requests))
	s.Equal(before, s.snapshot(shared, late.id))
}

// inSearchOrder returns splits in the order in which the query finds them on f. The query must find exactly these.
func (s *ToolsSuite) inSearchOrder(f *firefly, query string, splits ...ownTransaction) []ownTransaction {
	s.T().Helper()

	byJournal := map[string]ownTransaction{}
	for _, split := range splits {
		byJournal[split.journal] = split
	}
	journals := s.found(f, query)
	s.Require().ElementsMatch(slices.Collect(maps.Keys(byJournal)), journals, "the splits that the query finds")
	ordered := make([]ownTransaction, 0, len(journals))
	for _, journal := range journals {
		ordered = append(ordered, byJournal[journal])
	}

	return ordered
}

// categories returns the names of all categories on f, read through the API.
func (s *ToolsSuite) categories(f *firefly) []string {
	s.T().Helper()

	items := s.apiAll(f, "/v1/categories", nil)
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, s.str(item, "attributes", "name"))
	}

	return names
}

// TestEditPages has more hits than fit on one page, and pages that end inside a transaction. Every change takes a split
// out of the result of the query, so a command that reads a page after the first change misses splits.
func (s *ToolsSuite) TestEditPages() {
	shared := s.env.shared
	marker := newSearchMarker()
	query := "has_no_category:true " + marker
	const groups, size = 3, 40
	splits := make([]ownTransaction, 0, groups*size)
	for range groups {
		fields := make([]map[string]any, 0, size)
		for range size {
			fields = append(fields, map[string]any{"description": marker + " " + randomSuffix()})
		}
		splits = append(splits, s.bookGroup(shared, "2026-12-07", fields...)...)
	}
	status, first := s.api(shared, http.MethodGet, "/v1/search/transactions?"+url.Values{"query": {query}}.Encode(), "")
	s.Require().Equal(http.StatusOK, status)
	s.Require().NotEqual(json.Number("1"), s.field(first, "meta", "pagination", "total_pages"), "one page is too few")
	want := edits{keyCategory: {Old: nil, New: marker}}
	lines := make([]string, 0, len(splits))
	for _, split := range s.inSearchOrder(shared, query, splits...) {
		lines = append(lines, s.editLine("ok", split, want))
	}

	requests := s.requestsDuring(shared, func() {
		s.requireEditLines(s.edit(shared, query, "--category", marker), lines...)
	})

	s.Len(changing(requests), groups, "one request for each transaction")
	s.Empty(s.found(shared, query))
	for i := range groups {
		stored := s.items(s.apiData(shared, "/v1/transactions/"+splits[i*size].id), "attributes", "transactions")
		s.Len(stored, size, "no split may be lost")
		for _, split := range stored {
			s.Equal(marker, s.field(split, "category_name"))
		}
	}
}

// TestEditFailure makes one change fail with a note that becomes longer than Firefly III accepts.
func (s *ToolsSuite) TestEditFailure() {
	shared := s.env.shared
	marker := newSearchMarker()
	long := strings.Repeat("x", maxNoteLength-1)
	newest := s.bookOne(shared, "2026-12-07", map[string]any{"description": marker + " newest"})
	middle := s.bookGroup(shared, "2026-12-06", map[string]any{"description": marker + " long", "notes": long},
		map[string]any{"description": marker + " short"})
	oldest := s.bookOne(shared, "2026-12-05", map[string]any{"description": marker + " oldest"})
	order := s.inSearchOrder(shared, marker, newest, middle[0], middle[1], oldest)
	before := s.snapshot(shared, middle[0].id)
	beforeNewest, beforeOldest := s.snapshot(shared, newest.id), s.snapshot(shared, oldest.id)
	added := edits{keyNotes: {Old: nil, New: "checked"}}
	changes := map[string]edits{
		newest.journal: added, middle[1].journal: added, oldest.journal: added,
		middle[0].journal: {keyNotes: {Old: long, New: long + "\n\nchecked"}},
	}

	requireFailed := func(res dockerResult, want []ownTransaction) {
		s.Require().Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		s.Require().Regexp(`(?m)^error: `, res.stderr)
		lines := s.editLines(res.stdout)
		s.Require().Len(lines, len(want), "lines on stdout")
		for i, split := range want {
			result := "ok"
			if split.id == middle[0].id {
				result = "failed"
				s.Require().Equal("rejected", s.str(lines[i], "kind"))
				s.Require().Regexp(`may not be greater than 32768 characters`, s.str(lines[i], "error"))
				s.Require().Regexp(`^\{"transactions\.\d+\.notes":\["`, s.jsonBody(s.field(lines[i], "fields")))
				for _, key := range []string{"kind", "error", "fields"} {
					delete(lines[i], key)
				}
			}
			s.Require().JSONEq(s.editLine(result, split, changes[split.journal]), s.jsonBody(lines[i]))
		}
	}

	s.Run("the other transactions are changed, and no split of the failed one is", func() {
		requireFailed(s.edit(shared, marker, "--append-note", "checked"), order)

		s.requireEdited(shared, newest.id, beforeNewest, map[string]edits{newest.journal: added})
		s.requireEdited(shared, oldest.id, beforeOldest, map[string]edits{oldest.journal: added})
		s.Equal(before, s.snapshot(shared, middle[0].id))
	})

	s.Run("a second run tries only the failed transaction again", func() {
		requireFailed(s.edit(shared, marker, "--append-note", "checked"), order[1:3])

		s.Equal(before, s.snapshot(shared, middle[0].id))
	})
}

// TestEditOldData has transactions that the API refuses to create, but that an old version or an import left behind.
// Every update of the first one moves money to another account, so the command must not send any.
func (s *ToolsSuite) TestEditOldData() {
	shared := s.env.shared

	for name, tc := range map[string]struct {
		// change is SQL with the ID of the first journal, of its transaction and of another asset account.
		change  string
		pattern string
	}{
		"different source accounts": {
			"UPDATE transactions SET account_id = %[3]s WHERE transaction_journal_id = %[1]s AND amount < 0",
			`different accounts`,
		},
		"no title": {"UPDATE transaction_groups SET title = NULL WHERE id = %[2]s", `no group title`},
	} {
		s.Run("a split transaction with "+name+" fails unchanged, and the others are changed", func() {
			marker := newSearchMarker()
			old := s.bookGroup(shared, "2026-12-07", map[string]any{"description": "e2e other " + randomSuffix()},
				map[string]any{"description": marker + " old"})
			good := s.bookOne(shared, "2026-12-06", map[string]any{"description": marker + " good"})
			s.sql(shared, fmt.Sprintf(tc.change, old[0].journal, old[0].id, s.storeAccount(shared)))
			before, beforeGood := s.snapshot(shared, old[0].id), s.snapshot(shared, good.id)
			added := edits{keyCategory: {Old: nil, New: marker}}

			for _, result := range []string{"planned", "ok"} {
				flags := []string{"--category", marker}
				if result == "planned" {
					flags = append(flags, dryRun)
				}
				res := s.edit(shared, marker, flags...)

				s.Require().Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
				lines := s.editLines(res.stdout)
				s.Require().Len(lines, 2)
				s.Regexp(tc.pattern, s.str(lines[0], "error"))
				s.Equal("not-changed", lines[0]["kind"])
				delete(lines[0], "error")
				delete(lines[0], "kind")
				s.JSONEq(s.editLine("failed", old[1], added), s.jsonBody(lines[0]))
				s.JSONEq(s.editLine(result, good, added), s.jsonBody(lines[1]))
				s.Equal(before, s.snapshot(shared, old[0].id))
			}
			s.requireEdited(shared, good.id, beforeGood, map[string]edits{good.journal: added})
		})
	}
}

// sql runs a statement in the database of f, for data that the API refuses. It must change one row.
func (s *ToolsSuite) sql(f *firefly, statement string) {
	s.T().Helper()

	res, err := docker(s.T().Context(), "exec", f.name+fireflyDBSuffix, "psql", "-U", "firefly", "-d", "firefly", "-c",
		statement)
	s.Require().NoError(err)
	s.Require().Equal("UPDATE 1\n", res.stdout, "stderr:\n%s", res.stderr)
}

func (s *ToolsSuite) TestEditSideEffects() {
	shared := s.env.shared

	s.Run("rules do not run", func() {
		marker := newSearchMarker()
		split := s.bookOne(shared, "2026-12-07", map[string]any{"description": marker})
		s.storeRule(shared, s.storeRuleGroup(shared), marker, "e2e rule ran")
		before := s.snapshot(shared, split.id)
		want := edits{keyCategory: {Old: nil, New: marker}}

		s.requireEditLines(s.edit(shared, marker, "--category", marker), s.editLine("ok", split, want))

		s.requireEdited(shared, split.id, before, map[string]edits{split.journal: want})
		// The same change without apply_rules shows that the rule would have run.
		status, res := s.api(shared, http.MethodPut, "/v1/transactions/"+split.id, s.jsonBody(map[string]any{
			"transactions": []any{map[string]any{"transaction_journal_id": split.journal, "category_name": marker}},
		}))
		s.Require().Equal(http.StatusOK, status, res)
		s.Equal("e2e rule ran", s.splitNotes(shared, split.id))
	})

	s.Run("webhooks fire, as for every other update", func() {
		marker := newSearchMarker()
		s.bookOne(shared, "2026-12-07", map[string]any{"description": marker})
		body := webhook(newWebhookTitle())
		body["active"], body["triggers"] = true, []any{"UPDATE_TRANSACTION"}
		hook := "/v1/webhooks/" + s.str(s.apiStore(shared, "/v1/webhooks", s.jsonBody(body)), "id")
		defer func() {
			status, res := s.api(shared, http.MethodDelete, hook, "")
			s.Equal(http.StatusNoContent, status, "delete the webhook: %v", res)
		}()

		s.Require().Zero(s.edit(shared, marker, "--category", marker, dryRun).exitCode)
		s.Empty(s.apiAll(shared, hook+"/messages", nil), "a dry run must not fire the webhook")
		s.Require().Zero(s.edit(shared, marker, "--category", marker).exitCode)
		s.Len(s.apiAll(shared, hook+"/messages", nil), 1)
	})
}

// TestEditQueryRefused uses an instance of its own: each of the queries finds more than intended, so a command that
// does not refuse it would change the transactions of other tests.
func (s *ToolsSuite) TestEditQueryRefused() {
	fresh := s.env.fresh(s.T())
	split := s.bookOne(fresh, "2026-12-07", map[string]any{
		"description": "e2e not intended", "tags": []string{"e2e"}, "category_name": "e2e old", "notes": "e2e",
	})
	before := s.snapshot(fresh, split.id)
	const empty = `(?i)\bempty\b`

	for name, tc := range map[string]struct {
		query string
		// patterns match the error: the operator and the reason.
		patterns []string
	}{
		"a misspelled operator": {
			`type:withdrawal descr_contains:"rent"`, []string{word("descr_contains"), "this version of ff3"},
		},
		"an operator that the server knows and ignores": {
			`type:withdrawal user_action:x`, []string{word("user_action")},
		},
		"an operator that loses its value to a bracket": {`tag_is:(type:withdrawal)`, []string{word("tag_is")}},
		"an empty shell variable before another operator": {
			`category_is: type:withdrawal`, []string{word("category_is")},
		},
		"an empty shell variable at the end": {
			`type:withdrawal description_contains:`, []string{word("description_contains"), empty},
		},
		"an empty shell variable in quotes": {
			`type:withdrawal description_contains:""`, []string{word("description_contains"), empty},
		},
		"an empty shell variable in an exclusion": {
			`type:withdrawal -category_is:""`, []string{word("category_is"), empty},
		},
		"a value of only a space": {
			`type:withdrawal description_contains:" "`, []string{word("description_contains"), empty},
		},
		"a value of only a colon, which the server removes": {
			`type:withdrawal description_contains:":"`, []string{word("description_contains"), empty},
		},
		"a value of only an invisible character, which the server removes": {
			"type:withdrawal description_contains:\u200e", []string{word("description_contains"), empty},
		},
		// An empty word matches every transaction.
		"an empty shell variable as the only word":     {`""`, []string{empty}},
		"an empty shell variable as one of the words":  {`"" type:withdrawal`, []string{empty}},
		"a word of only a space":                       {`" "`, []string{empty}},
		"an empty word in brackets":                    {`type:withdrawal ("")`, []string{empty}},
		"an operator without its value and a good one": {`has_any_tag:true from:""`, []string{word("from"), empty}},
	} {
		s.Run(name+" is refused, and nothing changes", func() {
			s.Require().Equal([]string{split.journal}, s.found(fresh, tc.query), "the server searches without the filter")

			requests := s.requestsDuring(fresh, func() {
				for _, flags := range [][]string{{dryRun}, nil} {
					res := s.edit(fresh, tc.query, append(flags, "--category", "e2e new")...)

					s.requireFailure(res, 2, `(?m)^error: usage error: `)
					for _, pattern := range tc.patterns {
						s.Require().Regexp(pattern, res.stderr, "flags %v", flags)
					}
				}
			})

			s.Empty(changing(requests))
			s.Equal(before, s.snapshot(fresh, split.id))
		})
	}
}

func (s *ToolsSuite) TestEditUsage() {
	shared := s.env.shared
	marker := newSearchMarker()
	split := s.bookOne(shared, "2026-12-07", map[string]any{"description": marker, "tags": []string{marker}})
	before := s.snapshot(shared, split.id)
	usage := "error: usage error: " + editCommand + ": "
	seeHelp := ", see 'ff3 help " + editCommand + "'"
	twice := func(flag string) string {
		return regexp.QuoteMeta(usage + flag + " given more than once" + seeHelp)
	}
	query := []string{"--query", marker}
	change := append(slices.Clone(query), "--category", "e2e new")

	cases := map[string]struct {
		args []string
		// pattern matches the whole line of the error.
		pattern string
	}{
		"no query": {
			[]string{"--category", "e2e new"}, regexp.QuoteMeta(missingFlagsLine(editCommand, "flag --query")),
		},
		"no change": {query, usage + `.*--add-tag.*--remove-tag.*--category.*--append-note.*`},
		"an argument": {
			append(slices.Clone(change), "3"), regexp.QuoteMeta(usage + `unexpected argument "3"` + seeHelp),
		},
		"the query twice":    {append(slices.Clone(change), query...), twice("--query")},
		"the category twice": {append(slices.Clone(change), "--category", "e2e other"), twice("--category")},
		"the note twice": {
			append(slices.Clone(query), "--append-note", "a", "--append-note", "b"), twice("--append-note"),
		},
		"--dry-run twice": {append(slices.Clone(change), dryRun, dryRun), twice(dryRun)},
		"a tag to add and to remove": {
			append(slices.Clone(query), "--add-tag", marker, "--remove-tag", marker), usage + ".*" + marker + ".*",
		},
		// The server removes the space, so it is the same tag.
		"a tag to add and to remove with a space": {
			append(slices.Clone(query), "--add-tag", marker+" ", "--remove-tag", marker), usage + ".*" + marker + ".*",
		},
		// MariaDB and MySQL would take both for the same tag.
		"two tags to add that differ only in case": {
			append(slices.Clone(query), "--add-tag", marker+" new", "--add-tag", marker+" NEW"),
			usage + "--add-tag: .*" + marker + " new.*" + marker + " NEW.*",
		},
		"a tag that is too long": {
			append(slices.Clone(query), "--add-tag", strings.Repeat("ü", maxNameLength+1)),
			usage + "--add-tag: longer than 255 characters",
		},
		"a category that is too long": {
			append(slices.Clone(query), "--category", strings.Repeat("ü", maxNameLength+1)),
			usage + "--category: longer than 255 characters",
		},
		"--batch":   {append(slices.Clone(change), "--batch"), `error: .*-batch\b.*`},
		printFields: {append(slices.Clone(change), printFields), `error: .*-print-fields\b.*`},
	}
	for _, flag := range []string{"--query", "--add-tag", "--remove-tag", "--category", "--append-note"} {
		args := change
		if flag == "--query" || flag == "--category" {
			// Not twice.
			args = []string{"--add-tag", marker + " new"}
		}
		if flag == "--category" {
			args = append(args, query...)
		}
		for name, value := range map[string]string{"an empty value": "", "a value of only spaces": "  "} {
			cases[flag+" with "+name] = struct {
				args    []string
				pattern string
			}{append(slices.Clone(args), flag, value), usage + flag + ": empty value.*"}
		}
	}

	for name, tc := range cases {
		s.Run(name+" is a usage error, and nothing is read", func() {
			requests := s.requestsDuring(shared, func() {
				s.requireFailure(s.run(shared, append([]string{"tools", "edit-transactions"}, tc.args...)...), 2,
					`(?m)^`+tc.pattern+`$`)
			})

			s.Empty(requests)
			s.Equal(before, s.snapshot(shared, split.id))
		})
	}
}

func (s *ToolsSuite) TestEditReadOnly() {
	shared := s.env.shared
	marker := newSearchMarker()
	split := s.bookOne(shared, "2026-12-07", map[string]any{"description": marker})
	before := s.snapshot(shared, split.id)
	args := []string{readOnlyFlag, "tools", "edit-transactions", "--query", marker, "--category", marker}

	s.Run("--read-only refuses the command, and nothing is read or changed", func() {
		requests := s.requestsDuring(shared, func() {
			s.requireUsage(s.run(shared, args...), readOnlyLine(editCommand))
		})

		s.Empty(requests)
		s.Equal(before, s.snapshot(shared, split.id))
	})

	s.Run("it is reported before missing settings", func() {
		s.requireUsage(runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{}, args...),
			readOnlyLine(editCommand))
	})

	s.Run("--read-only allows the dry run, which changes nothing", func() {
		res := s.run(shared, append(slices.Clone(args), dryRun)...)

		s.requireEditLines(res, s.editLine("planned", split, edits{keyCategory: {Old: nil, New: marker}}))
		s.Equal(before, s.snapshot(shared, split.id))
	})
}

func (s *ToolsSuite) TestEditHelp() {
	shared := s.env.shared

	s.Run("help tools lists the verb", func() {
		res := s.run(shared, "help", "tools")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Regexp(`(?m)^  edit-transactions +\S`, res.stdout)
	})

	s.Run("help tools edit-transactions lists the flags, and its examples start with the dry run", func() {
		s.requireOperationHelp(s.run(shared, "help", "tools", "edit-transactions"), operationHelp{
			usage: "Usage: ff3 [global flags] tools edit-transactions [flags]",
			flags: []helpFlag{
				{entry: "--query string", required: true},
				{entry: "--add-tag string (repeatable)"},
				{entry: "--remove-tag string (repeatable)"},
				{entry: "--category string"},
				{entry: "--append-note string"},
				{entry: "--expect integer"},
			},
			changes:  true,
			examples: true,
		})
	})
}
