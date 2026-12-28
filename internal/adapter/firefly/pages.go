package firefly

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	// maxListBytes limits the answers of all pages together, which are held in memory.
	maxListBytes = 64 << 20
	// typeTransactions is the type of the entries that are paged by their splits.
	typeTransactions = "transactions"
)

// The members of an answer that have a meaning for the pages.
const (
	keyData         = "data"
	keyMeta         = "meta"
	keyPagination   = "pagination"
	keyTotal        = "total"
	keyCount        = "count"
	keyPerPage      = "per_page"
	keyTotalPages   = "total_pages"
	keyCurrentPage  = "current_page"
	keyAttributes   = "attributes"
	keyTransactions = "transactions"
)

// CallAll requests the pages of a list operation one after the other and returns one JSON document in the form of a
// single answer that holds the entries of all pages. The parts of a transaction whose splits are on several pages
// become one entry. The query of req may have a limit, which is the size of a page; its page is replaced.
//
// The server counts transactions by split, by transaction or by joined row, depending on the search. The total of the
// document is the one of the server, and its count is the number of entries.
//
// A list that changes between two pages is an error if its total changes, if an entry comes again, or if a page is
// empty although the total is not 0. For any list but transactions, so is a number of entries other than the total. If
// the server counts rows, a split can come again without a change, so the page before is requested once more, see
// [API.confirm]. These changes stay unnoticed, and the document can then lack an entry that was in the list all the
// time:
//   - Changes that cancel each other out. For example, an entry that was read is deleted, and another one is added
//     behind the pages read so far: the total stays the same, and no entry comes again. Two moves can also hide each
//     other.
//   - In a list counted by row, an entry that moves to another page, if the page requested once more has the same
//     splits as before. For a move forward, that needs a split with several rows at each end of that page, and for a
//     move back, a split that fills the whole page.
//   - A change that is undone before that request.
//   - A page of transactions with too few entries, if it is not empty. The total does not tell how many there are.
//
// An error of a call is returned as it is. The other errors are [port.ErrListChanged], [port.ErrPageIgnored],
// [port.ErrListTooLarge] and [port.ErrNoList].
func (a *API) CallAll(ctx context.Context, req port.FireflyRequest) (port.FireflyResult, error) {
	data, err := a.readPage(ctx, req, 1, maxListBytes, true)
	if err != nil {
		return port.FireflyResult{}, err
	}
	first, err := parsePage(data)
	if err != nil {
		return port.FireflyResult{}, err
	}

	all, err := a.readPages(ctx, req, first, maxListBytes-len(data))
	if err != nil {
		return port.FireflyResult{}, err
	}

	return port.FireflyResult{Kind: port.ResultJSON, Body: io.NopCloser(bytes.NewReader(all.document()))}, nil
}

// ExtentOf returns the extent of the list in answer. It is zero for a whole list, and for an answer that is not
// a page of a list.
//
// It follows from the page numbers alone, because the entries do not show in which unit the server counts. If that is
// the joined row, a list can have a second page that only repeats a split of the first one; it counts as cut off.
// The entries are not copied, because an answer can be large.
func (*API) ExtentOf(answer []byte) port.ListExtent {
	var document struct {
		Meta json.RawMessage `json:"meta"`
	}
	if json.Unmarshal(answer, &document) != nil {
		return port.ListExtent{}
	}
	meta, _ := parseObject(document.Meta)
	n, err := parseNumbers(meta)
	if err != nil || n.pages <= 1 {
		return port.ListExtent{}
	}
	rest := max(0, n.total-n.size*(n.current-1))

	return port.ListExtent{Shown: min(n.size, rest), Total: n.total, Cut: true}
}

// readPages requests the pages after the first one, whose answers may have left bytes together.
func (a *API) readPages(ctx context.Context, req port.FireflyRequest, first page, left int) (*pageList, error) {
	all := newPageList(first)
	if err := all.add(first, 1); err != nil {
		return nil, err
	}
	previous := first
	for number := 2; number <= first.pages; number++ {
		data, err := a.readPage(ctx, req, number, left, false)
		if err != nil {
			return nil, err
		}
		left -= len(data)
		current, err := parseLaterPage(data, number)
		if err != nil {
			return nil, err
		}
		repeated := all.repeated
		if err := all.add(current, number); err != nil {
			return nil, err
		}
		if all.repeated > repeated {
			if err := a.confirm(ctx, req, previous); err != nil {
				return nil, err
			}
		}
		previous = current
	}
	if all.miscounted() {
		return nil, port.ErrListChanged
	}

	return all, nil
}

