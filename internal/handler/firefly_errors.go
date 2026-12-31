package handler

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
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

// appliedNote returns the end of the message about an answer that cannot be shown: a change was made nevertheless.
func appliedNote(spec *cli.OperationSpec) string {
	if !spec.Changes {
		return ""
	}

	return " (the request was applied)"
}

// settingsError adds the exit class to an error of the settings check, and how to set the setting.
func settingsError(err error) error {
	if errors.Is(err, port.ErrNotConfigured) {
		return fmt.Errorf("%w: %w%s", apperror.ErrConfig, err, settingHint(err))
	}

	return err
}

// readOnlyError describes a change that [domain.ErrReadOnly] refuses in terms of the command line.
func readOnlyError(spec *cli.OperationSpec) error {
	return fmt.Errorf("%w: %s %s: not allowed with --read-only, because it changes data, see 'ff3 help'",
		apperror.ErrUsage, spec.Group, spec.Verb)
}

// settingHint returns what follows the message about an unusable setting, or nothing if the message says enough.
func settingHint(err error) string {
	hints := []struct {
		err  error
		hint string
	}{
		{port.ErrTokenEmpty, "; run 'ff3 init', or set FIREFLY_TOKEN or --token"},
		{port.ErrURLEmpty, "; run 'ff3 init', or set FIREFLY_URL or --url"},
		{port.ErrURLInvalid, "; set FIREFLY_URL or --url"},
		{port.ErrURLQuery, "; set FIREFLY_URL or --url without it"},
		{port.ErrTimeoutNegative, "; set FIREFLY_TIMEOUT or --timeout (0 for no limit)"},
	}
	for _, h := range hints {
		if errors.Is(err, h.err) {
			return h.hint
		}
	}

	return ""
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
		// The value can be a flag with a token, if its own value has been forgotten.
		reason := strings.Replace(invalid.Reason, strconv.Quote(invalid.Value), strconv.Quote(cli.ShownArg(invalid.Value)), 1)

		return fmt.Errorf("%w: %s: --%s: %s", apperror.ErrUsage, command, flagName(invalid.Param), reason)
	case input != "":
		return fmt.Errorf("%w: %s: %w", apperror.ErrUsage, input, err)
	default:
		return fmt.Errorf("%w: %s: %w", apperror.ErrUsage, command, err)
	}
}

// callError describes a failed call of a single run. The hints at --all and --limit and at single pages are only for an
// operation with pages: a tool reads whole lists without these flags.
func callError(spec *cli.OperationSpec, err error) error {
	if errors.Is(err, port.ErrListChanged) {
		return fmt.Errorf("%w, repeat the call", err)
	}
	if spec.Paged && errors.Is(err, port.ErrPageIgnored) {
		return fmt.Errorf("%w: leave out --all and use a larger --limit", err)
	}
	if spec.Paged && errors.Is(err, port.ErrListTooLarge) {
		return fmt.Errorf("%w, read it page by page", err)
	}
	// Requests were sent to find this out, so it is not a usage error.
	if reason := refusal(err); reason != "" && !spec.Tool {
		return fmt.Errorf("%w: %s %s: %s", port.ErrInvalidRequest, spec.Group, spec.Verb, reason)
	}
	answer, ok := errors.AsType[*port.ResponseError](err)
	if !ok {
		return err
	}

	return fmt.Errorf("firefly api: %w%s%s", err, answerMessage(answer), answerDetails(spec, answer))
}

// refusal returns the reason to refuse a request after a lookup, with the place in the command line. It is empty for
// any other error.
func refusal(err error) string {
	if loss, ok := errors.AsType[*domain.LossError](err); ok {
		return lossDetail(loss)
	}
	invalid, ok := errors.AsType[*port.InvalidRequestError](err)
	switch {
	case !ok:
		return ""
	case invalid.Arg != "":
		return "<" + invalid.Arg + ">: " + invalid.Reason
	case invalid.Param != "":
		return "--" + flagName(invalid.Param) + ": " + invalid.Reason
	default:
		return invalid.Reason
	}
}

