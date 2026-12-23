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
	keys, err := envelopeKeys(line)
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
		return nil, badNames("unknown envelope key", unknown)
	}
	req.args, err = pathArgs(spec.Args, path)
	if err != nil {
		return nil, err
	}

	return req, nil
}

// envelopeKeys returns the values of the envelope, which may have each key once.
func envelopeKeys(line []byte) (map[string]json.RawMessage, error) {
	keys, err := decodeObject[json.RawMessage](line)
	if err != nil {
		return nil, err
	}
	if twice := duplicateKeys(line); len(twice) > 0 {
		return nil, badNames("duplicate envelope key", twice)
	}

	return keys, nil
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

// duplicateKeys returns the keys that a valid JSON object has more than once, sorted. A map keeps the last value only,
// which would silently change the request.
func duplicateKeys(object []byte) []string {
	dec := json.NewDecoder(bytes.NewReader(object))
	if _, err := dec.Token(); err != nil {
		return nil // not reachable: object is a valid object
	}
	count := map[string]int{}
	for dec.More() {
		token, err := dec.Token()
		key, ok := token.(string)
		var value json.RawMessage
		if err != nil || !ok || dec.Decode(&value) != nil {
			return nil // not reachable: object is a valid object
		}
		count[key]++
	}
	maps.DeleteFunc(count, func(_ string, n int) bool { return n == 1 })

	return slices.Sorted(maps.Keys(count))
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
	if twice := duplicateKeys(data); len(twice) > 0 {
		return badNames("duplicate "+part+" parameter", twice)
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
		return nil, badNames("unknown path parameter", slices.Sorted(maps.Keys(path)))
	}
	if len(missing) > 0 {
		return nil, badNames("missing path parameter", missing)
	}

	return args, nil
}

// badNames returns an error of the finding, with an s for several names, and the names.
func badNames(finding string, names []string) error {
	if len(names) > 1 {
		finding += "s"
	}

	return &port.InvalidRequestError{Reason: finding + " " + strings.Join(names, ", ")}
}
