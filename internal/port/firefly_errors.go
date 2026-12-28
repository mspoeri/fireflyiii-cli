package port

import "errors"

// Errors of a call that got no answer from the API.
var (
	// ErrInvalidRequest marks a request that failed its check and was not sent.
	ErrInvalidRequest = errors.New("invalid request")
	// ErrNotConfigured marks missing or unusable settings.
	ErrNotConfigured = errors.New("firefly not configured")
	// ErrUnknownOperation marks a request for an operation that does not exist.
	ErrUnknownOperation = errors.New("unknown operation")
	// ErrTransport marks a call without a complete answer; the request may have been applied.
	ErrTransport = errors.New("transport")
)

// The findings about unusable settings, each reported together with [ErrNotConfigured]. Their texts are part of the
// output of the CLI. How to set a setting is not said here: that belongs to the command line.
var (
	// ErrTokenEmpty marks a missing token.
	ErrTokenEmpty = errors.New("token is empty")
	// ErrTokenInvalid marks a token that cannot be sent.
	ErrTokenInvalid = errors.New("token contains a line break or another invalid character")
	// ErrURLEmpty marks a missing address.
	ErrURLEmpty = errors.New("url is empty")
	// ErrURLInvalid marks an address that is not one of a web server.
	ErrURLInvalid = errors.New("url is not an http or https URL")
	// ErrURLQuery marks an address to which no path can be appended.
	ErrURLQuery = errors.New("url contains a query or a fragment")
	// ErrTimeoutNegative marks a timeout below zero.
	ErrTimeoutNegative = errors.New("timeout is negative")
)

// The kinds of a [ResponseError]. Their texts are part of the output of the CLI.
var (
	// ErrUnauthorized marks an answer to a missing or wrong token.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrForbidden marks a call the token's user may not make.
	ErrForbidden = errors.New("forbidden")
	// ErrNotFound marks an object that does not exist.
	ErrNotFound = errors.New("not found")
	// ErrRejected marks a request whose content the API refused.
	ErrRejected = errors.New("rejected")
	// ErrRedirected marks an answer that points to another address; it is never followed.
	ErrRedirected = errors.New("redirected")
	// ErrServer marks a failure inside Firefly III.
	ErrServer = errors.New("server error")
	// ErrUnexpected marks any other answer.
	ErrUnexpected = errors.New("unexpected response")
)

// Errors of [ListAPI]. After each of them there is no result.
var (
	// ErrListChanged marks a list whose pages do not fit together, because entries were added, removed or moved
	// meanwhile. Nothing is wrong with the request, so it can be repeated.
	ErrListChanged = errors.New("the list changed while its pages were read, repeat the call")
	// ErrPageIgnored marks a list that the server does not divide into pages as requested. Repeating the call does not
	// help, but one page that is large enough for the list does.
	ErrPageIgnored = errors.New("the server answered with another page than the requested one")
	// ErrListTooLarge marks a list that is too large to be held in memory.
	ErrListTooLarge = errors.New("the list is larger than 64 MiB")
	// ErrNoList marks an answer that is not valid JSON or not a page of a list.
	ErrNoList = errors.New("the answer is not a page of a list")
)

// ErrAnswer marks an answer of [LinkAPI] or [EditAPI] that cannot be read or lacks something that is needed to go on.
// After a change, it does not tell whether the change was made.
var ErrAnswer = errors.New("unusable answer")

// The reasons in [Transaction.NotUpdatable].
var (
	// ErrOtherAccounts marks a transaction whose splits have different accounts where Firefly III makes them equal with
	// every update. A change would move money from one account to another.
	ErrOtherAccounts = errors.New("the splits of the transaction have different accounts, " +
		"and Firefly III would give all of them the same one")
	// ErrNoTitle marks a transaction of several splits without a title. Firefly III refuses to update it.
	ErrNoTitle = errors.New("the transaction has several splits, but no group title, " +
		"so Firefly III refuses every update")
)

// InvalidRequestError says why a request failed its check. It matches [ErrInvalidRequest].
type InvalidRequestError struct {
	// Arg or Param is the name of the argument or parameter with the invalid value; both are empty for any other
	// reason.
	Arg   string
	Param string
	// Value is the invalid value of Param, if Reason quotes it.
	Value string
	// Reason is the finding, without the name.
	Reason string
}

// Error returns the detail after the text of [ErrInvalidRequest].
func (e *InvalidRequestError) Error() string { return ErrInvalidRequest.Error() + ": " + e.Detail() }

// Detail returns the reason with the name it belongs to, for example "query type: invalid value ...".
func (e *InvalidRequestError) Detail() string {
	switch {
	case e.Arg != "":
		return "path " + e.Arg + ": " + e.Reason
	case e.Param != "":
		return "query " + e.Param + ": " + e.Reason
	default:
		return e.Reason
	}
}

// Unwrap returns [ErrInvalidRequest].
func (*InvalidRequestError) Unwrap() error { return ErrInvalidRequest }

// TransportError holds the cause of a call without a complete answer. It matches [ErrTransport] and its cause.
type TransportError struct {
	Cause error
}

// Error returns the cause after the text of [ErrTransport].
func (e *TransportError) Error() string { return ErrTransport.Error() + ": " + e.Cause.Error() }

// Unwrap returns [ErrTransport] and the cause.
func (e *TransportError) Unwrap() []error { return []error{ErrTransport, e.Cause} }

// ResponseError is an answer that reports a failure or cannot come from the API. It matches its Kind.
type ResponseError struct {
	// Kind is one of the kinds declared in this package, from [ErrUnauthorized] to [ErrUnexpected].
	Kind error
	// Message is the text of the API, empty if the answer has none.
	Message string
	// Unauthenticated tells, for [ErrUnauthorized], that the API did not accept the credentials, as opposed to a lack of
	// rights.
	Unauthenticated bool
	// UnexpectedFormat tells, for [ErrUnexpected], that the answer reported no failure but has a format the operation
	// does not return. It probably came from another server than Firefly III.
	UnexpectedFormat bool
	// Fields holds the messages per field of a rejected request, in the order of the API.
	Fields map[string][]string
}

// Error returns the kind and the message, if there is one.
func (e *ResponseError) Error() string {
	if e.Message == "" {
		return e.Kind.Error()
	}

	return e.Kind.Error() + ": " + e.Message
}

// Unwrap returns the kind.
func (e *ResponseError) Unwrap() error { return e.Kind }

// QueryError refuses a query for transactions.
type QueryError struct {
	Reason QueryReason
	// Operator is in lower case, and empty for a word in quotes.
	Operator string
}

// Error leaves the reason to the caller, who has the words for it.
func (*QueryError) Error() string { return "query refused" }
