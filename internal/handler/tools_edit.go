package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"unicode/utf8"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// The kinds that the output of a batch does not have.
const (
	// kindNotChanged is a change that was not even tried.
	kindNotChanged = "not-changed"
	// kindStoredOtherwise is a change that was made, but not as planned.
	kindStoredOtherwise = "stored-otherwise"
)

// The flags of the command. Each one is also the name of its parameter, because there is no batch input.
const (
	flagQuery      = "query"
	flagAddTag     = "add-tag"
	flagRemoveTag  = "remove-tag"
	flagCategory   = "category"
	flagAppendNote = "append-note"
	flagExpect     = "expect"
)

var errNoEdit = errors.New("no change given")

func editTransactionsSpec() cli.OperationSpec {
	text := func(name, usage string, kind cli.ParamKind) cli.ParamSpec {
		return cli.ParamSpec{
			Flag: name, Name: name, Type: typeText, Kind: kind, Usage: usage, Required: name == flagQuery,
		}
	}

	return cli.OperationSpec{
		Verb:        "edit-transactions",
		OperationID: port.OperationUpdateTransaction,
		Summary:     "Change tags, category or note of every split that a search finds, at once. ff3 cannot undo it.",
		Example:     `--query 'has_no_category:true description_contains:"bakery"' --category Groceries`,
		Params: []cli.ParamSpec{
			text(flagQuery, "The search, as for 'search transactions'.", cli.ParamString),
			text(flagAddTag, "A tag to add. The other tags stay.", cli.ParamList),
			text(flagRemoveTag, "A tag to remove, in the same upper and lower case.", cli.ParamList),
			text(flagCategory, "The name of the new category. It is created if it does not exist.", cli.ParamString),
			text(flagAppendNote, "A text to add to the note as a new paragraph, unless it is the last one already.",
				cli.ParamString),
			{
				Flag: flagExpect, Name: flagExpect, Type: "integer", Guard: true,
				Usage: "The number of splits that --dry-run found. If the search finds another number, nothing is changed.",
			},
		},
		Changes: true,
	}
}

// editTransactions runs `ff3 tools edit-transactions` and writes one line about each split that changes, before the
// next change is sent.
func (r *fireflyRun) editTransactions(ctx context.Context) error {
	if err := checkEdit(r.inv.Query); err != nil {
		return editError(r.spec, err)
	}
	req := domain.EditRequest{
		Query:      r.inv.Query[flagQuery][0],
		AddTags:    r.inv.Query[flagAddTag],
		RemoveTags: r.inv.Query[flagRemoveTag],
		Category:   optional(r.inv.Query[flagCategory]),
		AppendNote: optional(r.inv.Query[flagAppendNote]),
		DryRun:     r.inv.DryRun,
	}
	if values := r.inv.Query[flagExpect]; len(values) > 0 {
		count, err := strconv.Atoi(values[0])
		if err != nil || count < 0 {
			return editError(r.spec, &port.InvalidRequestError{Param: flagExpect, Reason: "not a whole number from 0"})
		}
		req.Expect = &count
	}
	if req.DryRun {
		req.Found = func(splits int) { r.logger.InfoContext(ctx, "splits found", slog.Int("count", splits)) }
	}
	err := r.svc.EditTransactions(ctx, &req, func(edit *domain.SplitEdit) error {
		return r.writeLine(editLine(r.spec, edit))
	})
	if err != nil {
		return editError(r.spec, err)
	}

	return nil
}

// checkEdit returns [errNoEdit], or the first value that is not valid UTF-8 as a [*port.InvalidRequestError]. The
// domain checks what is a rule of the command.
func checkEdit(flags map[string][]string) error {
	for _, name := range []string{flagQuery, flagAddTag, flagRemoveTag, flagCategory, flagAppendNote} {
		for _, value := range flags[name] {
			if !utf8.ValidString(value) {
				return &port.InvalidRequestError{Param: name, Reason: "invalid UTF-8"}
			}
		}
	}
	if len(flags[flagAddTag])+len(flags[flagRemoveTag])+len(flags[flagCategory])+len(flags[flagAppendNote]) == 0 {
		return errNoEdit
	}

	return nil
}

// optional returns the value of a flag that can be given once, or nil without it.
func optional(values []string) *string {
	if len(values) == 0 {
		return nil
	}

	return &values[0]
}

