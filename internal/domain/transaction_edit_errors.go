package domain

import "errors"

// Errors of [Firefly.EditTransactions].
var (
	// ErrOtherCase marks the name of a tag or a category that exists only in another case. Some databases of Firefly III
	// take both for the same name, others do not. No change was made.
	ErrOtherCase = errors.New("exists in another case")
	// ErrOtherCount marks a search that found another number of splits than expected. No change was made.
	ErrOtherCount = errors.New("no change was made, the search finds another number of splits")
	// ErrEditFailed marks a run that went through all transactions, but could not change each of them.
	ErrEditFailed = errors.New("not every transaction was changed as planned")
	// ErrEditStopped marks a run that ended before the last transaction, see [EditStoppedError].
	ErrEditStopped = errors.New("stopped")
)

// Errors in [SplitEdit].
var (
	// ErrNotChanged marks a change that was not sent, because it cannot be made. The error that it comes with has the
	// reason: [ErrSplitGone], [port.ErrOtherAccounts] or [port.ErrNoTitle].
	ErrNotChanged = errors.New("not changed")
	// ErrSplitGone marks a split that the search found, but that its transaction no longer has.
	ErrSplitGone = errors.New("the transaction no longer has this split")
	// ErrStoredOtherwise marks a change after which Firefly III has other values than the planned ones. The change was
	// made.
	ErrStoredOtherwise = errors.New("the change was made, but Firefly III stored something else")
	// ErrOtherValues marks a change after which the transaction differs in something that was not to change. The change
	// was made.
	ErrOtherValues = errors.New("the change was made, but the transaction has other values than before")
)

// EditField is a field of an [EditRequest].
type EditField int

// The fields of a request that can have an invalid value.
const (
	EditQuery EditField = iota
	EditAddTags
	EditRemoveTags
	EditCategory
	EditAppendNote
)

// EditValueError refuses a value in an [EditRequest].
type EditValueError struct {
	Field EditField
	// Reason is the finding. It does not name the field, because only the caller knows what the user calls it.
	Reason string
	// SameTag tells that two tags to add differ only in case. A run for each of them works.
	SameTag bool
}

// Error returns the reason.
func (e *EditValueError) Error() string { return "invalid value: " + e.Reason }

// EditStoppedError tells how far a run came that ended early. It matches [ErrEditStopped] and its cause.
type EditStoppedError struct {
	// Left is the number of transactions that were not tried.
	Left int
	// Sent tells whether a change was sent. Without one, nothing was changed.
	Sent  bool
	Cause error
}

// Error returns the cause after the text of [ErrEditStopped]. Whether changes were sent is left to the caller.
func (e *EditStoppedError) Error() string { return ErrEditStopped.Error() + ": " + e.Cause.Error() }

// Unwrap returns [ErrEditStopped] and the cause.
func (e *EditStoppedError) Unwrap() []error { return []error{ErrEditStopped, e.Cause} }
