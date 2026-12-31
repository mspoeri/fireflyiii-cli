package domain

import (
	"errors"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// ErrReadOnly marks an operation that is refused because of [FireflyOptions.ReadOnly]. Nothing was sent.
var ErrReadOnly = errors.New("not allowed in read-only mode")

// LossError refuses an update that leaves out something that Firefly III can delete for that reason. The update was not
// sent.
type LossError struct {
	Loss port.Loss
}

// Error says what the update leaves out. How to avoid that is left to the caller.
func (e *LossError) Error() string {
	what := string(e.Loss.Kind)
	if len(e.Loss.IDs) > 0 {
		what += " " + strings.Join(e.Loss.IDs, ", ")
	}

	return "the update leaves out the " + what + ", which Firefly III can delete"
}
