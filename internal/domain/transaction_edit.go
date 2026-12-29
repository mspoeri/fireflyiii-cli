package domain

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// EditRequest asks for the same change in every split that a search finds. White space around the values, and the
// characters that Firefly III replaces, do not matter.
type EditRequest struct {
	Query string
	// AddTags and RemoveTags are names of tags. Tags are compared exactly.
	AddTags, RemoveTags []string
	// Category and AppendNote are nil if they are not to change.
	Category, AppendNote *string
	// Expect is the number of splits that the search has to find, or nil if any number is right.
	Expect *int
	// Found is called with the number of splits that the search found, unless it is not the expected one. It can be nil.
	Found func(splits int)
	// DryRun leaves out the changes, and nothing else.
	DryRun bool
}

// EditState tells what became of the change of a split.
type EditState int

// The edit states.
const (
	// EditPlanned is a change that a dry run did not make.
	EditPlanned EditState = iota
	// EditDone is a change that was made.
	EditDone
	// EditFailed is a change that was refused or not tried. Only with [ErrStoredOtherwise] and [ErrOtherValues] was it
	// made.
	EditFailed
	// EditUnknown is a change that may have been made, because its answer was lost or does not tell.
	EditUnknown
)

// SplitEdit is the change of one split.
type SplitEdit struct {
	State EditState
	// ID is the ID of the transaction.
	ID string
	// Before is the split before the change. If the transaction could not be read, it has only what the search tells.
	Before port.StoredSplit
	// Change holds the new values. It has none if the transaction could not be read.
	Change port.SplitChange
	// Err is the reason for [EditFailed] and [EditUnknown].
	Err error
}

// EditTransactions makes the same change in every split that a search finds, and passes the result for each split that
// changes to report before it sends the next change. A split that has the wanted values already is left out, so a
// second run does nothing.
//
// All pages of the search are read first, because a change can take a split out of the result. Each transaction is then
// read again, because a search returns only the splits that match, and an update deletes the splits that it lacks.
//
// An invalid value in the request is an [*EditValueError], and nothing was sent. A transaction does not stop the others
// if Firefly III refuses to change it, if it has changed since the search, or if an update would damage it; the error
// at the end is [ErrEditFailed]. Any other failure, also one of report, stops the run with an [*EditStoppedError]. The
// other errors are those of the lists in [port.EditAPI], a [*port.QueryError], [ErrOtherCase] and [ErrOtherCount]; they
// come before the first change.
func (f *Firefly) EditTransactions(ctx context.Context, req *EditRequest, report func(*SplitEdit) error) error {
	wanted, err := newEdit(f.api, req)
	if err != nil {
		return err
	}
	err = f.api.CheckQuery(req.Query)
	if err != nil {
		return err
	}
	err = f.checkNames(ctx, &wanted)
	if err != nil {
		return err
	}
	found, err := f.search(ctx, req)
	if err != nil {
		return err
	}

	run := editRun{f: f, wanted: &wanted, dryRun: req.DryRun, report: report}
	for i := range found {
		if err := run.next(ctx, &found[i]); err != nil {
			return &EditStoppedError{Left: len(found) - i - 1, Sent: run.sent, Cause: err}
		}
	}
	if run.failed {
		return ErrEditFailed
	}

	return nil
}

// search returns what the query finds, if it is the expected number of splits.
func (f *Firefly) search(ctx context.Context, req *EditRequest) ([]port.FoundTransaction, error) {
	found, err := f.api.SearchTransactions(ctx, req.Query)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	splits := 0
	for i := range found {
		splits += len(found[i].Splits)
	}
	if req.Expect != nil && splits != *req.Expect {
		return nil, fmt.Errorf("%w: found %d, expected %d", ErrOtherCount, splits, *req.Expect)
	}
	if req.Found != nil {
		req.Found(splits)
	}

	return found, nil
}

// checkNames refuses the name of a tag or a category that exists only in another case.
func (f *Firefly) checkNames(ctx context.Context, wanted *edit) error {
	if len(wanted.addTags) > 0 {
		if err := f.checkCase(ctx, "tag", port.TextTag, wanted.addTags); err != nil {
			return err
		}
	}
	if wanted.category != "" {
		return f.checkCase(ctx, "category", port.TextCategory, []string{wanted.category})
	}

	return nil
}

// checkCase compares names with all that Firefly III has.
func (f *Firefly) checkCase(ctx context.Context, kind string, field port.TextField, names []string) error {
	existing, err := f.api.Names(ctx, field)
	if err != nil {
		return fmt.Errorf("%s names: %w", kind, err)
	}
	for _, name := range names {
		if slices.Contains(existing, name) {
			continue
		}
		for _, other := range slices.Backward(existing) {
			if strings.EqualFold(other, name) {
				return fmt.Errorf("%w: the %s %q is there as %q, use this spelling", ErrOtherCase, kind, name, other)
			}
		}
	}

	return nil
}

// editRun goes through the transactions that the search found.
type editRun struct {
	f      *Firefly
	wanted *edit
	dryRun bool
	report func(*SplitEdit) error
	// failed tells whether a change was not made as planned, sent whether one was sent.
	failed, sent bool
}

// next changes one transaction and reports it. An error stops the run.
func (r *editRun) next(ctx context.Context, found *port.FoundTransaction) error {
	if ctx.Err() != nil {
		return &port.TransportError{Cause: context.Cause(ctx)}
	}
	splits, err := r.change(ctx, found)
	for i := range splits {
		if reportErr := r.report(&splits[i]); reportErr != nil {
			return reportErr
		}
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, port.ErrRejected), errors.Is(err, port.ErrNotFound), errors.Is(err, ErrNotChanged):
		// Only this transaction has a problem, and it was not changed.
		r.failed = true

		return nil
	default:
		return fmt.Errorf("transaction %s: %w", found.ID, err)
	}
}

// change reads a transaction and changes the splits in found. It returns the results of the splits that change, or of
// all in found if the transaction cannot be read, and the error that they have.
func (r *editRun) change(ctx context.Context, found *port.FoundTransaction) ([]SplitEdit, error) {
	splits := make([]SplitEdit, 0, len(found.Splits))
	for _, split := range found.Splits {
		splits = append(splits, SplitEdit{ID: found.ID, Before: port.StoredSplit{Split: split}})
	}
	before, err := r.f.api.Transaction(ctx, found.ID)
	if err == nil {
		err = lacks(&before, splits)
	}
	if err != nil {
		return settle(splits, EditFailed, err), err
	}
	splits = r.wanted.plan(&before, splits)
	if len(splits) == 0 {
		return nil, nil
	}
	if before.NotUpdatable != nil {
		err = fmt.Errorf("%w: %w", ErrNotChanged, before.NotUpdatable)

		return settle(splits, EditFailed, err), err
	}
	if r.dryRun {
		return splits, nil
	}
	r.sent = true
	changes := make([]port.SplitChange, 0, len(splits))
	for i := range splits {
		changes = append(changes, splits[i].Change)
	}
	after, err := r.f.api.UpdateTransaction(ctx, &before, changes)
	switch {
	case errors.Is(err, port.ErrTransport), errors.Is(err, port.ErrServer), errors.Is(err, port.ErrUnexpected),
		errors.Is(err, port.ErrAnswer):
		return settle(splits, EditUnknown, err), err
	case err != nil:
		return settle(splits, EditFailed, err), err
	}

	return splits, compareStored(&before, &after, splits)
}

// settle gives all splits the same result.
func settle(splits []SplitEdit, state EditState, err error) []SplitEdit {
	for i := range splits {
		splits[i].State, splits[i].Err = state, err
	}

	return splits
}
