package domain

import (
	"context"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// Firefly gives access to the operations of a Firefly III instance. It adds no rules of its own: Firefly III holds
// the business logic.
type Firefly struct {
	api port.FireflyAPI
}

// NewFirefly returns the service on top of api.
func NewFirefly(api port.FireflyAPI) *Firefly {
	return &Firefly{api: api}
}

// Operations returns the available operations, sorted by ID.
func (f *Firefly) Operations() []port.FireflyOperation { return f.api.Operations() }

// Check reports missing or unusable settings.
func (f *Firefly) Check() error { return f.api.Check() }

// Validate checks a request without sending it.
func (f *Firefly) Validate(req port.FireflyRequest) error { return f.api.Validate(req) }

// Call checks a request and sends it. The caller closes the body of the result.
func (f *Firefly) Call(ctx context.Context, req port.FireflyRequest) (port.FireflyResult, error) {
	return f.api.Call(ctx, req)
}

// IgnoredSearchOperators returns the operators in a query for transactions that Firefly III drops without an error:
// each name once, in the order of the query and in lower case.
func (f *Firefly) IgnoredSearchOperators(query string) []string {
	return f.api.IgnoredSearchOperators(query)
}
