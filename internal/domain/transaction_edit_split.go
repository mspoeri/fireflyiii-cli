package domain

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// paragraphBreak stands between the old note and the new text.
const paragraphBreak = "\n\n"

// edit is a checked change. Its texts are as Firefly III stores them.
type edit struct {
	rules               port.TextRules
	addTags, removeTags []string
	// category and note are empty if they are not to change.
	category, note string
}

// newEdit checks a request without sending anything. Its texts are valid UTF-8.
func newEdit(rules port.TextRules, req *EditRequest) (edit, error) {
	var category, note []string
	if req.Category != nil {
		category = []string{*req.Category}
	}
	if req.AppendNote != nil {
		note = []string{*req.AppendNote}
	}
	wanted := edit{rules: rules}
	for _, input := range []struct {
		field  EditField
		values []string
		text   port.TextField
		store  func([]string)
	}{
		// The query is sent as it was given.
		{EditQuery, []string{req.Query}, port.TextQuery, func([]string) {}},
		{EditAddTags, req.AddTags, port.TextTag, func(v []string) { wanted.addTags = v }},
		{EditRemoveTags, req.RemoveTags, port.TextTag, func(v []string) { wanted.removeTags = v }},
		{EditCategory, category, port.TextCategory, func(v []string) { wanted.category = strings.Join(v, "") }},
		{EditAppendNote, note, port.TextNote, func(v []string) { wanted.note = strings.Join(v, "") }},
	} {
		values, err := wanted.stored(input.field, input.values, input.text)
		if err != nil {
			return edit{}, err
		}
		input.store(values)
	}
	if err := wanted.checkTags(); err != nil {
		return edit{}, err
	}

	return wanted, nil
}

// stored returns the values of a field as Firefly III stores them, each once. An empty or too long one is an
// [*EditValueError].
func (w *edit) stored(field EditField, values []string, text port.TextField) ([]string, error) {
	var stored []string
	for _, value := range values {
		value = w.rules.StoredText(text, value)
		if value == "" {
			return nil, &EditValueError{Field: field, Reason: "empty value"}
		}
		if limit := w.rules.MaxLength(text); limit > 0 && utf8.RuneCountInString(value) > limit {
			return nil, &EditValueError{Field: field, Reason: fmt.Sprintf("longer than %d characters", limit)}
		}
		if !slices.Contains(stored, value) {
			stored = append(stored, value)
		}
	}

	return stored, nil
}

// checkTags refuses tags that contradict each other.
func (w *edit) checkTags() error {
	for i, tag := range w.addTags {
		if slices.Contains(w.removeTags, tag) {
			return &EditValueError{Field: EditAddTags, Reason: fmt.Sprintf("%q is also to be removed", tag)}
		}
		for _, other := range w.addTags[:i] {
			if strings.EqualFold(tag, other) {
				return &EditValueError{Field: EditAddTags, SameTag: true, Reason: fmt.Sprintf(
					"%q and %q differ only in case, which is the same tag for some databases", other, tag)}
			}
		}
	}

	return nil
}

// plan returns the changes of the splits in found, which before has. A split without a change is left out.
func (w *edit) plan(before *port.Transaction, found []SplitEdit) []SplitEdit {
	var changes []SplitEdit
	for i := range found {
		split := findSplit(before, found[i].JournalID)
		change := splitEdit(before.ID, split.Split)
		if tags := w.newTags(split.Tags); !slices.Equal(tags, split.Tags) {
			change.Tags = &TagsEdit{Old: split.Tags, New: tags}
		}
		if w.category != "" && !isText(split.Category, w.category) {
			change.Category = &TextEdit{Old: split.Category, New: w.category}
		}
		if note, changed := w.newNote(split.Notes); changed {
			change.Notes = &TextEdit{Old: split.Notes, New: note}
		}
		if change.Tags != nil || change.Category != nil || change.Notes != nil {
			changes = append(changes, change)
		}
	}

	return changes
}

// newTags returns the tags after the change, never nil.
func (w *edit) newTags(old []string) []string {
	tags := make([]string, 0, len(old)+len(w.addTags))
	for _, tag := range old {
		if !slices.Contains(w.removeTags, tag) {
			tags = append(tags, tag)
		}
	}
	for _, tag := range w.addTags {
		if !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}

	return tags
}

// newNote returns the note after the change, and whether it changes. It does not if its last paragraphs are the text.
func (w *edit) newNote(old *string) (string, bool) {
	if w.note == "" {
		return "", false
	}
	text := ""
	if old != nil {
		text = w.rules.StoredText(port.TextNote, *old)
	}
	switch {
	case text == "":
		return w.note, true
	case text == w.note, strings.HasSuffix(text, paragraphBreak+w.note):
		return "", false
	default:
		return text + paragraphBreak + w.note, true
	}
}

func isText(value *string, text string) bool { return value != nil && *value == text }

// splitEdit returns which split it is, without a change.
func splitEdit(id string, split port.Split) SplitEdit {
	return SplitEdit{
		ID: id, JournalID: split.JournalID, Description: split.Description, Date: split.Date, Amount: split.Amount,
	}
}

// splitChanges returns the new values of the splits. Tags that change are never nil, also if none is left.
func splitChanges(edits []SplitEdit) []port.SplitChange {
	changes := make([]port.SplitChange, 0, len(edits))
	for i := range edits {
		change := port.SplitChange{JournalID: edits[i].JournalID}
		if edits[i].Tags != nil {
			change.Tags = edits[i].Tags.New
		}
		if edits[i].Category != nil {
			change.Category = &edits[i].Category.New
		}
		if edits[i].Notes != nil {
			change.Notes = &edits[i].Notes.New
		}
		changes = append(changes, change)
	}

	return changes
}

