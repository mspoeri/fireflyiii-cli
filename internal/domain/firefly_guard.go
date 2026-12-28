package domain

import (
	"context"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// NewFirefly returns the service on top of api.
func NewFirefly(api port.FireflyAPI, opts FireflyOptions) *Firefly {
	return &Firefly{api: newGuardedAPI(api, opts.ReadOnly)}
}

// guardedAPI is the port behind the read-only mode. The service reaches the port only through it, so that no caller can
// forget to ask. It has a method of its own for every method of the port that can change something; the others pass.
type guardedAPI struct {
	port.FireflyAPI

	readOnly bool
	// reading holds the IDs of the operations that change nothing. It is filled only for readOnly.
	reading map[string]bool
}

func newGuardedAPI(api port.FireflyAPI, readOnly bool) *guardedAPI {
	g := &guardedAPI{FireflyAPI: api, readOnly: readOnly, reading: map[string]bool{}}
	if !readOnly {
		return g
	}
	operations := api.Operations()
	for i := range operations {
		if !operations[i].Changes {
			g.reading[operations[i].ID] = true
		}
	}

	return g
}

// Call is [port.OperationAPI.Call], unless allow forbids the operation.
func (g *guardedAPI) Call(ctx context.Context, req port.FireflyRequest) (port.FireflyResult, error) {
	if err := g.allow(req.OperationID); err != nil {
		return port.FireflyResult{}, err
	}

	return g.FireflyAPI.Call(ctx, req)
}

// CallAll is [port.ListAPI.CallAll], unless allow forbids the operation.
func (g *guardedAPI) CallAll(ctx context.Context, req port.FireflyRequest) (port.FireflyResult, error) {
	if err := g.allow(req.OperationID); err != nil {
		return port.FireflyResult{}, err
	}

	return g.FireflyAPI.CallAll(ctx, req)
}

// StoreLink is [port.LinkAPI.StoreLink], unless allow forbids the operation.
func (g *guardedAPI) StoreLink(ctx context.Context, link port.Link) (string, error) {
	if err := g.allow(port.OperationStoreTransactionLink); err != nil {
		return "", err
	}

	return g.FireflyAPI.StoreLink(ctx, link)
}

// UpdateTransaction is [port.EditAPI.UpdateTransaction], unless allow forbids the operation.
func (g *guardedAPI) UpdateTransaction(
	ctx context.Context, before *port.Transaction, changes []port.SplitChange,
) (port.Transaction, error) {
	if err := g.allow(port.OperationUpdateTransaction); err != nil {
		return port.Transaction{}, err
	}

	return g.FireflyAPI.UpdateTransaction(ctx, before, changes)
}

// allow returns [ErrReadOnly] if the read-only mode forbids the operation. An operation that is not known to change
// nothing counts as one that does.
func (g *guardedAPI) allow(operationID string) error {
	if g.readOnly && !g.reading[operationID] {
		return ErrReadOnly
	}

	return nil
}
