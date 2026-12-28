package firefly

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// The members of an entry that several kinds of entries have.
const (
	keyID   = "id"
	keyName = "name"
)

// list returns the entries of all pages of a list. Each one has its ID and the attributes, which must be texts.
func (a *API) list(
	ctx context.Context, req port.FireflyRequest, attributes ...string,
) ([]map[string]string, error) {
	entries, err := a.entries(ctx, req)
	if err != nil {
		return nil, err
	}
	list := make([]map[string]string, 0, len(entries))
	for _, raw := range entries {
		entry, _ := parseObject(raw)
		id, complete := entry.text(keyID)
		values := map[string]string{keyID: id}
		fields, _ := entry.object(keyAttributes)
		for _, name := range attributes {
			value, ok := fields.text(name)
			values[name], complete = value, complete && ok
		}
		// An ID that the next request refuses would look like a mistake in the command line.
		if !complete || invalidPathID(id) != "" {
			return nil, fmt.Errorf("%w: incomplete entry", port.ErrAnswer)
		}
		list = append(list, values)
	}

	return list, nil
}

// entries returns the entries of all pages of a list as received.
func (a *API) entries(ctx context.Context, req port.FireflyRequest) ([]json.RawMessage, error) {
	result, err := a.CallAll(ctx, req)
	if err != nil {
		return nil, err
	}
	answer, err := readAnswer(result)
	if err != nil {
		return nil, err
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(answer.get(keyData), &entries); err != nil {
		return nil, fmt.Errorf("%w: %w", port.ErrAnswer, err)
	}

	return entries, nil
}

// readAnswer reads a JSON object of at most [maxListBytes] and closes the answer. Its error matches [port.ErrAnswer].
func readAnswer(result port.FireflyResult) (object, error) {
	data, err := io.ReadAll(io.LimitReader(result.Body, maxListBytes))
	if closeErr := result.Body.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", port.ErrAnswer, err)
	}
	answer, ok := parseObject(data)
	if !ok || !json.Valid(data) {
		return nil, fmt.Errorf("%w: no JSON object", port.ErrAnswer)
	}

	return answer, nil
}
