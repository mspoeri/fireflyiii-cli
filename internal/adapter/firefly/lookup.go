package firefly

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// The operations that read an entry before a request that concerns it.
const (
	getRecurrence = "getRecurrence"
	getTag        = "getTag"
	getUser       = "getUser"
	getPreference = "getPreference"
	getLinkType   = "getLinkType"
	getGroup      = "getObjectGroup"
)

// emptyPage is the answer to a list of transactions that has none.
const emptyPage = `{"data":[],"meta":{"pagination":` +
	`{"total":0,"count":0,"per_page":50,"current_page":1,"total_pages":1}}}`

// zeros in front of an ID make the server read it as an ID, unless an entry has the whole text as its name.
const zeros = "00000000000000000000"

const digits = "0123456789"

// lookup reads the entry with the ID before another request, and false if there is none. The entry has attributes. An
// error matches [port.ErrNotSent].
func (a *API) lookup(ctx context.Context, operationID, id string) (object, bool, error) {
	result, err := a.send(ctx, port.FireflyRequest{OperationID: operationID, Args: []string{id}}, false)
	if errors.Is(err, port.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, notSent(err)
	}
	answer, err := readAnswer(result)
	if err != nil {
		return nil, false, notSent(err)
	}
	entry, _ := answer.object(keyData)
	if _, ok := entry.object(keyAttributes); !ok {
		return nil, false, notSent(fmt.Errorf("%w: no attributes", port.ErrAnswer))
	}

	return entry, true, nil
}

func notSent(err error) error { return fmt.Errorf("%w: %w", port.ErrNotSent, err) }

// checkStored refuses a request that Firefly III would misread because of what it has stored. Its errors are those that
// [port.OperationAPI.Call] describes for a lookup. It returns true if the right answer is [emptyPage].
func (a *API) checkStored(ctx context.Context, meta *operationMeta, req port.FireflyRequest) (bool, error) {
	if err := a.checkName(ctx, meta, req.Args); err != nil {
		return false, err
	}
	if err := a.checkReportIDs(ctx, meta, req.Query); err != nil {
		return false, err
	}
	if err := a.checkLocation(ctx, req); err != nil {
		return false, err
	}
	if err := a.checkGroup(ctx, req.JSON); err != nil {
		return false, err
	}

	return a.emptyList(ctx, req)
}

// namedArg is a path argument with the name of a tag or a preference. If Firefly III 6.7.25 finds no such name, it
// takes the number at the start of the text for an ID (TagOrId.php, routeBinder in Preference.php).
type namedArg struct {
	// kind is the word for the entry, read the operation that reads it, and attribute the one with its name.
	kind, read, attribute string
	// name is the name that the entry must have.
	name string
}

// namedArgOf returns the first argument of an operation, and false if the server cannot take it for an ID.
func namedArgOf(meta *operationMeta, args []string) (namedArg, bool) {
	switch {
	case strings.HasPrefix(meta.Path, "/v1/tags/{"):
		number := strings.TrimPrefix(strings.TrimLeft(args[0], " \t\n\r\v\f"), "+")

		return namedArg{kind: keyTag, read: getTag, attribute: keyTag, name: args[0]}, startsWithDigit(number)
	case strings.HasPrefix(meta.Path, "/v1/preferences/{"):
		// normalizeName in Preference.php
		name := strings.Map(func(r rune) rune {
			if strings.ContainsRune(digits+"abcdefghijklmnopqrstuvwxyz_-.", lowerASCII(r)) {
				return lowerASCII(r)
			}

			return -1
		}, args[0])

		return namedArg{kind: "preference", read: getPreference, attribute: keyName, name: name}, startsWithDigit(name)
	default:
		return namedArg{}, false
	}
}

func startsWithDigit(text string) bool { return strings.IndexAny(text, digits) == 0 }

// checkName refuses the name of a tag or a preference if Firefly III takes another entry for it. It sends nothing for
// a name that does not start with a number. An argument that is a number is an ID, but the server prefers an entry
// with this name, so it is refused if there are both.
func (a *API) checkName(ctx context.Context, meta *operationMeta, args []string) error {
	arg, ok := namedArgOf(meta, args)
	if !ok {
		return nil
	}
	refused := func(format string, values ...any) error {
		return &port.InvalidRequestError{Arg: meta.Args[0].Name, Reason: fmt.Sprintf(format, values...)}
	}
	entry, found, err := a.lookupNamed(ctx, &arg, args[0])
	isNumber := strings.Trim(args[0], digits) == ""
	switch {
	case err != nil || !found, isNumber && entry.id == withoutZeros(args[0]):
		return err
	case !strings.EqualFold(entry.name, arg.name):
		return fmt.Errorf("%w: %w", port.ErrNotFound,
			refused("Firefly III takes the %s %q with the ID %s for it", arg.kind, entry.name, entry.id))
	case !isNumber:
		return nil
	}
	other, found, err := a.lookupNamed(ctx, &arg, zeros+args[0])
	if err != nil || !found {
		return err
	}

	return refused("it is the name of the %s with the ID %s and also the ID of the %s %q; a zero in front makes it an ID",
		arg.kind, entry.id, arg.kind, other.name)
}