// confirm requests p once more, after the page behind it has repeated one of its splits. If p still has the same
// splits in the same order, the split has several rows. If not, the list has moved: forward, because an entry of a
// later page is now in front of the split, or back, because the split itself is now on a later page.
//
// A change after this request does no harm to the pages read so far. On the pages to come it shows like any other.
func (a *API) confirm(ctx context.Context, req port.FireflyRequest, p page) error {
	data, err := a.readPage(ctx, req, p.current, maxListBytes, false)
	if err != nil {
		return err
	}
	again, err := parseLaterPage(data, p.current)
	if err != nil {
		return err
	}
	if again.pageNumbers != p.pageNumbers || !slices.Equal(again.splitIDs(), p.splitIDs()) {
		return port.ErrListChanged
	}

	return nil
}

// readPage requests one page and returns its answer of at most limit bytes. warn is as in send.
func (a *API) readPage(
	ctx context.Context, req port.FireflyRequest, number, limit int, warn bool,
) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, &port.TransportError{Cause: context.Cause(ctx)}
	}
	query := map[string][]string{}
	maps.Copy(query, req.Query)
	query["page"] = []string{strconv.Itoa(number)}
	req.Query = query

	result, err := a.send(ctx, req, warn)
	if err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(result.Body, int64(limit)+1))
	if closeErr := result.Body.Close(); closeErr != nil && err == nil {
		err = closeErr
	}
	switch {
	case err != nil:
		return nil, fmt.Errorf("read page %d: %w", number, err)
	case len(data) > limit:
		return nil, port.ErrListTooLarge
	default:
		return data, nil
	}
}

// pageNumbers are the numbers in meta.pagination.
type pageNumbers struct {
	total int
	// size is the largest number of entries on a page, in the unit of total.
	size    int
	pages   int
	current int
}

// parseNumbers reads the page numbers in the member meta of an answer. Its error matches [port.ErrNoList].
func parseNumbers(meta object) (pageNumbers, error) {
	pagination, ok := meta.object(keyPagination)
	if !ok {
		return pageNumbers{}, port.ErrNoList
	}
	var n pageNumbers
	for name, target := range map[string]*int{
		keyTotal: &n.total, keyPerPage: &n.size, keyTotalPages: &n.pages, keyCurrentPage: &n.current,
	} {
		value, ok := pagination.integer(name)
		if !ok {
			return pageNumbers{}, fmt.Errorf("%w: no %s", port.ErrNoList, name)
		}
		*target = value
	}

	return n, nil
}

// page is one answer of a list operation.
type page struct {
	pageNumbers

	document object
	entries  []json.RawMessage
}

// parsePage reads an answer. Its error matches [port.ErrNoList].
func parsePage(data []byte) (page, error) {
	if !json.Valid(data) {
		return page{}, port.ErrNoList
	}
	document, _ := parseObject(data)
	meta, _ := document.object(keyMeta)
	numbers, err := parseNumbers(meta)
	if err != nil {
		return page{}, err
	}

	p := page{pageNumbers: numbers, document: document}
	if err := json.Unmarshal(document.get(keyData), &p.entries); err != nil {
		return page{}, fmt.Errorf("%w: %w", port.ErrNoList, err)
	}

	return p, nil
}

// parseLaterPage reads the answer to a request that was not the first one, and names the page in its error.
func parseLaterPage(data []byte, number int) (page, error) {
	p, err := parsePage(data)
	if err != nil {
		return page{}, fmt.Errorf("page %d: %w", number, err)
	}

	return p, nil
}

// splitIDs returns the IDs of the splits of all transactions of the page as JSON text, in order.
func (p *page) splitIDs() []string {
	var ids []string
	for _, entry := range p.entries {
		for _, split := range splitsOf(entry) {
			ids = append(ids, splitID(split))
		}
	}

	return ids
}

// pageList collects the entries of all pages.
type pageList struct {
	first   page
	entries []listEntry
	// index holds the position in entries by type and ID.
	index map[string]int
	// splits holds the last page of every split by its ID.
	splits map[string]int
	// repeated is the number of splits that were left out because the page before had them too.
	repeated int
	// transactions tells whether the list has transactions.
	transactions bool
}

// listEntry is an entry as received, and the splits that later pages add to it.
type listEntry struct {
	raw  json.RawMessage
	more []json.RawMessage
}

func newPageList(first page) *pageList {
	return &pageList{first: first, index: map[string]int{}, splits: map[string]int{}}
}

// add adds the page that was requested as number.
func (l *pageList) add(p page, number int) error {
	switch {
	case p.total != l.first.total || p.pages != l.first.pages:
		// Checked first, because a list that became shorter can also answer with another page.
		return port.ErrListChanged
	case p.current != number:
		return port.ErrPageIgnored
	case len(p.entries) == 0 && p.total > 0:
		// Only an empty list has an empty page, in whatever unit the server counts.
		return port.ErrListChanged
	}
	before := l.repeated
	for _, raw := range p.entries {
		if err := l.addEntry(raw, number); err != nil {
			return err
		}
	}
	if l.repeated > before+1 {
		return port.ErrListChanged
	}

	return nil
}

