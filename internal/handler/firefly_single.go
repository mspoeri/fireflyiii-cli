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

const (
	mebibyte = 1 << 20
	// maxJSONInput limits a JSON document and a line of a batch.
	maxJSONInput = 10 * mebibyte
	// maxJSONResult limits a JSON answer, which is held in memory.
	maxJSONResult = 64 * mebibyte
)

// single runs the operation once, or once per JSON input. Nothing is sent before every request has passed its check.
func (r *fireflyRun) single(ctx context.Context) error {
	switch r.spec.Body {
	case cli.BodyJSON:
		return r.singleJSON(ctx)
	case cli.BodyBinary:
		return r.singleBinary(ctx)
	default:
		if err := r.svc.Validate(r.request(nil)); err != nil {
			return requestError(r.spec, "", err)
		}

		return r.send(ctx, nil)
	}
}

func (r *fireflyRun) request(body io.Reader) port.FireflyRequest {
	return port.FireflyRequest{OperationID: r.spec.OperationID, Args: r.inv.Args, Query: r.inv.Query, Body: body}
}

func (r *fireflyRun) singleJSON(ctx context.Context) error {
	type document struct {
		input string
		data  []byte
	}
	var documents []document
	err := cli.ForEachInput(r.streams, r.inv.Inputs, func(name string, in io.Reader) error {
		data, err := io.ReadAll(in)
		documents = append(documents, document{input: name, data: data})
		if err != nil {
			return fmt.Errorf("read input: %w", err)
		}

		return nil
	}, cli.WithMaxBytes(maxJSONInput))
	if err != nil {
		return err
	}

	for _, doc := range documents {
		if err := checkJSONText(doc.data); err != nil {
			return requestError(r.spec, doc.input, err)
		}
		if err := checkJSONValue(doc.data); err != nil {
			return requestError(r.spec, doc.input, err)
		}
		if err := r.svc.Validate(r.request(bytes.NewReader(doc.data))); err != nil {
			return requestError(r.spec, doc.input, err)
		}
	}
	for _, doc := range documents {
		if err := r.send(ctx, doc.data); err != nil {
			return err
		}
	}

	return nil
}

// singleBinary checks the values and then streams the one input. The first bytes are read before the request starts, so
// that an input that cannot be read, such as a directory, sends nothing. A dry run does not open the input.
func (r *fireflyRun) singleBinary(ctx context.Context) error {
	if err := r.svc.Validate(r.request(nil)); err != nil {
		return requestError(r.spec, "", err)
	}
	if r.inv.DryRun {
		return r.plan(nil)
	}
	var callErr error
	err := cli.ForEachInput(r.streams, r.inv.Inputs, func(_ string, in io.Reader) error {
		data := bufio.NewReader(in)
		if _, err := data.Peek(1); err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("read input: %w", err)
		}
		callErr = r.call(ctx, data) // not an error of the input

		return nil
	})

	return errors.Join(callErr, err)
}

// send sends one checked request with the given JSON body, nil without one, or only prints it in a dry run.
func (r *fireflyRun) send(ctx context.Context, body []byte) error {
	switch {
	case r.inv.DryRun:
		return r.plan(body)
	case body == nil:
		return r.call(ctx, nil)
	default:
		return r.call(ctx, bytes.NewReader(body))
	}
}

// call sends one request and writes its result to standard output.
func (r *fireflyRun) call(ctx context.Context, body io.Reader) error {
	call := r.svc.Call
	if r.inv.All {
		call = r.svc.CallAll
	}
	result, err := call(ctx, r.request(body))
	if err != nil {
		return callError(r.spec, err)
	}
	err = r.write(ctx, result)
	if closeErr := result.Body.Close(); closeErr != nil && err == nil {
		return fmt.Errorf("close response: %w", closeErr)
	}

	return err
}

func (r *fireflyRun) write(ctx context.Context, result port.FireflyResult) error {
	switch result.Kind {
	case port.ResultJSON:
		return r.writeJSON(ctx, result.Body)
	case port.ResultBinary:
		if _, err := io.Copy(r.streams.Out, result.Body); err != nil {
			return outputError(err)
		}

		return nil
	default:
		return nil
	}
}

// writeJSON writes the document as received, but only if it is whole and valid, and with a newline at its end.
func (r *fireflyRun) writeJSON(ctx context.Context, body io.Reader) error {
	data, err := io.ReadAll(io.LimitReader(body, maxJSONResult+1))
	switch {
	case err != nil:
		return outputError(err)
	case len(data) > maxJSONResult:
		return fmt.Errorf("%w: JSON body over 64 MiB, not shown%s", errResponseTooLarge, appliedNote(r.spec))
	case !json.Valid(data):
		return fmt.Errorf("%w%s", errInvalidJSON, appliedNote(r.spec))
	}
	if !bytes.HasSuffix(data, []byte("\n")) {
		data = append(data, '\n')
	}
	if _, err := r.streams.Out.Write(data); err != nil {
		return outputError(err)
	}
	r.warnCutOff(ctx, data)

	return nil
}

// warnCutOff logs a warning if the printed answer is one page of a longer list and the command line does not show that
// this is intended.
func (r *fireflyRun) warnCutOff(ctx context.Context, answer []byte) {
	_, limited := r.inv.Query["limit"]
	_, paged := r.inv.Query["page"]
	if !r.spec.Paged || r.inv.All || limited || paged || !r.logger.Enabled(ctx, slog.LevelWarn) {
		return
	}
	if extent := r.svc.ExtentOf(answer); extent.Cut {
		r.logger.WarnContext(ctx, "list is cut off", slog.Int("shown", extent.Shown), slog.Int("total", extent.Total),
			slog.String("hint", "use --all for the whole list"))
	}
}

// outputError tells a broken answer, which describes itself, from a failed write.
func outputError(err error) error {
	if errors.Is(err, port.ErrTransport) {
		return err
	}

	return fmt.Errorf("write output: %w", err)
}
