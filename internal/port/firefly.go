package port

import (
	"context"
	"io"
)

// FireflyAPI is the Firefly III API as the domain needs it: a catalogue of operations, a check that sends nothing,
// a call, and a check of search queries.
type FireflyAPI interface {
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
	Call(ctx context.Context, req FireflyRequest) (FireflyResult, error)
	// IgnoredSearchOperators returns the operators in a query for transactions that Firefly III drops without an error:
	// names that it does not know or never applies, and any name that is followed by another name or a bracket before it
	// has a value. Each name is there once, in the order of the query and in lower case. Such a query can find more
	// transactions than intended, or none. An operator without a value at the end of the query is applied, so it is not in
	// the result unless it is ignored anyway. The method sends nothing.
	IgnoredSearchOperators(query string) []string
}

// FireflyRequest is one call of an operation.
type FireflyRequest struct {
	OperationID string
	// Args are the values of the operation's arguments, in the order of [FireflyOperation.Args].
	Args []string
	// Query holds the parameter values by API parameter name.
	Query map[string][]string
	// Body is one JSON document or raw bytes, depending on the body kind of the operation, and nil without a body. The
	// caller has checked the text of a document: a duplicate field is not noticed here.
	Body io.Reader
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

// ValueKind is the type of a value.
type ValueKind int

// The value kinds.
const (
	ValueString ValueKind = iota
	ValueInteger
	ValueNumber
	ValueBoolean
	// ValueObject is a JSON object with known fields. Only a [FireflyField] has it.
	ValueObject
	// ValueAny is a value that is not described further, such as an object with free keys. Only a [FireflyField] has it.
	ValueAny
)

// FireflyOperation describes one operation of the API.
type FireflyOperation struct {
	ID string
	// Resource is the resource the operation belongs to, for example "accounts".
	Resource string
	Summary  string
	// Changes tells whether a call changes something in Firefly III or makes it act, for example send a message.
	Changes bool
	Args    []FireflyArg
	Params  []FireflyParam
	Body    BodyKind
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
