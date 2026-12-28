package domain

import (
	"errors"
	"fmt"
	"strings"
)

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

// SplitTransactionError refuses a transaction with several splits, because a link belongs to one split.
type SplitTransactionError struct {
	ID string
	// JournalIDs are the IDs of the splits.
	JournalIDs []string
}

// Error names the transaction and its splits.
func (e *SplitTransactionError) Error() string {
	return fmt.Sprintf("transaction %s has several splits, with the journal IDs %s", e.ID,
		strings.Join(e.JournalIDs, ", "))
}

// OrphanLinkError is a link between the two transactions whose type was deleted. Firefly III keeps such a link, and it
// prevents any other one. The error matches [ErrOtherLink].
type OrphanLinkError struct {
	ID string
}

// Error names the link.
func (e *OrphanLinkError) Error() string {
	return fmt.Sprintf("%s: link %s, whose type no longer exists", ErrOtherLink, e.ID)
}

// Unwrap returns [ErrOtherLink].
func (*OrphanLinkError) Unwrap() error { return ErrOtherLink }
