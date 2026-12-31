package firefly

import (
	"cmp"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// The operations whose bodies have checks of their own, besides those with a name elsewhere.
const (
	storeTransactionOperation = "storeTransaction"
	storeRuleOperation        = "storeRule"
	updateRuleOperation       = "updateRule"
	updateAttachmentOperation = "updateAttachment"
	updateAccountOperation    = "updateAccount"
	updatePiggyBankOperation  = "updatePiggyBank"
)

// uncheckedActions holds the types of rule actions whose value Firefly III 6.7.25 reads although it does not require
// it, separated by white space: the types of the API description that config/firefly.php has in rule-actions, but not
// in context-rule-actions. For those in both, the server reports a missing value itself.
const uncheckedActions = `
clear_budget clear_category clear_notes convert_deposit convert_withdrawal delete_transaction remove_all_tags
`

// keyValue is the field for the value of an action or a trigger.
const keyValue = "value"

// The fields for the object group of an account, a bill or a piggy bank.
const (
	keyGroupID   = "object_group_id"
	keyGroupName = "object_group_title"
)

// The fields for a location.
const (
	keyLatitude    = "latitude"
	keyLongitude   = "longitude"
	keyZoom        = "zoom_level"
	locationFields = 3
)

// uselessOperation returns the reason if Firefly III 6.7.25 never gives a right answer to the operation. The commands
// stay, because every operation of the API description has one.
func uselessOperation(operationID string) string {
	switch operationID {
	case "validateActionExpression":
		return "Firefly III calls every expression valid"
	case "listExchangeRatesByCurrency":
		return "Firefly III has no code for it"
	default:
		return ""
	}
}

// checkJSON checks the JSON body: its form with [checkBody], then what the operation cannot use.
func (b *binding) checkJSON(body json.RawMessage) error {
	if err := checkBody(body, reflect.TypeOf(b.Body).Elem(), b.Meta.BodyRequired); err != nil {
		return err
	}

	return checkContent(b.Meta.ID, body)
}

// checkContent refuses values that are valid one by one, but that Firefly III 6.7.25 misreads or fails on because of
// the operation or of the fields next to them. body has passed [checkBody].
func checkContent(operationID string, body json.RawMessage) error {
	check, ok := map[string]func(body json.RawMessage) string{
		storeTransactionOperation: func(body json.RawMessage) string {
			return eachItem(body, keyTransactions, partOfNewLocation)
		},
		port.OperationUpdateTransaction: partOfUpdatedLocation,
		storeRuleOperation:              valuelessActions,
		updateRuleOperation: func(body json.RawMessage) string {
			return cmp.Or(valuelessActions(body), eachItem(body, "triggers", valuelessTrigger))
		},
		updateAttachmentOperation: attachmentWithoutID,
		updateAccountOperation:    ignoredGroupTitle,
		updatePiggyBankOperation:  noObjectGroup,
		storePreferenceOperation:  emptyPreference,
	}[operationID]
	if !ok {
		return nil
	}
	if reason := check(body); reason != "" {
		return &port.InvalidRequestError{Reason: reason}
	}

	return nil
}

// checkQueryContent refuses values that are valid one by one, but that Firefly III 6.7.25 misreads or fails on. The
// values of query are bound. It refuses any query of [uselessOperation].
func checkQueryContent(operationID string, query map[string][]string) error {
	if reason := uselessOperation(operationID); reason != "" {
		return &port.InvalidRequestError{Reason: reason}
	}
	if operationID == opSearchTransactions {
		if reason := misreadOperator(strings.Join(query[paramQuery], " ")); reason != "" {
			return &port.InvalidRequestError{Param: paramQuery, Reason: reason}
		}
	}

	return reversedPeriod(query)
}

// itemsOf returns the items of the list called name in body, or none if it has no such list.
func itemsOf(body json.RawMessage, name string) []json.RawMessage {
	fields, _ := parseObject(body) // body is a valid object
	var items []json.RawMessage
	if json.Unmarshal(fields.get(name), &items) != nil {
		return nil
	}

	return items
}

// eachItem returns the first finding of check in the objects of the list called name in body, with the path of the
// object. It is empty if there is none.
func eachItem(body json.RawMessage, name string, check func(item object) string) string {
	for i, raw := range itemsOf(body, name) {
		item, _ := parseObject(raw) // without fields if it is null
		if reason := check(item); reason != "" {
			return prefixed(itemPath(name, i), reason)
		}
	}

	return ""
}

// reasonLocation says what a split with a part of a location lacks.
const reasonLocation = "a location needs latitude, longitude and zoom_level; send all three or none of them"

// partOfNewLocation refuses a new split with a part of a location, which Firefly III drops without an error. Null
// values without another one pass: there is nothing to drop.
func partOfNewLocation(split object) string {
	latitude, longitude, zoom := split.has(keyLatitude), split.has(keyLongitude), split.has(keyZoom)
	if latitude == longitude && longitude == zoom {
		return ""
	}

	return reasonLocation
}

// partOfUpdatedLocation refuses a part of a location in an update of a transaction. A split without an ID or
// with the ID 0 is a new one if the update has several splits. A single one counts as a changed split: it is new only
// if the transaction has several splits, which the body does not tell.
func partOfUpdatedLocation(body json.RawMessage) string {
	several := len(itemsOf(body, keyTransactions)) > 1

	return eachItem(body, keyTransactions, func(split object) string {
		if id, _ := split.text(keyJournal); several && (id == "0" || !split.has(keyJournal)) {
			return partOfNewLocation(split)
		}

		return partOfChangedLocation(split)
	})
}

// partOfChangedLocation refuses a changed split with a part of a location, on which Firefly III fails. It needs all
// three fields, and either both coordinates or neither. If only zoom_level is null, it stores 0.
func partOfChangedLocation(split object) string {
	given := 0
	for _, name := range []string{keyLatitude, keyLongitude, keyZoom} {
		if split.get(name) != nil {
			given++
		}
	}
	latitude, longitude := split.has(keyLatitude), split.has(keyLongitude)
	switch {
	case given == 0,
		given == locationFields && latitude && longitude,
		given == locationFields && !latitude && !longitude && !split.has(keyZoom):
		return ""
	default:
		return reasonLocation
	}
}

// emptyPreference refuses a preference whose data is null or a text without visible characters. Firefly III deletes the
// preference of that name then, and reports success. Only language and locale stay, and the answer is a server error.
// It stores every other value, also false, 0 and an empty list.
func emptyPreference(body json.RawMessage) string {
	preference, _ := parseObject(body) // body is a valid object
	text, isText := preference.text(keyData)
	if preference.has(keyData) && (!isText || trimText(text) != "") {
		return ""
	}

	return "data: empty value; send a value, because Firefly III stores none and can delete the preference"
}

func valuelessActions(body json.RawMessage) string { return eachItem(body, "actions", valuelessAction) }

// valuelessAction refuses an action without a value if Firefly III would fail on it. A value of null passes: it is
// stored as an empty one.
func valuelessAction(action object) string {
	kind, _ := action.text(keyType)
	if action.get(keyValue) != nil || !slices.Contains(strings.Fields(uncheckedActions), kind) {
		return ""
	}

	return `value is missing, and Firefly III fails without it; send "value": "" if the action needs none`
}

// valuelessTrigger refuses a trigger without a value in an update, on which Firefly III fails whatever its type is. It
// reports a missing type itself, and a new rule can have triggers without a value.
func valuelessTrigger(trigger object) string {
	if trigger.get(keyValue) != nil || !trigger.has(keyType) {
		return ""
	}

	return `value is missing, and Firefly III fails without it; send "value": "true" if the trigger needs none`
}

// attachmentWithoutID refuses to move an attachment to an object that only its type names. Firefly III ignores the type
// then, and reports success.
func attachmentWithoutID(body json.RawMessage) string {
	attachment, _ := parseObject(body) // body is a valid object
	if !attachment.has("attachable_type") || attachment.get("attachable_id") != nil {
		return ""
	}

	return "attachable_id is missing; without it Firefly III ignores attachable_type"
}

// noObjectGroup refuses the ID 0 to take a piggy bank out of its object group, which only a title does. Firefly III
// ignores the ID next to one.
func noObjectGroup(body json.RawMessage) string {
	piggyBank, _ := parseObject(body) // body is a valid object
	if !hasGroupZero(piggyBank) || piggyBank.get(keyGroupName) != nil {
		return ""
	}

	return `object_group_id: Firefly III ignores 0; send "object_group_title": "" to take the piggy bank out of its group`
}

// ignoredGroupTitle refuses the ID 0 next to a title in an update of an account: Firefly III takes the account out of
// its object group and ignores the title. A new account, a bill and a piggy bank get the group with the title.
func ignoredGroupTitle(body json.RawMessage) string {
	account, _ := parseObject(body) // body is a valid object
	title, _ := account.text(keyGroupName)
	if !hasGroupZero(account) || cleanLine(title) == "" {
		return ""
	}

	return "object_group_title: Firefly III ignores it next to the object_group_id 0; send only one of the two"
}

func hasGroupZero(body object) bool {
	id, _ := body.text(keyGroupID)

	return id != "" && withoutZeros(id) == ""
}
