package internal

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

// File is the model of the YAML config file. Keys are flag names; the settings of a command are nested under the
// command name. A nil field means the key is absent.
type File struct {
	LogLevel  *string        `yaml:"log-level"`
	LogFormat *string        `yaml:"log-format"`
	URL       *string        `yaml:"url"`
	Token     *string        `yaml:"token"`
	Timeout   *time.Duration `yaml:"timeout"`
	ReadOnly  *bool          `yaml:"read-only"`

	Version FileVersion `yaml:"version"`
}

// FileVersion is the "version" section of the config file.
type FileVersion struct {
	Short *bool `yaml:"short"`
}

// ParseFile decodes the content of a config file. Keys that are not in the File model are errors; the file is
// checked against the yaml tags of File, so the check does not depend on the wording of the YAML library. A setting
// without a value and a second document are errors too, because the YAML library would ignore them without a word.
func ParseFile(data []byte) (File, error) {
	if err := checkSingleDocument(data); err != nil {
		return File{}, err
	}
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return File{}, fmt.Errorf("%w: %w", apperror.ErrConfigFile, err)
	}
	if unknown := unknownKeys(raw, reflect.TypeFor[File](), ""); len(unknown) > 0 {
		return File{}, fmt.Errorf("%w: %s", apperror.ErrUnknownKey, strings.Join(unknown, ", "))
	}
	if empty := emptyKeys(raw, reflect.TypeFor[File](), ""); len(empty) > 0 {
		return File{}, fmt.Errorf("%w: no value for %s; give a value or remove the line", apperror.ErrInvalidValue,
			strings.Join(empty, ", "))
	}

	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return File{}, fmt.Errorf("%w: %w", apperror.ErrConfigFile, err)
	}
	if err := checkDurations(&document, reflect.TypeFor[File](), ""); err != nil {
		return File{}, err
	}

	var f File
	if err := document.Decode(&f); err != nil {
		if typeErr, ok := errors.AsType[*yaml.TypeError](err); ok {
			return File{}, fmt.Errorf("%w: %s", apperror.ErrInvalidValue, strings.Join(typeErr.Errors, "; "))
		}

		return File{}, fmt.Errorf("%w: %w", apperror.ErrConfigFile, err)
	}

	return f, nil
}

// checkSingleDocument reports a second YAML document, which decoding would skip.
func checkSingleDocument(data []byte) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var document yaml.Node
	err := dec.Decode(&document)
	if err == nil {
		if err = dec.Decode(&document); err == nil {
			return fmt.Errorf("%w: more than one YAML document; only one --- is allowed, at the top",
				apperror.ErrConfigFile)
		}
	}
	if !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: %w", apperror.ErrConfigFile, err)
	}

	return nil
}

// emptyKeys lists the settings of raw without a value, as dotted paths in sorted order. The keys must be known. A
// section without settings is no mistake.
func emptyKeys(raw map[string]any, t reflect.Type, prefix string) []string {
	var empty []string
	for _, key := range slices.Sorted(maps.Keys(raw)) {
		field, _ := fieldByTag(t, key)
		isSection := field.Type.Kind() == reflect.Struct
		if raw[key] == nil && !isSection {
			empty = append(empty, prefix+key)
		}
		if nested, isMap := raw[key].(map[string]any); isMap && isSection {
			empty = append(empty, emptyKeys(nested, field.Type, prefix+key+".")...)
		}
	}

	return empty
}

// unknownKeys lists the keys of raw that t has no yaml tag for, as dotted paths in sorted order.
func unknownKeys(raw map[string]any, t reflect.Type, prefix string) []string {
	var unknown []string
	for _, key := range slices.Sorted(maps.Keys(raw)) {
		field, ok := fieldByTag(t, key)
		if !ok {
			unknown = append(unknown, prefix+key)

			continue
		}
		if nested, isMap := raw[key].(map[string]any); isMap && field.Type.Kind() == reflect.Struct {
			unknown = append(unknown, unknownKeys(nested, field.Type, prefix+key+".")...)
		}
	}

	return unknown
}

func fieldByTag(t reflect.Type, key string) (reflect.StructField, bool) {
	for field := range t.Fields() {
		if field.Tag.Get("yaml") == key {
			return field, true
		}
	}

	return reflect.StructField{}, false
}
