package firefly

import (
	"context"
	"errors"
	"fmt"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// The operations that read an entry before a request that concerns it.
const (
	getRecurrence = "getRecurrence"
	getTag        = "getTag"
	getUser       = "getUser"
)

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
