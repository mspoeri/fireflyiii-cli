package config

import (
	"bytes"
	"errors"
	"fmt"
	"slices"

	"go.yaml.in/yaml/v3"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config/internal"
)

const (
	yamlStart  = "---\n"
	yamlIndent = 2
	// yamlString and yamlNull are the tags of a text and of an empty value.
	yamlString = "!!str"
	yamlNull   = "!!null"
)

var (
	errNoMapping = errors.New("it is not a list of settings")
	errAlias     = errors.New("another line refers to url or token by an alias")
)

// EditConnection returns the content of a config file with another address and token. Everything else stays, also the
// comments, but not blank lines and indentation. The result is one that [LoadCLI] accepts.
//
// It fails if another line refers to the old address or token.
func EditConnection(old []byte, address, token string) ([]byte, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(old, &document); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	edited, err := editDocument(old, &document, address, token)
	if err != nil {
		return nil, err
	}
	if _, err := internal.ParseFile(edited); err != nil {
		return nil, fmt.Errorf("check the result: %w", err)
	}

	return edited, nil
}

func editDocument(old []byte, document *yaml.Node, address, token string) ([]byte, error) {
	mapping := &yaml.Node{Kind: yaml.MappingNode}
	root := document // which has the comments at the start and at the end
	var before []byte
	switch {
	case document.IsZero(), document.Content[0].Tag == yamlNull:
		// A file without settings has no place in the tree for its comments, so its text is kept.
		before, root = old, mapping
		if len(bytes.TrimSpace(old)) == 0 {
			before = []byte(yamlStart)
		} else if !bytes.HasSuffix(old, []byte("\n")) {
			before = append(bytes.Clone(old), '\n')
		}
	case document.Content[0].Kind != yaml.MappingNode:
		return nil, errNoMapping
	default:
		before, mapping = []byte(yamlStart), document.Content[0]
	}
	oldAddress := setValue(mapping, internal.URL().Flag, address)
	oldToken := setValue(mapping, internal.Token().Flag, token)
	if isNeeded(mapping, oldAddress) || isNeeded(mapping, oldToken) {
		return nil, errAlias
	}

	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(yamlIndent)
	if err := errors.Join(enc.Encode(root), enc.Close()); err != nil {
		return nil, fmt.Errorf("write YAML: %w", err)
	}

	return append(bytes.Clone(before), out.Bytes()...), nil
}

// isNeeded tells whether node or a part of it refers to target, which can be nil.
func isNeeded(node, target *yaml.Node) bool {
	return target != nil && node.Alias == target ||
		slices.ContainsFunc(node.Content, func(part *yaml.Node) bool { return isNeeded(part, target) })
}

// setValue replaces the value of key and returns the old one, or adds both at the end and returns nil. The value gets a
// new node, because the old one can have a type of its own, such as a number, or an anchor.
func setValue(mapping *yaml.Node, key, value string) *yaml.Node {
	node := &yaml.Node{Kind: yaml.ScalarNode, Tag: yamlString, Value: value}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			old := mapping.Content[i+1]
			node.HeadComment, node.LineComment, node.FootComment = old.HeadComment, old.LineComment, old.FootComment
			mapping.Content[i+1] = node

			return old
		}
	}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: yamlString, Value: key}, node)

	return nil
}
