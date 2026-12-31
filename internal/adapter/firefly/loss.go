package firefly

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// keyRole is the attribute with the role of a user.
const keyRole = "role"

// lossCheck finds out what an update deletes in Firefly III 6.7.25 because its body leaves it out.
type lossCheck struct {
	// read is the operation that reads the entry with the first argument of the update.
	read string
	// possible tells whether the body can lose anything at all. If not, nothing is read.
	possible func(body object) bool
	// find compares the body with the attributes of the entry.
	find func(body json.RawMessage, stored object) (port.Loss, error)
}

// lossCheckOf returns the check of an operation, and false if it loses nothing.
func lossCheckOf(operationID string) (lossCheck, bool) {
	switch operationID {
	case port.OperationUpdateTransaction:
		return lossCheck{port.OperationGetTransaction, hasTransactions, lostSplits}, true
	case "updateRecurrence":
		return lossCheck{getRecurrence, hasTransactions, lostRecurring}, true
	case "updateUser":
		return lossCheck{getUser, func(body object) bool { return !body.has(keyRole) }, lostIfSet(keyRole, port.LossRole)},
			true
	case "updateTag":
		return lossCheck{getTag, withoutLocation, lostIfSet(keyLatitude, port.LossLocation)}, true
	default:
		return lossCheck{}, false
	}
}

// Loss is [port.OperationAPI.Loss].
func (a *API) Loss(ctx context.Context, req port.FireflyRequest) (port.Loss, error) {
	check, ok := lossCheckOf(req.OperationID)
	if !ok {
		return port.Loss{}, nil
	}
	b, _, err := a.prepare(req)
	if err != nil {
		return port.Loss{}, err
	}
	body, _ := parseObject(req.JSON) // a valid object
	if !check.possible(body) {
		return port.Loss{}, nil
	}
	// The location of another tag would lead to a wrong answer.
	err = a.checkName(ctx, b.meta(), req.Args)
	if err != nil {
		return port.Loss{}, err
	}
	entry, found, err := a.lookup(ctx, check.read, req.Args[0])
	if err != nil || !found {
		return port.Loss{}, err
	}
	stored, _ := entry.object(keyAttributes)

	return check.find(req.JSON, stored)
}

// hasTransactions tells whether the body has transactions. Without any, Firefly III changes none or refuses the update.
func hasTransactions(body object) bool {
	var items []json.RawMessage

	return json.Unmarshal(body.get(keyTransactions), &items) == nil && len(items) > 0
}

// withoutLocation tells whether the body says nothing about a location. Null values say that it goes.
func withoutLocation(body object) bool {
	return body.get(keyLatitude) == nil && body.get(keyLongitude) == nil && body.get(keyZoom) == nil
}

// lostIfSet returns a check that reports kind if the entry has a value in the attribute.
func lostIfSet(attribute string, kind port.LossKind) func(json.RawMessage, object) (port.Loss, error) {
	return func(_ json.RawMessage, stored object) (port.Loss, error) {
		if !stored.has(attribute) {
			return port.Loss{}, nil
		}

		return port.Loss{Kind: kind}, nil
	}
}

// lostSplits finds the splits of a transaction that no sent one names. A single sent split changes a single stored one,
// whether it has an ID or not.
func lostSplits(body json.RawMessage, stored object) (port.Loss, error) {
	parts, err := compareParts(body, stored, keyJournal, "transaction")
	if err != nil || len(parts.lost) == 0 || parts.stored == 1 && parts.sent == 1 {
		return port.Loss{}, err
	}

	return port.Loss{Kind: port.LossSplit, IDs: parts.lost, OnlyIDs: parts.onlyIDs}, nil
}

// lostRecurring finds the transactions of a recurrence that no sent one names. If exactly one is left on each side,
// Firefly III takes them for each other. With the ID 0, it does not, and it can fail after it has deleted the others.
func lostRecurring(body json.RawMessage, stored object) (port.Loss, error) {
	parts, err := compareParts(body, stored, ownID, "recurrence")
	matched := !parts.zero && len(parts.lost) == 1 && parts.unnamed == 1
	if err != nil || len(parts.lost) == 0 || matched {
		return port.Loss{}, err
	}

	return port.Loss{Kind: port.LossRecurring, IDs: parts.lost, OnlyIDs: parts.onlyIDs}, nil
}

// comparedParts are the transactions in a body next to the stored ones.
type comparedParts struct {
	// sent and stored are the numbers of transactions, and lost has the IDs of the stored ones that no sent one names.
	sent, stored int
	lost         []string
	// unnamed is the number of sent ones without an ID or with null for it.
	unnamed int
	// zero tells whether a sent one has the ID 0, which means a new one.
	zero bool
	// onlyIDs tells whether every sent one has the ID of a stored one and nothing else.
	onlyIDs bool
}

// compareParts compares the transactions in body with those in the attributes of the entry, a transaction or a
// recurrence, by the number in the field with their ID. A number that the entry does not have is an error.
func compareParts(body json.RawMessage, attributes object, field, entry string) (comparedParts, error) {
	ids := storedParts(attributes, field)
	if len(ids) == 0 {
		return comparedParts{}, notSent(fmt.Errorf("%w: incomplete %s", port.ErrAnswer, entry))
	}
	sent := itemsOf(body, keyTransactions)
	parts := comparedParts{sent: len(sent), stored: len(ids), lost: slices.Clone(ids), onlyIDs: true}
	for i, raw := range sent {
		part, _ := parseObject(raw) // without fields if it is null
		text, _ := part.text(field)
		id := withoutZeros(text)
		parts.onlyIDs = parts.onlyIDs && id != "" && len(part) == 1
		switch {
		case text == "":
			parts.unnamed++
		case id == "":
			parts.zero = true
		case !slices.Contains(ids, id):
			return comparedParts{}, &port.InvalidRequestError{Reason: prefixed(itemPath(keyTransactions, i),
				fmt.Sprintf("the ID %s is not in this %s", id, entry))}
		default:
			parts.lost = slices.DeleteFunc(parts.lost, func(other string) bool { return other == id })
		}
	}

	return parts, nil
}

// storedParts returns the IDs of the transactions in the attributes of an entry, or none if one is missing.
func storedParts(attributes object, field string) []string {
	var stored []json.RawMessage
	if json.Unmarshal(attributes.get(keyTransactions), &stored) != nil {
		return nil
	}
	ids := make([]string, 0, len(stored))
	for _, raw := range stored {
		part, _ := parseObject(raw)
		text, _ := part.text(field)
		id := withoutZeros(text)
		if id == "" {
			return nil
		}
		ids = append(ids, id)
	}

	return ids
}

// withoutZeros returns an ID as the server prints it, because it reads 003 as 3 too. It is empty for 0.
func withoutZeros(id string) string { return strings.TrimLeft(id, "0") }
