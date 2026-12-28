package firefly

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// The members of a transaction and its splits.
const (
	keyJournal     = "transaction_journal_id"
	keyDescription = "description"
	keyDate        = "date"
	keyAmount      = "amount"
	keyType        = "type"
	keySource      = "source_id"
	keyDestination = "destination_id"
	keyGroupTitle  = "group_title"
	keyTags        = "tags"
	keyCategory    = "category_name"
	keyNotes       = "notes"
)

// Names returns the names of all tags or categories.
func (a *API) Names(ctx context.Context, field port.TextField) ([]string, error) {
	var operationID, attribute string
	switch field {
	case port.TextTag:
		operationID, attribute = "listTag", "tag"
	case port.TextCategory:
		operationID, attribute = "listCategory", keyName
	default:
		return nil, fmt.Errorf("%w: no list has the names of field %d", port.ErrInvalidRequest, field)
	}
	entries, err := a.list(ctx, port.FireflyRequest{OperationID: operationID}, attribute)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, values := range entries {
		names = append(names, values[attribute])
	}

	return names, nil
}

// SearchTransactions returns everything that a query finds, in the order of the server.
func (a *API) SearchTransactions(ctx context.Context, query string) ([]port.FoundTransaction, error) {
	entries, err := a.entries(ctx, port.FireflyRequest{
		OperationID: opSearchTransactions, Query: map[string][]string{"query": {query}},
	})
	if err != nil {
		return nil, err
	}
	found := make([]port.FoundTransaction, 0, len(entries))
	for _, raw := range entries {
		entry, _ := parseObject(raw)
		id, _ := entry.text(keyID)
		splits := splitsOf(raw)
		if invalidPathID(id) != "" || len(splits) == 0 {
			return nil, fmt.Errorf("%w: incomplete transaction", port.ErrAnswer)
		}
		t := port.FoundTransaction{ID: id}
		for _, rawSplit := range splits {
			fields, _ := parseObject(rawSplit)
			split, ok := splitOf(fields)
			if !ok {
				return nil, fmt.Errorf("%w: incomplete split in transaction %s", port.ErrAnswer, id)
			}
			t.Splits = append(t.Splits, split)
		}
		found = append(found, t)
	}

	return found, nil
}

// Transaction returns a transaction with all its splits.
func (a *API) Transaction(ctx context.Context, id string) (port.Transaction, error) {
	result, err := a.Call(ctx, port.FireflyRequest{OperationID: port.OperationGetTransaction, Args: []string{id}})
	if err != nil {
		return port.Transaction{}, err
	}

	return a.parseTransaction(result, id)
}

// UpdateTransaction sends the changes of the splits and returns the transaction in the answer.
func (a *API) UpdateTransaction(
	ctx context.Context, before *port.Transaction, changes []port.SplitChange,
) (port.Transaction, error) {
	body, err := updateBody(before, changes)
	if err != nil {
		return port.Transaction{}, err
	}
	result, err := a.Call(ctx, port.FireflyRequest{
		OperationID: port.OperationUpdateTransaction, Args: []string{before.ID}, Body: bytes.NewReader(body),
	})
	if err != nil {
		return port.Transaction{}, err
	}

	return a.parseTransaction(result, before.ID)
}

// parsedSplit is a split with its type, as in "withdrawal", which decides whether its transaction can be updated.
type parsedSplit struct {
	port.StoredSplit

	kind string
}

// parseTransaction reads the transaction id from an answer. An answer that lacks something would lead to a change that
// deletes it, so the error is [port.ErrAnswer] for anything but a complete transaction.
func (a *API) parseTransaction(result port.FireflyResult, id string) (port.Transaction, error) {
	answer, err := readAnswer(result)
	if err != nil {
		return port.Transaction{}, err
	}
	data := answer.get(keyData)
	entry, _ := parseObject(data)
	attributes, _ := entry.object(keyAttributes)
	title, complete := nullableText(attributes, keyGroupTitle)
	if got, _ := entry.text(keyID); got != id || !complete || !utf8.Valid(data) {
		return port.Transaction{}, fmt.Errorf("%w: not a complete transaction", port.ErrAnswer)
	}
	var splits []parsedSplit
	t, seen := port.Transaction{ID: id, Title: title}, map[string]bool{}
	for _, raw := range splitsOf(data) {
		split, ok := parseSplit(raw)
		if !ok || seen[split.JournalID] {
			return port.Transaction{}, fmt.Errorf("%w: incomplete or repeated split", port.ErrAnswer)
		}
		seen[split.JournalID] = true
		splits = append(splits, split)
		t.Splits = append(t.Splits, split.StoredSplit)
	}
	if len(splits) == 0 {
		return port.Transaction{}, fmt.Errorf("%w: no split", port.ErrAnswer)
	}
	t.NotUpdatable = a.notUpdatable(title, splits)

	return t, nil
}