// lossDetail says what an update leaves out and how to change the body.
func lossDetail(loss *domain.LossError) string {
	hints := map[port.LossKind]string{
		port.LossSplit: "send every split with its transaction_journal_id, or delete one with " +
			"'ff3 transaction-journals delete <id>'",
		port.LossRecurring: "send every transaction with its id, or, to delete some, " +
			"nothing but the id of each of the others",
		port.LossRole:     "no update can give it back, so send the role that the user has",
		port.LossLocation: "send latitude, longitude and zoom_level, or null in them to delete it",
	}

	return loss.Error() + "; " + hints[loss.Loss.Kind]
}

// answerMessage returns the text of the API as it follows the kind of a failure, or nothing if the answer has none.
func answerMessage(answer *port.ResponseError) string {
	if answer.Message == "" {
		return ""
	}

	return ": " + answer.Message
}

// answerDetails returns what follows the message of a failure: a hint, or one line per field message.
func answerDetails(spec *cli.OperationSpec, answer *port.ResponseError) string {
	switch {
	case answer.Unauthenticated:
		return tokenHint(spec)
	case errors.Is(answer, port.ErrRedirected):
		return "; check FIREFLY_URL (for example http against https)"
	case answer.UnexpectedFormat:
		return ": " + unexpectedFormat
	case len(answer.Fields) > 0:
		return fieldLines(answer.Fields)
	case spec.Body == cli.BodyBinary && errors.Is(answer, port.ErrRejected) && answer.Message == "":
		// Firefly III writes the reason for refusing an upload only to its own log.
		return "; the server gives no reason, for example an empty file or a file type it does not accept"
	default:
		return ""
	}
}

// tokenHint names the token and, if the command has one, its first argument. It does not name the source of the token,
// which can be a variable, a flag, the config file or the keychain. Two arguments are known to give the same
// answer as a wrong token: the ID of a webhook that does not exist, and a wrong cron token. Only the first argument
// does so; an unknown ID in a later one gives a 404. A tool sends other requests, for which this is not known.
func tokenHint(spec *cli.OperationSpec) string {
	const hint = "; check the access token"
	if len(spec.Args) == 0 || spec.Tool {
		return hint
	}

	return hint + ", or <" + spec.Args[0].Name + "> if the access token is right"
}

func fieldLines(fields map[string][]string) string {
	var lines strings.Builder
	for _, field := range slices.Sorted(maps.Keys(fields)) {
		for _, message := range fields[field] {
			lines.WriteString("\n  " + field + ": " + message)
		}
	}

	return lines.String()
}

// resultFailed is the result of a request that was not successful.
const resultFailed = "failed"

// batchError describes a failed line of a batch. If a lookup has failed, the request was not sent, so its result is
// known.
func batchError(err error) batchLine {
	line := errorLine(err)
	if !errors.Is(err, port.ErrNotSent) {
		return line
	}
	line.Result = resultFailed
	line.Error = port.ErrNotSent.Error() + ": " + strings.TrimPrefix(line.Error, port.ErrNotSent.Error()+": ")

	return line
}

// errorLine describes an error of a call. The kinds are part of the output format.
func errorLine(err error) batchLine {
	if loss, ok := errors.AsType[*domain.LossError](err); ok {
		return batchLine{Result: "invalid", Kind: "invalid-request", Error: lossDetail(loss)}
	}
	invalid, refused := errors.AsType[*port.InvalidRequestError](err)
	if refused && !errors.Is(err, port.ErrNotFound) {
		return batchLine{Result: "invalid", Kind: "invalid-request", Error: invalidDetail(invalid)}
	}
	if transport, ok := errors.AsType[*port.TransportError](err); ok {
		return batchLine{Result: "unknown", Kind: "transport", Error: transport.Cause.Error()}
	}
	line := batchLine{Result: resultFailed, Kind: "unexpected", Error: err.Error()}
	if refused {
		line.Kind, line.Error = answerKind(err), invalidDetail(invalid)
	}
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

// invalidDetail returns the reason with the key and the name of the value in the input line, for example "query type:
// invalid value ...".
func invalidDetail(invalid *port.InvalidRequestError) string {
	switch {
	case invalid.Arg != "":
		return "path " + invalid.Arg + ": " + invalid.Reason
	case invalid.Param != "":
		return "query " + invalid.Param + ": " + invalid.Reason
	default:
		return invalid.Reason
	}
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