// addEntry adds an entry of page number, or its new splits to the earlier part of the same transaction. Any other
// repetition means that the entries have moved between the pages.
func (l *pageList) addEntry(raw json.RawMessage, number int) error {
	entryType, id := identify(raw)
	key := entryType + " " + id
	at, known := l.index[key]
	known = known && id != "" // entries without an ID cannot be compared
	if known && entryType != typeTransactions {
		return port.ErrListChanged
	}

	var received, added []json.RawMessage
	if entryType == typeTransactions {
		l.transactions = true
		received = splitsOf(raw)
		var ok bool
		if added, ok = l.newSplits(received, number); !ok {
			return port.ErrListChanged
		}
	}
	switch {
	case known:
		l.entries[at].more = append(l.entries[at].more, added...)
	case len(added) < len(received): // a split has moved to another transaction
		return port.ErrListChanged
	default:
		l.index[key] = len(l.entries)
		l.entries = append(l.entries, listEntry{raw: raw})
	}

	return nil
}

// newSplits returns the splits of page number that no page had before, and false if the list has changed.
//
// Some searches count a split several times, for example has_any_tag:true once for each tag. They have one row each
// time, and the server divides these rows into pages. It sorts them by date, order and ID of the split, so the rows of
// a split follow each other: only one split can be on two pages, and these pages follow each other too. More
// repetitions mean that the list has changed. A single one can mean both, so [API.confirm] has to follow it.
func (l *pageList) newSplits(splits []json.RawMessage, number int) ([]json.RawMessage, bool) {
	var added []json.RawMessage
	for _, split := range splits {
		id := splitID(split)
		last, known := l.splits[id]
		switch {
		case id == "" || !known:
			added = append(added, split)
		case last != number-1:
			return nil, false
		default:
			l.repeated++
		}
		if id != "" {
			l.splits[id] = number
		}
	}

	return added, true
}

// miscounted tells whether the entries do not fit the total. For transactions, only a repeated split can show that: a
// server that counts rows counts it at least twice, and one that counts splits or transactions repeats none. In any
// other list, the server counts the entries.
func (l *pageList) miscounted() bool {
	if !l.transactions {
		return len(l.entries) != l.first.total
	}

	return l.repeated > 0 && len(l.splits)+l.repeated > l.first.total
}

// document returns the first answer with the entries of all pages, as if they were on one page.
func (l *pageList) document() json.RawMessage {
	entries := make([]json.RawMessage, 0, len(l.entries))
	for _, entry := range l.entries {
		entries = append(entries, entry.encode())
	}
	meta, _ := l.first.document.object(keyMeta)
	pagination, _ := meta.object(keyPagination)
	one := json.RawMessage("1")
	pagination = pagination.
		with(keyCount, json.RawMessage(strconv.Itoa(len(entries)))).
		with(keyPerPage, pagination.get(keyTotal)).
		with(keyCurrentPage, one).
		with(keyTotalPages, one)

	return l.first.document.
		without("links").
		with(keyData, encodeArray(entries)).
		with(keyMeta, meta.with(keyPagination, pagination.encode()).encode()).
		encode()
}

// encode returns the entry as received, or with the splits of all its parts.
func (e listEntry) encode() json.RawMessage {
	if len(e.more) == 0 {
		return e.raw
	}
	entry, _ := parseObject(e.raw)
	attributes, _ := entry.object(keyAttributes)
	splits := encodeArray(append(splitsOf(e.raw), e.more...))

	return entry.with(keyAttributes, attributes.with(keyTransactions, splits).encode()).encode()
}

// identify returns the type of an entry and its ID as JSON text. Both are empty if the entry has none.
func identify(raw json.RawMessage) (string, string) {
	entry, _ := parseObject(raw)
	var entryType string
	if json.Unmarshal(entry.get("type"), &entryType) != nil {
		return "", ""
	}

	return entryType, string(entry.get("id"))
}

// splitsOf returns the splits of a transaction.
func splitsOf(raw json.RawMessage) []json.RawMessage {
	entry, _ := parseObject(raw)
	attributes, _ := entry.object(keyAttributes)
	var splits []json.RawMessage
	if json.Unmarshal(attributes.get(keyTransactions), &splits) != nil {
		return nil
	}

	return splits
}

// splitID returns the ID of a split as JSON text, or an empty string if it has none.
func splitID(split json.RawMessage) string {
	fields, _ := parseObject(split)

	return string(fields.get("transaction_journal_id"))
}
