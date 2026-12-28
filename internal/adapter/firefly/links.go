package firefly

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// The attributes of a link in requests and answers.
const (
	keyLinkType = "link_type_id"
	keyInward   = "inward_id"
	keyOutward  = "outward_id"
)

// Splits returns all splits of a transaction, at least one. It asks only for what a link needs, so an answer may lack
// what [API.Transaction] insists on.
func (a *API) Splits(ctx context.Context, transactionID string) ([]port.Split, error) {
	result, err := a.Call(ctx, port.FireflyRequest{
		OperationID: port.OperationGetTransaction, Args: []string{transactionID},
	})
	if err != nil {
		return nil, err
	}
	answer, err := readAnswer(result)
	if err != nil {
		return nil, err
	}
	var splits []port.Split
	for _, raw := range splitsOf(answer.get(keyData)) {
		split, _ := parseObject(raw)
		journal, hasJournal := split.text(keyJournal)
		description, hasDescription := split.text(keyDescription)
		if !hasJournal || !hasDescription || invalidPathID(journal) != "" {
			return nil, fmt.Errorf("%w: incomplete split", port.ErrAnswer)
		}
		splits = append(splits, port.Split{JournalID: journal, Description: description})
	}
	if len(splits) == 0 {
		return nil, fmt.Errorf("%w: no split", port.ErrAnswer)
	}

	return splits, nil
}

// LinkTypes returns all link types. The inward side of a link is the subject of the outward text, so the names of the
// API do not cross the port.
func (a *API) LinkTypes(ctx context.Context) ([]port.LinkType, error) {
	entries, err := a.list(ctx, port.FireflyRequest{OperationID: "listLinkType"}, keyName, "inward", "outward")
	if err != nil {
		return nil, err
	}
	types := make([]port.LinkType, 0, len(entries))
	for _, values := range entries {
		types = append(types, port.LinkType{
			ID: values[keyID], Name: values[keyName], Forward: values["outward"], Backward: values["inward"],
		})
	}

	return types, nil
}

// Links returns all links of a split, in both directions. A link with an invalid ID is an error: if it was skipped, the
// two splits would look as if they had no link.
func (a *API) Links(ctx context.Context, journalID string) ([]port.Link, error) {
	req := port.FireflyRequest{OperationID: "listLinksByJournal", Args: []string{journalID}}
	entries, err := a.list(ctx, req, keyLinkType, keyInward, keyOutward)
	if err != nil {
		return nil, err
	}
	links := make([]port.Link, 0, len(entries))
	for _, values := range entries {
		for _, name := range []string{keyLinkType, keyInward, keyOutward} {
			if invalidPathID(values[name]) != "" {
				return nil, fmt.Errorf("%w: incomplete entry", port.ErrAnswer)
			}
		}
		links = append(links, port.Link{
			ID: values[keyID], TypeID: values[keyLinkType], From: values[keyInward], To: values[keyOutward],
		})
	}

	return links, nil
}

// StoreLink creates a link and returns its ID.
func (a *API) StoreLink(ctx context.Context, link port.Link) (string, error) {
	body, err := json.Marshal(map[string]string{
		keyLinkType: link.TypeID, keyInward: link.From, keyOutward: link.To,
	})
	if err != nil {
		return "", fmt.Errorf("encode link: %w", err)
	}
	result, err := a.Call(ctx, port.FireflyRequest{
		OperationID: port.OperationStoreTransactionLink, Body: bytes.NewReader(body),
	})
	if err != nil {
		return "", err
	}
	answer, err := readAnswer(result)
	if err != nil {
		return "", err
	}
	stored, _ := answer.object(keyData)
	id, ok := stored.text(keyID)
	if !ok || id == "" {
		return "", fmt.Errorf("%w: no link ID", port.ErrAnswer)
	}

	return id, nil
}
