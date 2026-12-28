package handler

import (
	"context"
	"errors"
	"fmt"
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
		},
		Results: []cli.ResultKind{cli.ResultJSON},
		Changes: true,
	}
}

// editTransactions runs `ff3 tools edit-transactions` and writes one line about each split that changes, before the
// next change is sent.
func (r *fireflyRun) editTransactions(ctx context.Context) error {
	if err := checkEdit(r.inv.Query); err != nil {
		return editError(r.spec, err)
	}
	err := r.svc.EditTransactions(ctx, &domain.EditRequest{
		Query:      r.inv.Query[flagQuery][0],
		AddTags:    r.inv.Query[flagAddTag],
		RemoveTags: r.inv.Query[flagRemoveTag],
		Category:   optional(r.inv.Query[flagCategory]),
		AppendNote: optional(r.inv.Query[flagAppendNote]),
		DryRun:     r.inv.DryRun,
	}, func(edit *domain.SplitEdit) error { return r.writeLine(editLine(r.spec, edit)) })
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
	changes := map[string]any{}
	if edit.Tags != nil {
		changes["tags"] = map[string][]string{"old": edit.Tags.Old, "new": edit.Tags.New}
	}
	if edit.Category != nil {
		changes["category"] = textChange(edit.Category)
	}
	if edit.Notes != nil {
		changes["notes"] = textChange(edit.Notes)
	}
	line := map[string]any{
		"command":     spec.Group + " " + spec.Verb,
		"result":      editResult(edit.State),
		"id":          edit.ID,
		"journal_id":  edit.JournalID,
		"description": edit.Description,
		"date":        edit.Date,
		"amount":      edit.Amount,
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

func textChange(edit *domain.TextEdit) map[string]any {
	return map[string]any{"old": edit.Old, "new": edit.New}
}

func editResult(state domain.EditState) string {
	switch state {
	case domain.EditDone:
		return "ok"
	case domain.EditFailed:
		return "failed"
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
		return fmt.Errorf("%w: %s %s: %w", apperror.ErrUsage, spec.Group, spec.Verb, queryError(refused))
	}
	if invalid, ok := errors.AsType[*domain.EditValueError](err); ok {
		return requestError(spec, "", &port.InvalidRequestError{Param: editFlag(invalid.Field), Reason: valueReason(invalid)})
	}
	switch {
	case errors.Is(err, errNoEdit):
		return fmt.Errorf("%w: %s %s: %w, expected --%s, --%s, --%s or --%s", apperror.ErrUsage, spec.Group, spec.Verb,
			err, flagAddTag, flagRemoveTag, flagCategory, flagAppendNote)
	case errors.Is(err, port.ErrInvalidRequest):
		return requestError(spec, "", err)
	case errors.Is(err, port.ErrListTooLarge):
		return fmt.Errorf("%w, make the query narrower", err)
	case errors.Is(err, domain.ErrEditFailed):
		return fmt.Errorf("%w, see the output", err)
	default:
		return callError(spec, err)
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

// valueReason tells why a value is refused.
func valueReason(invalid *domain.EditValueError) string {
	switch invalid.Reason {
	case domain.ValueTooLong:
		return fmt.Sprintf("longer than %d characters", invalid.Limit)
	case domain.ValueAlsoRemoved:
		return fmt.Sprintf("%q is also to be removed", invalid.Value)
	case domain.ValueOtherCase:
		return fmt.Sprintf("%q and %q differ only in case, which is the same tag for some databases; use one call for each",
			invalid.Other, invalid.Value)
	default:
		return "empty value"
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

// queryError tells why a query is refused.
func queryError(refused *port.QueryError) error {
	switch {
	case refused.Reason == port.QueryOperatorIgnored:
		return fmt.Errorf("%w: this version of ff3 does not know the operator %q, or knows that Firefly III ignores it",
			refused, refused.Operator)
	case refused.Reason == port.QueryOperatorLost:
		return fmt.Errorf("%w: the operator %q has no value in front of the next operator or bracket, "+
			"so Firefly III ignores it", refused, refused.Operator)
	case refused.Operator == "":
		return fmt.Errorf("%w: an empty word in quotes matches every transaction", refused)
	default:
		return fmt.Errorf("%w: the operator %q has an empty value", refused, refused.Operator)
	}
}
