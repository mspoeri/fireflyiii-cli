package handler

import (
	"encoding/json"
	"io"

	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

// resultPlanned is the result of a request that a dry run has checked and not sent.
const resultPlanned = "planned"

// plannedRequest is the output of a dry run for one request.
type plannedRequest struct {
	Command string            `json:"command"`
	Result  string            `json:"result"`
	Path    map[string]string `json:"path"`
	// Query holds a string per flag, and a list of strings for a flag that can be repeated.
	Query map[string]any `json:"query"`
	// Body is nil, which leaves it out, for an operation without a body and for an upload.
	Body json.RawMessage `json:"body,omitempty"`
}

// plan writes the request with the given JSON body instead of sending it. The request must have passed its check.
func (r *fireflyRun) plan(body []byte) error {
	request := plannedRequest{
		Command: r.spec.Group + " " + r.spec.Verb, Result: resultPlanned,
		Path: map[string]string{}, Query: map[string]any{}, Body: body,
	}
	for i, arg := range r.spec.Args {
		request.Path[arg.Name] = r.inv.Args[i]
		if arg.Mask != "" {
			request.Path[arg.Name] = arg.Mask
		}
	}
	for _, param := range r.spec.Params {
		values, given := r.inv.Query[param.Name]
		switch {
		case !given:
		case param.Kind == cli.ParamList:
			request.Query[param.Name] = values
		default:
			request.Query[param.Name] = values[0]
		}
	}

	return r.writeLine(request)
}

// writeLine writes value as one line of JSON to standard output.
func (r *fireflyRun) writeLine(value any) error { return writeLine(r.streams.Out, value) }

func writeLine(w io.Writer, value any) error {
	out := json.NewEncoder(w)
	out.SetEscapeHTML(false)
	if err := out.Encode(value); err != nil {
		return outputError(err)
	}

	return nil
}
