package domain

import "errors"

// ErrReadOnly marks an operation that is refused because of [FireflyOptions.ReadOnly]. Nothing was sent.
var ErrReadOnly = errors.New("not allowed in read-only mode")
