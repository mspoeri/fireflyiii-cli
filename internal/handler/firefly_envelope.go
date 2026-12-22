package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

var errNotScalar = errors.New("no string, number or boolean")

// batchRequest is the request of one line. Its body is read twice: by the check and by the call.
type batchRequest struct {
	operationID string
	args        []string
	query       map[string][]string
	body        json.RawMessage // nil without a body
}

func (r *batchRequest) build() port.FireflyRequest {
	req := port.FireflyRequest{OperationID: r.operationID, Args: r.args, Query: r.query}
	if r.body != nil {
		req.Body = bytes.NewReader(r.body)
	}

	return req
}

// parseEnvelope reads {"path": {...}, "query": {...}, "body": ...}; every key is optional. The errors are
// [*port.InvalidRequestError] values.
func parseEnvelope(spec *cli.OperationSpec, line []byte) (*batchRequest, error) {
	keys, err := decodeObject[json.RawMessage](line)
	if err != nil {
		return nil, err
	}
	req := &batchRequest{operationID: spec.OperationID, query: map[string][]string{}}
	path := map[string][]string{}
	var unknown []string
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		switch key {
		case "path":
			err = decodeValues(keys[key], "path", path)
		case "query":
			err = decodeValues(keys[key], "query", req.query)
		case "body":
			req.body = keys[key]
		default:
			unknown = append(unknown, key)
		}
		if err != nil {
			return nil, err
		}
	}
	if len(unknown) > 0 {
		return nil, unknownNames("envelope key", unknown)
	}
	req.args, err = pathArgs(spec.Args, path)
	if err != nil {
		return nil, err
	}

	return req, nil
}

// decodeObject decodes exactly one JSON object and keeps the text of its numbers.
func decodeObject[T any](data []byte) (map[string]T, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var object map[string]T
	if err := dec.Decode(&object); err != nil {
		if typeErr, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
			return nil, &port.InvalidRequestError{Reason: "expected object, got " + typeErr.Value}
		}

		return nil, &port.InvalidRequestError{Reason: "invalid JSON: " + err.Error()}
	}
	if object == nil {
		return nil, &port.InvalidRequestError{Reason: "expected object, got null"}
	}
	if err := dec.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return nil, &port.InvalidRequestError{Reason: "more than one JSON value"}
	}

	return object, nil
}

// decodeValues adds the values of a JSON object to values, as text. An array gives several values.
func decodeValues(data json.RawMessage, part string, values map[string][]string) error {
	object, err := decodeObject[any](data)
	if err != nil {
		if invalid, ok := errors.AsType[*port.InvalidRequestError](err); ok {
			return &port.InvalidRequestError{Reason: part + ": " + invalid.Reason}
		}

		return err
	}
	for _, name := range slices.Sorted(maps.Keys(object)) {
		items, isList := object[name].([]any)
		if !isList {
			items = []any{object[name]}
		}
		values[name] = make([]string, 0, len(items))
		for _, item := range items {
			text, err := scalarText(item)
			if err != nil || isList && part == "path" {
				return &port.InvalidRequestError{
					Reason: part + " " + name + ": expected string, number or boolean",
				}
			}
			values[name] = append(values[name], text)
		}
	}

	return nil
}

func scalarText(value any) (string, error) {
	switch v := value.(type) {
	case string:
		return v, nil
	case json.Number:
		return v.String(), nil
	case bool:
		return strconv.FormatBool(v), nil
	default:
		return "", fmt.Errorf("%w: %T", errNotScalar, value)
	}
}

// pathArgs puts the path values in the order of the arguments.
func pathArgs(specs []cli.ArgSpec, path map[string][]string) ([]string, error) {
	var args, missing []string
	for _, spec := range specs {
		value, ok := path[spec.Name]
		if !ok || len(value) == 0 {
			missing = append(missing, spec.Name)

			continue
		}
		args = append(args, value[0])
		delete(path, spec.Name)
	}
	if len(path) > 0 {
		return nil, unknownNames("path parameter", slices.Sorted(maps.Keys(path)))
	}
	if len(missing) > 0 {
		return nil, &port.InvalidRequestError{Reason: "missing " + nameList("path parameter", missing)}
	}

	return args, nil
}

func unknownNames(noun string, names []string) error {
	return &port.InvalidRequestError{Reason: "unknown " + nameList(noun, names)}
}

func nameList(noun string, names []string) string {
	if len(names) > 1 {
		noun += "s"
	}

	return noun + " " + strings.Join(names, ", ")
}
