package handler

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// maxBinaryResult limits a binary answer in a batch, where it becomes a JSON string.
const maxBinaryResult = 10 * mebibyte

// batchLine is the output for one input line.
type batchLine struct {
	Input  string `json:"input"`
	Line   int    `json:"line"`
	Result string `json:"result"`
	Kind   string `json:"kind"`
	// Body is a [json.RawMessage] or, for bytes, a string; nil leaves it out.
	Body   any                 `json:"body,omitempty"`
	Error  string              `json:"error,omitempty"`
	Fields map[string][]string `json:"fields,omitempty"`
}

// batch sends one request per input line, one after another, and writes one line per request. A failed line does not
// stop the others; it makes the run fail at the end. An interruption fails the run even if every line so far is ok.
func (r *fireflyRun) batch(ctx context.Context) error {
	out := json.NewEncoder(r.streams.Out)
	out.SetEscapeHTML(false)
	var failed bool
	var stop error // an error that is not one of the input
	err := cli.ForEachInput(r.streams, r.inv.Inputs, func(name string, in io.Reader) error {
		return forEachLine(in, func(number int, line []byte, lineErr error) error {
			if ctx.Err() != nil {
				stop = errBatchInterrupted

				return stop
			}
			var result batchLine
			if lineErr != nil {
				result = batchError(lineErr)
			} else {
				result = r.batchCall(ctx, line)
			}
			result.Input, result.Line = name, number
			failed = failed || result.Error != ""
			if err := out.Encode(result); err != nil {
				stop = outputError(err)

				return stop
			}

			return nil
		})
	})
	switch {
	case stop != nil:
		return stop
	case err != nil:
		return err
	case ctx.Err() != nil:
		// The interruption may have ended the program that writes the input, too: its end does not show that it was
		// complete.
		return errBatchInterrupted
	case failed:
		return errBatchFailed
	default:
		return nil
	}
}

// batchCall checks the request of one line and sends it, unless this is a dry run.
func (r *fireflyRun) batchCall(ctx context.Context, line []byte) batchLine {
	// The whole line is checked before it is decoded, because that would replace what is not readable.
	if err := checkJSONText(line); err != nil {
		return batchError(err)
	}
	req, err := parseEnvelope(r.spec, line)
	if err == nil && r.spec.Body == cli.BodyJSON {
		err = checkJSONValue(req.body)
	}
	if err != nil {
		return batchError(err)
	}
	if err = r.svc.Validate(req.build()); err != nil {
		return batchError(err)
	}
	if r.inv.DryRun {
		return batchLine{Result: resultPlanned, Kind: "dry-run"}
	}
	result, err := r.svc.Call(ctx, req.build())
	if err != nil {
		return batchError(err)
	}
	defer func() {
		if err := result.Body.Close(); err != nil {
			r.logger.DebugContext(ctx, "close response", slog.Any("error", err))
		}
	}()

	return batchResult(result)
}

// batchResult reads an answer into a line. An answer that cannot be shown leaves the result ok, because the request
// was applied, and carries an error.
func batchResult(result port.FireflyResult) batchLine {
	switch result.Kind {
	case port.ResultJSON:
		return bodyLine("json", result.Body, maxJSONResult, func(data []byte) (any, error) {
			if !json.Valid(data) {
				return nil, errInvalidJSON
			}

			return json.RawMessage(data), nil
		})
	case port.ResultBinary:
		return bodyLine("binary", result.Body, maxBinaryResult, func(data []byte) (any, error) {
			return string(data), nil
		})
	default:
		return batchLine{Result: "ok", Kind: "empty", Body: json.RawMessage("null")}
	}
}

// bodyLine reads an answer of at most limit bytes and shows it as encode returns it.
func bodyLine(
	kind string, body io.Reader, limit int64, encode func([]byte) (any, error),
) batchLine {
	line := batchLine{Result: "ok", Kind: kind, Body: json.RawMessage("null")}
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return batchError(err)
	}
	if int64(len(data)) > limit {
		line.Error = fmt.Sprintf("response body larger than %d MiB, not shown", limit/mebibyte)

		return line
	}
	shown, err := encode(data)
	if err != nil {
		line.Error = err.Error()

		return line
	}
	line.Body = shown

	return line
}

// forEachLine calls fn for every line that is not blank, with its number. A line over the limit is skipped to its end
// and passed as an error.
func forEachLine(in io.Reader, fn func(number int, line []byte, lineErr error) error) error {
	reader := bufio.NewReader(in)
	for number, last := 1, false; !last; number++ {
		line, tooLong, err := readLine(reader)
		last = errors.Is(err, io.EOF)
		if err != nil && !last {
			return err
		}
		var lineErr error
		if tooLong {
			lineErr = &port.InvalidRequestError{Reason: "line longer than 10 MiB"}
		}
		if tooLong || len(bytes.TrimSpace(line)) > 0 {
			if err := fn(number, line, lineErr); err != nil {
				return err
			}
		}
	}

	return nil
}

// readLine returns the next line and whether it is over the limit, which leaves it incomplete. The error is that of
// the reader, [io.EOF] after the last line.
func readLine(reader *bufio.Reader) ([]byte, bool, error) {
	var line []byte
	tooLong := false
	for {
		part, err := reader.ReadSlice('\n')
		tooLong = tooLong || len(line)+len(bytes.TrimRight(part, "\r\n")) > maxJSONInput
		if !tooLong {
			line = append(line, part...)
		}
		switch {
		case err == nil:
			return line, tooLong, nil
		case !errors.Is(err, bufio.ErrBufferFull):
			return line, tooLong, fmt.Errorf("read line: %w", err)
		default: // the line goes on
		}
	}
}