// namedEntry is a tag or a preference.
type namedEntry struct{ id, name string }

// lookupNamed is [API.lookup] for a tag or a preference.
func (a *API) lookupNamed(ctx context.Context, arg *namedArg, text string) (namedEntry, bool, error) {
	entry, found, err := a.lookup(ctx, arg.read, text)
	if err != nil || !found {
		return namedEntry{}, false, err
	}
	id, hasID := entry.text(keyID)
	attributes, _ := entry.object(keyAttributes)
	name, hasName := attributes.text(arg.attribute)
	if !hasID || !hasName {
		return namedEntry{}, false, notSent(fmt.Errorf("%w: incomplete %s", port.ErrAnswer, arg.kind))
	}

	return namedEntry{id: id, name: name}, true, nil
}

// emptyList tells whether the request is for the transactions of a recurrence or a link type that has none. Firefly III
// 6.7.25 returns all transactions for them, because findNothing in the ListController of both has no effect.
func (a *API) emptyList(ctx context.Context, req port.FireflyRequest) (bool, error) {
	var parent string
	var filled bool
	var err error
	switch req.OperationID {
	case "listTransactionByRecurrence":
		parent = getRecurrence
		filled, err = a.hasRecurred(ctx, withoutZeros(req.Args[0]))
	case "listTransactionByLinkType":
		parent = getLinkType
		filled, err = a.hasLinks(ctx, withoutZeros(req.Args[0]))
	default:
		return false, nil
	}
	if err != nil {
		return false, notSent(err)
	}
	if filled {
		return false, nil
	}
	_, found, err := a.lookup(ctx, parent, req.Args[0])

	return found, err // without the parent, the server answers itself
}

// hasRecurred tells whether a recurrence has created a transaction.
func (a *API) hasRecurred(ctx context.Context, id string) (bool, error) {
	data, err := a.readPage(ctx, port.FireflyRequest{
		OperationID: opSearchTransactions,
		Query:       map[string][]string{"query": {"recurrence_id:" + id}, "limit": {"1"}},
	}, 1, maxListBytes, false)
	if err != nil {
		return false, err
	}
	found, err := parsePage(data)
	if err != nil {
		return false, err
	}

	return found.total > 0, nil
}

// hasLinks tells whether there is a link of the type.
func (a *API) hasLinks(ctx context.Context, typeID string) (bool, error) {
	links, err := a.list(ctx, port.FireflyRequest{
		OperationID: "listTransactionLink", Query: map[string][]string{"limit": {"1000"}},
	}, keyLinkType)

	return slices.ContainsFunc(links, func(link map[string]string) bool { return link[keyLinkType] == typeID }), err
}

// checkLocation refuses null in the location of an account that has one. Firefly III 6.7.25 keeps the location then.
func (a *API) checkLocation(ctx context.Context, req port.FireflyRequest) error {
	body, _ := parseObject(req.JSON)
	null := slices.ContainsFunc([]string{keyLatitude, keyLongitude, keyZoom}, func(field string) bool {
		return body.get(field) != nil && !body.has(field)
	})
	if req.OperationID != updateAccountOperation || !null {
		return nil
	}
	account, _, err := a.lookup(ctx, getAccount, req.Args[0]) // without an account, the server answers itself
	if err != nil {
		return err
	}
	if attributes, _ := account.object(keyAttributes); !attributes.has(keyLatitude) {
		return nil
	}

	return &port.InvalidRequestError{Reason: "Firefly III cannot remove the location of an account; leave out latitude, " +
		"longitude and zoom_level, or send all three with a value"}
}

// checkGroup refuses a body that names two object groups. Firefly III 6.7.25 uses the ID for an account, and the title
// for a bill or a piggy bank.
func (a *API) checkGroup(ctx context.Context, body json.RawMessage) error {
	fields, _ := parseObject(body)
	id, _ := fields.text(keyGroupID)
	title, _ := fields.text(keyGroupName)
	if title = cleanLine(title); title == "" || withoutZeros(id) == "" {
		return nil
	}
	group, found, err := a.lookup(ctx, getGroup, id)
	if err != nil || !found {
		return err // the server decides about an unknown ID
	}
	attributes, _ := group.object(keyAttributes)
	stored, ok := attributes.text("title")
	switch {
	case !ok:
		return notSent(fmt.Errorf("%w: incomplete object group", port.ErrAnswer))
	case stored != title:
		return &port.InvalidRequestError{Reason: fmt.Sprintf("object_group_id %s is the group %q and not the one in "+
			"object_group_title; send only one of the two", id, stored)}
	default:
		return nil
	}
}
