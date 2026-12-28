package domain

import (
	"context"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// FireflyOptions are the settings of the service.
type FireflyOptions struct {
	// ReadOnly refuses every operation that changes something.
	ReadOnly bool
}

// Firefly gives access to the operations of a Firefly III instance, which holds the business logic. Its own rules
// are [FireflyOptions.ReadOnly] and those of the methods that combine several operations, such as
// [Firefly.LinkTransactions] and [Firefly.EditTransactions].
type Firefly struct {
	api *guardedAPI
}

// Operations returns the available operations, sorted by ID.
func (f *Firefly) Operations() []port.FireflyOperation { return f.api.Operations() }

// Allow returns [ErrReadOnly] if the settings forbid to call the operation, so that a caller can stop before it reads
// any input. An operation that is not known to change nothing counts as one that does.
func (f *Firefly) Allow(operationID string) error { return f.api.allow(operationID) }

// Check reports missing or unusable settings.
func (f *Firefly) Check() error { return f.api.Check() }

// Validate checks a request without sending it. It is allowed for every operation.
func (f *Firefly) Validate(req port.FireflyRequest) error { return f.api.Validate(req) }

// Call checks a request and sends it, unless [Firefly.Allow] forbids it. The caller closes the body of the result.
func (f *Firefly) Call(ctx context.Context, req port.FireflyRequest) (port.FireflyResult, error) {
	return f.api.Call(ctx, req)
}

// CallAll requests all pages of a list operation and returns one document with their entries, see
// [port.ListAPI.CallAll]. Like [Firefly.Call], it is refused if [Firefly.Allow] forbids the operation. The caller
// closes the body of the result.
func (f *Firefly) CallAll(ctx context.Context, req port.FireflyRequest) (port.FireflyResult, error) {
	return f.api.CallAll(ctx, req)
}

// ExtentOf returns the extent of the list in an answer of [Firefly.Call]. It is zero for a whole list, and for an
// answer that is not a page of a list.
func (f *Firefly) ExtentOf(answer []byte) port.ListExtent { return f.api.ExtentOf(answer) }
