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
// are [FireflyOptions.ReadOnly], [LossError] and those of the methods that combine several operations, such as
// [Firefly.LinkTransactions] and [Firefly.EditTransactions].
type Firefly struct {
	api *guardedAPI
}

// Allow returns [ErrReadOnly] if the settings forbid to call the operation, so that a caller can stop before it reads
// any input. An operation that is not known to change nothing counts as one that does.
func (f *Firefly) Allow(operationID string) error { return f.api.allow(operationID) }

// Check reports missing or unusable settings.
func (f *Firefly) Check() error { return f.api.Check() }

// Validate checks a request without sending it. It is allowed for every operation.
func (f *Firefly) Validate(req port.FireflyRequest) error { return f.api.Validate(req) }

// Call checks a request and sends it, unless [Firefly.Allow] forbids it or it is an update with a [LossError]. The
// caller closes the body of the result.
func (f *Firefly) Call(ctx context.Context, req port.FireflyRequest) (port.FireflyResult, error) {
	if err := f.api.allow(req.OperationID); err != nil {
		return port.FireflyResult{}, err
	}
	loss, err := f.api.Loss(ctx, req)
	if err != nil {
		return port.FireflyResult{}, err
	}
	// Nothing but the IDs of recurring transactions can only be meant to delete the others, and the API has no other way.
	// Splits have an operation for that.
	intended := loss.Kind == port.LossRecurring && loss.OnlyIDs
	if loss.Kind != "" && !intended {
		return port.FireflyResult{}, &LossError{Loss: loss}
	}

	return f.api.Call(ctx, req)
}

// CallAll is [port.ListAPI.CallAll], unless [Firefly.Allow] forbids the operation.
func (f *Firefly) CallAll(ctx context.Context, req port.FireflyRequest) (port.FireflyResult, error) {
	return f.api.CallAll(ctx, req)
}

// ExtentOf is [port.ListAPI.ExtentOf].
func (f *Firefly) ExtentOf(answer []byte) port.ListExtent { return f.api.ExtentOf(answer) }
