package domain

import "errors"

// Errors of [Firefly.LinkTransactions]. After each of them but [ErrMaybeLinked], no link was created.
var (
	// ErrSameTransaction marks a request whose two IDs are the same.
	ErrSameTransaction = errors.New("a transaction cannot be linked to itself")
	// ErrUnknownLinkType marks the name of a link type that does not exist.
	ErrUnknownLinkType = errors.New("unknown link type")
	// ErrAmbiguousLinkType marks a name that fits several link types, but none of them exactly.
	ErrAmbiguousLinkType = errors.New("ambiguous link type")
	// ErrOtherLink marks two transactions with another link between them than the wanted one.
	ErrOtherLink = errors.New("already linked")
	// ErrSeveralSplits marks a transaction with several splits. A link belongs to one split.
	ErrSeveralSplits = errors.New("has several splits")
	// ErrOrphanLink marks a link between the two transactions whose type was deleted. Firefly III keeps such a link, and
	// it prevents any other one. It comes with [ErrOtherLink].
	ErrOrphanLink = errors.New("whose type no longer exists")
	// ErrMaybeLinked marks a lost answer to the creation of a link. If the link exists, the next call finds it.
	ErrMaybeLinked = errors.New("the link may have been created")
)

// MaybeLinkedError holds the cause of a lost answer to the creation of a link. It matches [ErrMaybeLinked] and its
// cause.
type MaybeLinkedError struct {
	Cause error
}

// Error returns the cause after the text of [ErrMaybeLinked].
func (e *MaybeLinkedError) Error() string { return ErrMaybeLinked.Error() + ": " + e.Cause.Error() }

// Unwrap returns [ErrMaybeLinked] and the cause.
func (e *MaybeLinkedError) Unwrap() []error { return []error{ErrMaybeLinked, e.Cause} }