// notUpdatable returns [port.ErrNoTitle] or [port.ErrOtherAccounts] if an update fails or changes more than it says.
//
// With every update of several splits, groupUnifyAccounts in ProcessesUpdatedTransactionGroup.php of Firefly III 6.7.23
// gives all of them the source of the first one if that is a withdrawal or a transfer, and its destination if it is a
// deposit or a transfer. Other types, such as an opening balance, a reconciliation or a liability credit, stay. Which
// split is the first one depends on dates and order, so here the type of any split counts.
func (a *API) notUpdatable(title *string, splits []parsedSplit) error {
	if len(splits) == 1 {
		return nil
	}
	if title == nil || a.StoredText(port.TextGroupTitle, *title) == "" {
		return port.ErrNoTitle
	}
	oneSource, oneDestination := unified(splits)
	first := &splits[0]
	for i := range splits {
		split := &splits[i]
		if oneSource && split.Source != first.Source || oneDestination && split.Destination != first.Destination {
			return port.ErrOtherAccounts
		}
	}

	return nil
}

// unified tells whether Firefly III can give all splits the same source and the same destination.
func unified(splits []parsedSplit) (bool, bool) {
	var source, destination bool
	for i := range splits {
		switch splits[i].kind {
		case "withdrawal":
			source = true
		case "deposit":
			destination = true
		case "transfer":
			source, destination = true, true
		default: // stays as it is
		}
	}

	return source, destination
}

// splitOf returns the split in the fields, and false if one of its members is missing. With an empty journal ID or 0,
// an update would delete the split and create another one.
func splitOf(fields object) (port.Split, bool) {
	texts, ok := fields.texts(keyJournal, keyDescription, keyDate, keyAmount)
	if !ok || invalidPathID(texts[0]) != "" {
		return port.Split{}, false
	}

	return port.Split{JournalID: texts[0], Description: texts[1], Date: texts[2], Amount: texts[3]}, true
}

// parseSplit returns a split of a transaction, and false if one of its members is missing.
func parseSplit(raw json.RawMessage) (parsedSplit, bool) {
	fields, _ := parseObject(raw)
	split, isSplit := splitOf(fields)
	category, hasCategory := nullableText(fields, keyCategory)
	notes, hasNotes := nullableText(fields, keyNotes)
	booked, hasAccounts := typeAndAccounts(fields)
	var tags []*string // null would become an empty string
	hasTags := json.Unmarshal(fields.get(keyTags), &tags) == nil && tags != nil && !slices.Contains(tags, nil)
	if !isSplit || !hasCategory || !hasNotes || !hasAccounts || !hasTags {
		return parsedSplit{}, false
	}
	stored := port.StoredSplit{
		Split: split, Tags: make([]string, 0, len(tags)), Category: category, Notes: notes,
		Source: booked[1], Destination: booked[2],
	}
	for _, tag := range tags {
		stored.Tags = append(stored.Tags, *tag)
	}

	return parsedSplit{StoredSplit: stored, kind: booked[0]}, true
}

// typeAndAccounts returns the type of a split and the IDs of its source and its destination, and false if one of them
// is missing. Firefly III always gives both IDs. Without them, nobody would notice that an update moved money.
func typeAndAccounts(fields object) ([]string, bool) {
	texts, complete := fields.texts(keyType, keySource, keyDestination)

	return texts, complete && invalidPathID(texts[1]) == "" && invalidPathID(texts[2]) == ""
}

// nullableText returns the string in a member or nil for null, and false for anything else.
func nullableText(o object, name string) (*string, bool) {
	var value *string
	err := json.Unmarshal(o.get(name), &value)

	return value, err == nil
}

// updateBody returns the body of the request that makes the changes. It has all splits, because Firefly III deletes the
// others, and only the fields that change. Rules do not run.
func updateBody(before *port.Transaction, changes []port.SplitChange) ([]byte, error) {
	splits := make([]map[string]any, 0, len(before.Splits))
	for i := range before.Splits {
		journal := before.Splits[i].JournalID
		fields := map[string]any{keyJournal: journal}
		for j := range changes {
			if changes[j].JournalID == journal {
				addChange(fields, &changes[j])
			}
		}
		splits = append(splits, fields)
	}
	body := map[string]any{"apply_rules": false, keyTransactions: splits}
	if before.Title != nil {
		body[keyGroupTitle] = *before.Title
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode transaction: %w", err)
	}

	return data, nil
}

// addChange adds the new values to the fields of a split in a request. An empty list of tags removes them all.
func addChange(fields map[string]any, change *port.SplitChange) {
	if change.Tags != nil {
		fields[keyTags] = change.Tags
	}
	if change.Category != nil {
		fields[keyCategory] = *change.Category
	}
	if change.Notes != nil {
		fields[keyNotes] = *change.Notes
	}
}
