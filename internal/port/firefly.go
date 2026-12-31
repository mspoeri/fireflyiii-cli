package port

import (
	"context"
	"io"
)

// FireflyAPI is the Firefly III API as the domain needs it.
type FireflyAPI interface {
	OperationAPI
	ListAPI
	LinkAPI
	EditAPI
	TextRules
}

// OperationAPI is the catalogue of operations, a check that sends nothing, and a call.
type OperationAPI interface {
	// Operations returns the available operations, sorted by ID.
	Operations() []FireflyOperation
	// Check reports missing or unusable settings as an error that matches [ErrNotConfigured] and the finding, for
	// example [ErrTokenEmpty].
	Check() error
	// Validate checks the request as Call does, but sends nothing. A failed check is an [*InvalidRequestError].
	// The body of an operation with a binary body is not read and may be nil.
	Validate(req FireflyRequest) error
	// Call checks the request and sends it. The caller closes the body of the result. The error matches
	// [ErrInvalidRequest], [ErrTransport] or, as a [*ResponseError], the kind of the API's answer.
	//
	// It first looks up what the API would misread: the IDs in the query of a report, the name of a tag or a
	// preference that starts with a number, and an object group or a location in a body. A wrong one is an
	// [*InvalidRequestError], which also matches [ErrNotFound] if the entry does not exist. A lookup can fail like any
	// call, and with [ErrAnswer]. Its error also matches [ErrNotSent]. For a list that the API would fill with other
	// entries, the result is an empty list.
	Call(ctx context.Context, req FireflyRequest) (FireflyResult, error)
	// Loss returns what an update leaves out and the API can delete, or a zero value. It only reads, and it sends
	// nothing if the request cannot lose anything or its entry does not exist. Its errors are those of Call, with an
	// [*InvalidRequestError] for an ID that is not in the entry.
	Loss(ctx context.Context, req FireflyRequest) (Loss, error)
}

// Loss is what an update of an entry leaves out and the API can delete for that reason.
type Loss struct {
	// Kind tells what it is, empty if nothing would be lost.
	Kind LossKind
	// IDs are the IDs of the lost parts of the entry, if it has parts.
	IDs []string
	// OnlyIDs tells whether the sent parts have nothing but their IDs.
	OnlyIDs bool
}

// LossKind is a word for what an update can delete.
type LossKind string

// What an update can delete.
const (
	LossSplit     LossKind = "split"
	LossRecurring LossKind = "recurring transaction"
	LossRole      LossKind = "role"
	LossLocation  LossKind = "location"
)

// ConnectionTester sends requests that change nothing to an address that is not in the settings yet. Its errors are
// those of [OperationAPI.Call].
type ConnectionTester interface {
	// Check reports an address or a token that cannot be used. It sends nothing.
	Check(address, token string) error
	// Probe sends a request without a token. It returns nil only if the server refuses it as Firefly III does.
	Probe(ctx context.Context, address string) error
	// Version returns the version of the Firefly III at address, which gets the token.
	Version(ctx context.Context, address, token string) (string, error)
}

// ListAPI reads lists that the server divides into pages.
type ListAPI interface {
	// CallAll requests the pages of a list operation one after the other and returns one JSON document in the form of a
	// single answer that holds the entries of all pages. If it notices that the list changed meanwhile, there is no
	// result but an error; not every change can be noticed. Besides the errors of Call, it returns [ErrListChanged],
	// [ErrPageIgnored], [ErrListTooLarge] and [ErrNoList].
	CallAll(ctx context.Context, req FireflyRequest) (FireflyResult, error)
	// ExtentOf returns the extent of the list in an answer of Call. It is zero for a whole list, and for an
	// answer that is not a page of a list. The method sends nothing.
	ExtentOf(answer []byte) ListExtent
}

// ListExtent tells how much of a list an answer holds. Both numbers are in the unit in which the server counts the
// list. For transactions that is not always the number of entries in the answer. They are 0 unless Cut is set.
type ListExtent struct {
	// Shown is the part of Total that is in the answer.
	Shown int
	// Total is the size of the list.
	Total int
	// Cut tells whether the list has more pages than the one in the answer.
	Cut bool
}

// The operations with which [LinkAPI] and [EditAPI] change something. The domain asks for them whether a change is
// allowed.
const (
	OperationStoreTransactionLink = "storeTransactionLink"
	OperationUpdateTransaction    = "updateTransaction"
)

