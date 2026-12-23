package internal

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

// ErrMissingUnit is the reason to refuse a duration without a unit, whatever its source. The value and a colon precede
// it, as in the errors of the flag package.
var ErrMissingUnit = errors.New("missing unit; give a unit, for example 30s or 2m")

var errParse = errors.New("parse error") // the text of the flag package for its own types

// MissesUnit tells whether raw is a duration but for the unit of its last number, such as "5" or "1m30". A bare 0 needs
// no unit.
func MissesUnit(raw string) bool {
	if _, err := time.ParseDuration(raw); err == nil || strings.TrimRight(raw, "0123456789.") == raw {
		return false
	}
	_, err := time.ParseDuration(raw + "s")

	return err == nil
}

// durationValue is the value of a duration flag. Unlike the one of the flag package, it explains a missing unit.
type durationValue time.Duration

// Set parses the value of the flag.
func (d *durationValue) Set(raw string) error {
	if MissesUnit(raw) {
		return ErrMissingUnit
	}
	value, err := time.ParseDuration(raw)
	if err != nil {
		return errParse
	}
	*d = durationValue(value)

	return nil
}

// Get returns the [time.Duration].
func (d *durationValue) Get() any { return time.Duration(*d) }

// String returns the value as the flag package prints it.
func (d *durationValue) String() string { return time.Duration(*d).String() }

// checkDurations checks every duration of a config file and returns the first error. node is the YAML value for the
// struct t, prefix the path of its key.
func checkDurations(node *yaml.Node, t reflect.Type, prefix string) error {
	if node.Kind == yaml.DocumentNode {
		return checkDurations(node.Content[0], t, prefix)
	}
	if node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		path, value := prefix+node.Content[i].Value, node.Content[i+1]
		field, _ := fieldByTag(t, node.Content[i].Value)
		var err error
		switch {
		case field.Type == reflect.TypeFor[*time.Duration]():
			err = checkDuration(value, path)
		case field.Type != nil && field.Type.Kind() == reflect.Struct:
			err = checkDurations(value, field.Type, path+".")
		default: // no duration
		}
		if err != nil {
			return err
		}
	}

	return nil
}

// checkDuration reports a duration without a unit. A bare 0 is a number in YAML, which does not decode into a duration,
// so it becomes a string.
func checkDuration(value *yaml.Node, path string) error {
	if value.Kind != yaml.ScalarNode {
		return nil
	}
	if MissesUnit(value.Value) {
		return fmt.Errorf("%w: %s: %q: %w", apperror.ErrInvalidValue, path, value.Value, ErrMissingUnit)
	}
	if _, err := time.ParseDuration(value.Value); err == nil {
		value.Tag = "!!str"
	}

	return nil
}