// editLine returns the output for a split. It is a map, because its keys follow the names of the API. An error has the
// keys that it has in the output of a batch, see [editFailure].
func editLine(spec *cli.OperationSpec, edit *domain.SplitEdit) map[string]any {
	before, change, changes := &edit.Before, &edit.Change, map[string]any{}
	if change.Tags != nil {
		changes["tags"] = oldNew(before.Tags, change.Tags)
	}
	if change.Category != nil {
		changes["category"] = oldNew(before.Category, change.Category)
	}
	if change.Notes != nil {
		changes["notes"] = oldNew(before.Notes, change.Notes)
	}
	line := map[string]any{
		"command":     spec.Group + " " + spec.Verb,
		"result":      editResult(edit.State),
		"id":          edit.ID,
		"journal_id":  before.JournalID,
		"description": before.Description,
		"date":        before.Date,
		"amount":      before.Amount,
		"changes":     changes,
	}
	if edit.Err != nil {
		failure := editFailure(edit.Err)
		line["kind"], line["error"] = failure.Kind, failure.Error
		if len(failure.Fields) > 0 {
			line["fields"] = failure.Fields
		}
	}

	return line
}

// editFailure describes the error of a split like the one of a batch line. A change that was not sent and one that was
// made have their own kinds, because "unexpected" does not tell.
func editFailure(err error) batchLine {
	failure := batchError(err)
	switch {
	case errors.Is(err, domain.ErrNotChanged):
		failure.Kind = kindNotChanged
	case errors.Is(err, domain.ErrStoredOtherwise), errors.Is(err, domain.ErrOtherValues):
		failure.Kind = kindStoredOtherwise
	default: // the kind of a batch line fits
	}

	return failure
}

func oldNew(before, after any) map[string]any { return map[string]any{"old": before, "new": after} }

func editResult(state domain.EditState) string {
	switch state {
	case domain.EditDone:
		return "ok"
	case domain.EditFailed:
		return resultFailed
	case domain.EditUnknown:
		return "unknown"
	default:
		return resultPlanned
	}
}

// editError describes a failed run in terms of the command line.
func editError(spec *cli.OperationSpec, err error) error {
	if stopped, ok := errors.AsType[*domain.EditStoppedError](err); ok {
		// Only callError adds the hints for an error answer, so it gets the reworded error.
		return callError(spec, stoppedError(stopped))
	}
	if refused, ok := errors.AsType[*port.QueryError](err); ok {
		return fmt.Errorf("%w: %s %s: %w", apperror.ErrUsage, spec.Group, spec.Verb, refused)
	}
	if invalid, ok := errors.AsType[*domain.EditValueError](err); ok {
		reason := invalid.Reason
		if invalid.SameTag {
			reason += "; use one call for each"
		}

		return requestError(spec, "", &port.InvalidRequestError{Param: editFlag(invalid.Field), Reason: reason})
	}
	switch {
	case errors.Is(err, errNoEdit):
		return fmt.Errorf("%w: %s %s: %w, expected --%s, --%s, --%s or --%s", apperror.ErrUsage, spec.Group, spec.Verb,
			err, flagAddTag, flagRemoveTag, flagCategory, flagAppendNote)
	case errors.Is(err, port.ErrInvalidRequest):
		return requestError(spec, "", err)
	case editAdvice(err) != "":
		return fmt.Errorf("%w, %s", err, editAdvice(err))
	default:
		return callError(spec, err)
	}
}

// editAdvice returns what the user can do about an error that only this command has or words in its own way, or nothing
// for any other error.
func editAdvice(err error) string {
	switch {
	case errors.Is(err, port.ErrListTooLarge):
		return "make the query narrower"
	case errors.Is(err, domain.ErrOtherCase):
		return "use this spelling"
	case errors.Is(err, domain.ErrEditFailed):
		return "see the output"
	default:
		return ""
	}
}

// editFlag returns the flag for a field of the request.
func editFlag(field domain.EditField) string {
	switch field {
	case domain.EditAddTags:
		return flagAddTag
	case domain.EditRemoveTags:
		return flagRemoveTag
	case domain.EditCategory:
		return flagCategory
	case domain.EditAppendNote:
		return flagAppendNote
	default:
		return flagQuery
	}
}

// stoppedError tells how far the run came.
func stoppedError(stopped *domain.EditStoppedError) error {
	made := "no change was made"
	if stopped.Sent {
		made = "changes may have been made, see the output"
	}

	return fmt.Errorf("%w (transactions left: %d), %s: %w", domain.ErrEditStopped, stopped.Left, made, stopped.Cause)
}