// OperationGetTransaction is the operation that reads a transaction. Validate checks the ID of a transaction with it.
const OperationGetTransaction = "getTransaction"

// LinkAPI reads and creates links between transactions. Besides the errors of Call, and those of CallAll for a list,
// the methods return [ErrAnswer].
type LinkAPI interface {
	// Splits returns all splits of a transaction, at least one. Their Date and Amount are empty.
	Splits(ctx context.Context, transactionID string) ([]Split, error)
	// LinkTypes returns all link types.
	LinkTypes(ctx context.Context) ([]LinkType, error)
	// Links returns all links of a split, in both directions.
	Links(ctx context.Context, journalID string) ([]Link, error)
	// StoreLink creates a link, whose ID is ignored, and returns the new ID. It changes something, with
	// [OperationStoreTransactionLink]. After [ErrTransport], [ErrServer], [ErrUnexpected] or [ErrAnswer], the link may
	// exist.
	StoreLink(ctx context.Context, link Link) (string, error)
}

// LinkType is a kind of link. Both texts are the same if its links have no direction.
type LinkType struct {
	ID, Name string
	// Forward is the text between From and To of a [Link], such as "refunds", and Backward the one between To and From,
	// such as "is refunded by".
	Forward, Backward string
}

// Link is a link between two splits. From is the subject of [LinkType.Forward].
type Link struct {
	ID, TypeID string
	// From and To are journal IDs.
	From, To string
}

// EditAPI finds and changes transactions. Besides the errors of Call, and those of CallAll for a list, the methods
// return [ErrAnswer], for a transaction also if anything is missing that a change needs.
type EditAPI interface {
	// Names returns the names of all tags for [TextTag], and those of all categories for [TextCategory]. Any other field
	// is an error, and nothing is sent.
	Names(ctx context.Context, field TextField) ([]string, error)
	// SearchTransactions returns everything that a query finds, in the order of the server.
	SearchTransactions(ctx context.Context, query string) ([]FoundTransaction, error)
	// Transaction returns a transaction with all its splits.
	Transaction(ctx context.Context, id string) (Transaction, error)
	// UpdateTransaction changes splits of a transaction as Transaction returned it, and returns the transaction in the
	// answer. The other splits and fields stay, and the rules of Firefly III do not run. It changes something, with
	// [OperationUpdateTransaction]. After [ErrTransport], [ErrServer], [ErrUnexpected] or [ErrAnswer], the change may
	// have been made.
	UpdateTransaction(ctx context.Context, before *Transaction, changes []SplitChange) (Transaction, error)
}

// Split is a part of a transaction.
type Split struct {
	JournalID, Description string
	// Date and Amount are as Firefly III writes them.
	Date, Amount string
}

// StoredSplit is a split with everything that an edit compares or changes.
type StoredSplit struct {
	Split

	Tags []string
	// Category and Notes are nil if there is none.
	Category, Notes *string
	// Source and Destination are the IDs of the accounts, never empty.
	Source, Destination string
}

// FoundTransaction is a hit of a search. It has only the splits that match. It is a type of its own, because an update
// from it would delete the other splits.
type FoundTransaction struct {
	ID     string
	Splits []Split
}

// Transaction is a transaction with all its splits.
type Transaction struct {
	ID string
	// Title is nil if there is none, as in a transaction of one split.
	Title  *string
	Splits []StoredSplit
	// NotUpdatable is [ErrNoTitle] or [ErrOtherAccounts] if an update would fail or change more than it says, else nil.
	NotUpdatable error
}

// SplitChange holds the new values of a split. A field that is nil does not change.
type SplitChange struct {
	JournalID string
	// Tags replaces all tags. If it is empty but not nil, the split loses its tags.
	Tags            []string
	Category, Notes *string
}

// TextRules tells how Firefly III takes a text, before it is sent. The methods send nothing.
type TextRules interface {
	// StoredText returns the form of a text that Firefly III keeps as it is. Firefly III cleans the text that it
	// receives, so only this form is stored or, for a query, read as it was sent. It is empty if nothing is left.
	StoredText(field TextField, text string) string
	// MaxLength returns the number of characters that Firefly III accepts in a field, or 0 if that is left to the server.
	MaxLength(field TextField) int
	// CheckQuery returns a [*QueryError] for a query for transactions that Firefly III does not apply as it is written.
	// Such a query can find more transactions than intended.
	CheckQuery(query string) error
}