// findSplit returns the split with the journal ID, or nil if there is none.
func findSplit(t *port.Transaction, journal string) *port.StoredSplit {
	for i := range t.Splits {
		if t.Splits[i].JournalID == journal {
			return &t.Splits[i]
		}
	}

	return nil
}

// lacks returns [ErrSplitGone] if one of the splits is not in the transaction.
func lacks(t *port.Transaction, splits []SplitEdit) error {
	for i := range splits {
		if findSplit(t, splits[i].JournalID) == nil {
			return fmt.Errorf("%w: %w: %s", ErrNotChanged, ErrSplitGone, splits[i].JournalID)
		}
	}

	return nil
}

// compareStored sets the result of the changes from the answer to the update, and returns the last error in them. An
// update must leave everything else that is read as it was, so a difference in another split counts for every change.
func compareStored(before, after *port.Transaction, changes []SplitEdit) error {
	var title []string // sent with every update
	if !samePointed(before.Title, after.Title) {
		title = append(title, fmt.Sprintf("title %s instead of %s", quoted(after.Title), quoted(before.Title)))
	}
	others := otherDifferences(before, after, changes)
	var err error
	for i := range changes {
		change := &changes[i]
		change.State = EditDone
		wanted := change.applyTo(findSplit(before, change.JournalID))
		planned, unplanned := slices.Clone(title), slices.Clone(others)
		for _, found := range splitDifferences(&wanted, findSplit(after, change.JournalID)) {
			if change.plans(found.field) {
				planned = append(planned, found.text)
			} else {
				unplanned = append(unplanned, found.text)
			}
		}
		if differs := storedError(planned, unplanned); differs != nil {
			err = differs
			change.State, change.Err = EditFailed, differs
		}
	}

	return err
}

// storedError returns [ErrStoredOtherwise] for planned values and [ErrOtherValues] for the others, or nil without any
// difference.
func storedError(planned, unplanned []string) error {
	var err error
	if len(planned) > 0 {
		err = fmt.Errorf("%w: %s", ErrStoredOtherwise, strings.Join(planned, ", "))
	}
	if len(unplanned) == 0 {
		return err
	}
	others := fmt.Errorf("%w: %s; somebody else may have changed it", ErrOtherValues, strings.Join(unplanned, ", "))
	if err == nil {
		return others
	}

	return fmt.Errorf("%w; %w", err, others)
}

// otherDifferences describes what is different in the splits that were to stay as they are.
func otherDifferences(before, after *port.Transaction, changes []SplitEdit) []string {
	var found []string
	if len(before.Splits) != len(after.Splits) {
		found = append(found, fmt.Sprintf("%d splits instead of %d", len(after.Splits), len(before.Splits)))
	}
	for i := range before.Splits {
		split := &before.Splits[i]
		changed := func(change SplitEdit) bool { return change.JournalID == split.JournalID }
		if slices.ContainsFunc(changes, changed) {
			continue
		}
		stored := findSplit(after, split.JournalID)
		if stored == nil {
			found = append(found, "split "+split.JournalID+" is missing")

			continue
		}
		for _, difference := range splitDifferences(split, stored) {
			found = append(found, "split "+split.JournalID+": "+difference.text)
		}
	}

	return found
}

// quoted returns a text in quotes, or "none".
func quoted(text *string) string {
	if text == nil {
		return "none"
	}

	return strconv.Quote(*text)
}

func samePointed(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}

	return *a == *b
}

// applyTo returns the split with the new values.
func (e *SplitEdit) applyTo(split *port.StoredSplit) port.StoredSplit {
	wanted := *split
	if e.Tags != nil {
		wanted.Tags = e.Tags.New
	}
	if e.Category != nil {
		wanted.Category = &e.Category.New
	}
	if e.Notes != nil {
		wanted.Notes = &e.Notes.New
	}

	return wanted
}

// plans tells whether a field is to change.
func (e *SplitEdit) plans(field string) bool {
	switch field {
	case fieldTags:
		return e.Tags != nil
	case fieldCategory:
		return e.Category != nil
	case fieldNotes:
		return e.Notes != nil
	default:
		return false
	}
}

// The fields that an edit can change, as errors name them.
const (
	fieldTags     = "tags"
	fieldCategory = "category"
	fieldNotes    = "notes"
)

// difference describes a value that is not the wanted one. Its field is empty for the whole split.
type difference struct{ field, text string }

// splitDifferences returns the values that differ from the wanted ones. The order of tags has no meaning, and Firefly
// III changes it now and then.
func splitDifferences(wanted, stored *port.StoredSplit) []difference {
	if stored == nil {
		return []difference{{text: "the split is missing"}}
	}
	var found []difference
	if !sameTags(stored.Tags, wanted.Tags) {
		found = append(found, difference{fieldTags, fmt.Sprintf("tags %q", stored.Tags)})
	}
	for _, field := range []struct {
		name           string
		wanted, stored *string
	}{
		{fieldCategory, wanted.Category, stored.Category},
		{fieldNotes, wanted.Notes, stored.Notes},
		{"description", &wanted.Description, &stored.Description},
		{"date", &wanted.Date, &stored.Date},
		{"amount", &wanted.Amount, &stored.Amount},
		{"source account", &wanted.Source, &stored.Source},
		{"destination account", &wanted.Destination, &stored.Destination},
	} {
		switch {
		case samePointed(field.wanted, field.stored):
		case field.stored == nil:
			found = append(found, difference{field.name, "no " + field.name})
		default:
			found = append(found, difference{field.name, fmt.Sprintf("%s %q", field.name, *field.stored)})
		}
	}

	return found
}

func sameTags(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}
