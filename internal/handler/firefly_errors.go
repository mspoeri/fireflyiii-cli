package handler

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

var (
	errBatchFailed      = errors.New("batch failed: at least one line is not ok, see the output")
	errBatchInterrupted = errors.New("batch interrupted: the remaining input was not read")
	errResponseTooLarge = errors.New("response too large")
	errInvalidJSON      = errors.New("response body is not valid JSON, not shown")
)

// unexpectedFormat describes an answer that probably comes from another server than Firefly III.
const unexpectedFormat = "the server answered in a format this command does not return (for example a web page); " +
	"check FIREFLY_URL"

// settingsError adds the exit class to an error of the settings check.
func settingsError(err error) error {
	if errors.Is(err, port.ErrNotConfigured) {
		return fmt.Errorf("%w: %w", apperror.ErrConfig, err)
	}

	return err
}

// requestError describes a failed check of a single run in terms of the command line: the flag or argument with the
// invalid value, or the input with the invalid body.
func requestError(spec *cli.OperationSpec, input string, err error) error {
	invalid, ok := errors.AsType[*port.InvalidRequestError](err)
	if !ok {
		return err
	}
	command := spec.Group + " " + spec.Verb
	switch {
	case invalid.Arg != "":
		return fmt.Errorf("%w: %s: <%s>: %s", apperror.ErrUsage, command, invalid.Arg, invalid.Reason)
	case invalid.Param != "":
		return fmt.Errorf("%w: %s: --%s: %s", apperror.ErrUsage, command, flagName(invalid.Param), invalid.Reason)
	case input != "":
		return fmt.Errorf("%w: %s: %w", apperror.ErrUsage, input, err)
	default:
		return fmt.Errorf("%w: %s: %w", apperror.ErrUsage, command, err)
	}
}

// callError describes a failed call of a single run. A rejection gets one line per field message.
func callError(err error) error {
	answer, ok := errors.AsType[*port.ResponseError](err)
	if !ok {
		return err
	}

	var details strings.Builder
	switch {
	case answer.Unauthenticated:
		details.WriteString("; check FIREFLY_TOKEN")
	case errors.Is(err, port.ErrRedirected):
		details.WriteString("; check FIREFLY_URL (for example http against https)")
	case answer.UnexpectedFormat:
		details.WriteString(": " + unexpectedFormat)
	default:
		for _, field := range slices.Sorted(maps.Keys(answer.Fields)) {
			for _, message := range answer.Fields[field] {
				details.WriteString("\n  " + field + ": " + message)
			}
		}
	}

	return fmt.Errorf("firefly api: %w%s", err, details.String())
}

// batchError describes a failed line of a batch. The kinds are part of the output format.
func batchError(err error) batchLine {
	if invalid, ok := errors.AsType[*port.InvalidRequestError](err); ok {
		return batchLine{Result: "invalid", Kind: "invalid-request", Error: invalid.Detail()}
	}
	if transport, ok := errors.AsType[*port.TransportError](err); ok {
		return batchLine{Result: "unknown", Kind: "transport", Error: transport.Cause.Error()}
	}
	line := batchLine{Result: "failed", Kind: "unexpected", Error: err.Error()}
	if answer, ok := errors.AsType[*port.ResponseError](err); ok {
		line.Kind, line.Fields = answerKind(answer), answer.Fields
		switch {
		case answer.UnexpectedFormat:
			line.Error = unexpectedFormat
		case answer.Message != "":
			line.Error = answer.Message
		default: // the kind is all there is
		}
	}

	return line
}

func answerKind(err error) string {
	kinds := []struct {
		err  error
		word string
	}{
		{port.ErrUnauthorized, "unauthorized"},
		{port.ErrForbidden, "forbidden"},
		{port.ErrNotFound, "not-found"},
		{port.ErrRejected, "rejected"},
		{port.ErrRedirected, "redirected"},
		{port.ErrServer, "server"},
	}
	for _, kind := range kinds {
		if errors.Is(err, kind.err) {
			return kind.word
		}
	}

	return "unexpected"
}
