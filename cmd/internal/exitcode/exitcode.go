// Package exitcode maps the errors of a program to its process exit code. Only the mains call it.
package exitcode

import (
	"errors"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

// Of maps an error to a process exit code: 0 for nil, 2 for usage errors (see package errors), 1 otherwise.
func Of(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, apperror.ErrUsage):
		return 2
	default:
		return 1
	}
}