// TextField is a field whose text Firefly III cleans in its own way.
type TextField int

// The text fields.
const (
	TextTag TextField = iota
	TextCategory
	TextNote
	TextGroupTitle
	TextQuery
)

// FireflyRequest is one call of an operation.
type FireflyRequest struct {
	OperationID string
	// Args are the values of the operation's arguments, in the order of [FireflyOperation.Args].
	Args []string
	// Query holds the parameter values by API parameter name.
	Query map[string][]string
	// JSON is the body of an operation with [BodyJSON]. It is sent as it is. The caller has checked its text: a duplicate
	// field is not noticed here.
	JSON []byte
	// Upload is the body of an operation with [BodyBinary]. The caller closes it.
	Upload io.Reader
}

// FireflyResult is the answer to a successful call.
type FireflyResult struct {
	Kind ResultKind
	// Body streams the answer. It is never nil and empty for [ResultEmpty]. A read error matches [ErrTransport].
	Body io.ReadCloser
}

// ResultKind says what a successful call answers with.
type ResultKind int

// The result kinds.
const (
	ResultEmpty ResultKind = iota
	ResultJSON
	ResultBinary
)

// BodyKind says what an operation takes as its body.
type BodyKind int

// The body kinds.
const (
	BodyNone BodyKind = iota
	BodyJSON
	BodyBinary
)

// ValueKind is the type of a value, as the word for it in the output of the CLI.
type ValueKind string

// The value kinds.
const (
	ValueString  ValueKind = "string"
	ValueInteger ValueKind = "integer"
	ValueNumber  ValueKind = "number"
	ValueBoolean ValueKind = "boolean"
	// ValueObject is a JSON object with known fields. Only a [FireflyField] has it.
	ValueObject ValueKind = "object"
	// ValueAny is a value that is not described further, such as an object with free keys. Only a [FireflyField] has it.
	ValueAny ValueKind = "any"
)

// FireflyOperation describes one operation of the API.
type FireflyOperation struct {
	ID string
	// Resource is the resource the operation belongs to, for example "accounts".
	Resource string
	Summary  string
	// Changes tells whether a call changes something in Firefly III or makes it act, for example send a message.
	Changes bool
	// Paged tells whether the operation answers with one page of a list. Its parameters are then "page" and "limit".
	Paged  bool
	Args   []FireflyArg
	Params []FireflyParam
	Body   BodyKind
	// BodyFields are the fields of a JSON body, sorted by name; empty if the body is an object with free keys.
	BodyFields []FireflyField
	// BodyRequired are the names of the top-level fields that a body must contain, because their values are lost
	// otherwise. They are required in BodyFields too.
	BodyRequired []string
	// BodyExample is a small JSON body, with IDs that no object has. It passes the check, unless it has a placeholder for
	// a value that could do harm. It is empty if the operation takes no JSON.
	BodyExample string
	// Results are the kinds a successful call can answer with.
	Results []ResultKind
}

// FireflyArg is a mandatory argument that names the object of an operation.
type FireflyArg struct {
	Name  string
	Usage string
	// Mask is the text to show in place of the value, which is a secret. It is empty for any other argument.
	Mask string
	// Example is a valid value. If the operation changes something, it is a placeholder that names no object, and else it
	// can name one that exists.
	Example string
}

// FireflyParam is a parameter of an operation.
type FireflyParam struct {
	Name string
	Kind ValueKind
	// List tells whether the parameter takes several values of Kind.
	List     bool
	Required bool
	Usage    string
	// Enum holds the values the parameter accepts, in the order of the API description; empty if it is not an enum.
	Enum []string
	// Example is a valid value, for a list one of its values. If the operation changes something, it can be a placeholder
	// that the check refuses. It is empty if an example of a call leaves the parameter out.
	Example string
}

// FireflyField describes a field of a JSON body.
type FireflyField struct {
	Name string
	Kind ValueKind
	// List tells whether the field takes a list of values of Kind.
	List bool
	// Required is a hint, except for the names in [FireflyOperation.BodyRequired]: a call without the field is not refused
	// before it is sent, and the API may do without it.
	Required bool
	// Enum holds the values the field accepts besides null, sorted; empty if it is not an enum.
	Enum []string
	// Fields are the fields of a [ValueObject], sorted by name.
	Fields []FireflyField
}
