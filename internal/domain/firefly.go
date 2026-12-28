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

// Firefly gives access to the operations of a Firefly III instance. Its only rule is [FireflyOptions.ReadOnly]:
// Firefly III holds the business logic.
type Firefly struct {
	api  port.FireflyAPI
	opts FireflyOptions
	// reading holds the IDs of the operations that change nothing. It is filled only for ReadOnly.
	reading map[string]bool
}

// NewFirefly returns the service on top of api.
func NewFirefly(api port.FireflyAPI, opts FireflyOptions) *Firefly {
	f := &Firefly{api: api, opts: opts, reading: map[string]bool{}}
	if !opts.ReadOnly {
		return f
	}
	operations := api.Operations()
	for i := range operations {
		if !operations[i].Changes {
			f.reading[operations[i].ID] = true
		}
	}

	return f
}

// Operations returns the available operations, sorted by ID.
func (f *Firefly) Operations() []port.FireflyOperation { return f.api.Operations() }

// Allow returns [ErrReadOnly] if the settings forbid to call the operation, so that a caller can stop before it reads
// any input. An operation that is not known to change nothing counts as one that does.
func (f *Firefly) Allow(operationID string) error {
	if f.opts.ReadOnly && !f.reading[operationID] {
		return ErrReadOnly
	}

	return nil
}

// Check reports missing or unusable settings.
func (f *Firefly) Check() error { return f.api.Check() }

// Validate checks a request without sending it. It is allowed for every operation.
func (f *Firefly) Validate(req port.FireflyRequest) error { return f.api.Validate(req) }

// Call checks a request and sends it, unless [Firefly.Allow] forbids it. The caller closes the body of the result.
func (f *Firefly) Call(ctx context.Context, req port.FireflyRequest) (port.FireflyResult, error) {
	if err := f.Allow(req.OperationID); err != nil {
		return port.FireflyResult{}, err
	}

	return f.api.Call(ctx, req)
}

// IgnoredSearchOperators returns the operators in a query for transactions that Firefly III drops without an error:
// each name once, in the order of the query and in lower case.
func (f *Firefly) IgnoredSearchOperators(query string) []string {
	return f.api.IgnoredSearchOperators(query)
}
