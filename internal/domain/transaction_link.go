package domain

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// LinkRequest asks for a link between two transactions.
type LinkRequest struct {
	// From and To are the IDs of the transactions. From is the subject of the sentence that the link stands for.
	From, To string
	// Type is the name of the link type. Its case matters only if several names differ in nothing else.
	Type string
	// DryRun leaves out the creation of the link, and nothing else.
	DryRun bool
}

// LinkState tells what became of a [LinkRequest].
type LinkState int

// The link states.
const (
	// LinkPlanned is a link that a dry run did not create.
	LinkPlanned LinkState = iota
	// LinkCreated is a new link.
	LinkCreated
	// LinkUnchanged is a link that was there before.
	LinkUnchanged
)

// TransactionLink is a link between two transactions.
type TransactionLink struct {
	State LinkState
	// ID is empty for [LinkPlanned].
	ID string
	// Type is the name of the link type as Firefly III has it.
	Type string
	From LinkedTransaction
	To   LinkedTransaction
	// Text is the sentence of the link, for example "12 (partially) refunds 7".
	Text string
}

// LinkedTransaction is a transaction with one split.
type LinkedTransaction struct {
	ID string
	// JournalID is the ID of the split. Links connect splits.
	JournalID   string
	Description string
}

// LinkTransactions links two transactions, unless this link is there already. A link of a type that has the same text
// for both sides is the same link in both directions.
//
// If both IDs are the same, the error is [ErrSameTransaction], and nothing was sent. The other errors are those of
// [port.LinkAPI], [ErrSeveralSplits], [ErrUnknownLinkType], [ErrAmbiguousLinkType], [ErrOtherLink], also with
// [ErrOrphanLink], and [*MaybeLinkedError].
func (f *Firefly) LinkTransactions(ctx context.Context, req LinkRequest) (TransactionLink, error) {
	// Zeros at the start of an ID have no meaning, so 7 and 007 are the same transaction.
	req.From, req.To = strings.TrimLeft(req.From, "0"), strings.TrimLeft(req.To, "0")
	if req.From == req.To {
		return TransactionLink{}, ErrSameTransaction
	}
	from, err := f.singleSplit(ctx, req.From)
	if err != nil {
		return TransactionLink{}, err
	}
	to, err := f.singleSplit(ctx, req.To)
	if err != nil {
		return TransactionLink{}, err
	}
	types, err := f.api.LinkTypes(ctx)
	if err != nil {
		return TransactionLink{}, fmt.Errorf("link types: %w", err)
	}
	wanted, err := findLinkType(types, req.Type)
	if err != nil {
		return TransactionLink{}, err
	}

	link := TransactionLink{Type: wanted.Name, From: from, To: to, Text: sentence(wanted, from, to)}
	link.ID, err = f.existingLink(ctx, from, to, wanted, types)
	switch {
	case err != nil:
		return TransactionLink{}, err
	case link.ID != "":
		link.State = LinkUnchanged

		return link, nil
	case req.DryRun:
		return link, nil
	}
	link.State = LinkCreated
	link.ID, err = f.storeLink(ctx, from, to, wanted)
	if err != nil {
		return TransactionLink{}, err
	}

	return link, nil
}

// singleSplit reads a transaction, which must have one split.
func (f *Firefly) singleSplit(ctx context.Context, id string) (LinkedTransaction, error) {
	splits, err := f.api.Splits(ctx, id)
	if err != nil {
		return LinkedTransaction{}, fmt.Errorf("transaction %s: %w", id, err)
	}
	if len(splits) != 1 {
		journals := make([]string, 0, len(splits))
		for _, split := range splits {
			journals = append(journals, split.JournalID)
		}

		return LinkedTransaction{}, fmt.Errorf("transaction %s %w, with the journal IDs %s", id, ErrSeveralSplits,
			strings.Join(journals, ", "))
	}

	return LinkedTransaction{ID: id, JournalID: splits[0].JournalID, Description: splits[0].Description}, nil
}

// symmetric tells whether a link of the type means the same in both directions.
func symmetric(t port.LinkType) bool { return t.Forward == t.Backward }

// sentence returns what a link of the type means.
func sentence(t port.LinkType, from, to LinkedTransaction) string {
	return from.ID + " " + t.Forward + " " + to.ID
}

// findLinkType returns the link type called name. A name that differs only in case counts if no other one fits too.
func findLinkType(types []port.LinkType, name string) (port.LinkType, error) {
	var similar []port.LinkType
	for _, candidate := range types {
		if candidate.Name == name {
			return candidate, nil
		}
		if strings.EqualFold(candidate.Name, name) {
			similar = append(similar, candidate)
		}
	}
	switch len(similar) {
	case 0:
		return port.LinkType{}, fmt.Errorf("%w %q, expected one of %s", ErrUnknownLinkType, name, quotedNames(types))
	case 1:
		return similar[0], nil
	default:
		return port.LinkType{}, fmt.Errorf("%w %q, it can be %s", ErrAmbiguousLinkType, name, quotedNames(similar))
	}
}

func quotedNames(types []port.LinkType) string {
	names := make([]string, 0, len(types))
	for _, t := range types {
		names = append(names, strconv.Quote(t.Name))
	}

	return strings.Join(names, ", ")
}

// existingLink returns the ID of the wanted link, or an empty string if the transactions are not linked. Any other link
// between them is an error, because Firefly III allows only one, whatever its type and direction.
func (f *Firefly) existingLink(
	ctx context.Context, from, to LinkedTransaction, wanted port.LinkType, types []port.LinkType,
) (string, error) {
	links, err := f.api.Links(ctx, from.JournalID)
	if err != nil {
		return "", fmt.Errorf("links of transaction %s: %w", from.ID, err)
	}
	var other error
	for _, link := range links {
		first, second := from, to
		switch [2]string{link.From, link.To} {
		case [2]string{from.JournalID, to.JournalID}:
		case [2]string{to.JournalID, from.JournalID}:
			first, second = to, from
		default:
			continue
		}
		if link.TypeID == wanted.ID && (first == from || symmetric(wanted)) {
			return link.ID, nil
		}
		other = otherLinkError(link, first, second, types)
	}

	return "", other
}

// otherLinkError describes a link that is in the way.
func otherLinkError(link port.Link, from, to LinkedTransaction, types []port.LinkType) error {
	for _, t := range types {
		if t.ID == link.TypeID {
			// The text comes from the server and can hold characters that change the display of a terminal.
			return fmt.Errorf("%w: %q (link %s); Firefly III allows only one link between two transactions",
				ErrOtherLink, sentence(t, from, to), link.ID)
		}
	}

	return fmt.Errorf("%w: link %s, %w", ErrOtherLink, link.ID, ErrOrphanLink)
}

// storeLink creates the link and returns its ID.
func (f *Firefly) storeLink(ctx context.Context, from, to LinkedTransaction, t port.LinkType) (string, error) {
	id, err := f.api.StoreLink(ctx, port.Link{TypeID: t.ID, From: from.JournalID, To: to.JournalID})
	switch {
	case errors.Is(err, port.ErrTransport), errors.Is(err, port.ErrServer), errors.Is(err, port.ErrUnexpected),
		errors.Is(err, port.ErrAnswer):
		return "", &MaybeLinkedError{Cause: err}
	case err != nil:
		return "", err
	default:
		return id, nil
	}
}
