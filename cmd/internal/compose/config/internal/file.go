package internal

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

// File is the model of the YAML config file. Keys are flag names; the settings of a command are nested under the
// command name. A nil field means the key is absent. The server and the CLI read the same file model and ignore
// the keys of the other binary.
type File struct {
	LogLevel  *string `yaml:"log-level"`
	LogFormat *string `yaml:"log-format"`

	APIAddr              *string        `yaml:"api-addr"`
	InternalAddr         *string        `yaml:"internal-addr"`
	ReadHeaderTimeout    *time.Duration `yaml:"read-header-timeout"`
	ReadTimeout          *time.Duration `yaml:"read-timeout"`
	WriteTimeout         *time.Duration `yaml:"write-timeout"`
	InternalWriteTimeout *time.Duration `yaml:"internal-write-timeout"`
	IdleTimeout          *time.Duration `yaml:"idle-timeout"`
	ShutdownDelay        *time.Duration `yaml:"shutdown-delay"`
	ShutdownTimeout      *time.Duration `yaml:"shutdown-timeout"`

	Version FileVersion `yaml:"version"`
}

// FileVersion is the "version" section of the config file.
type FileVersion struct {
	Short *bool `yaml:"short"`
}

// ParseFile decodes the content of a config file. Keys that are not in the File model are errors; the file is
// checked against the yaml tags of File, so the check does not depend on the wording of the YAML library.
func ParseFile(data []byte) (File, error) {
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return File{}, fmt.Errorf("%w: %w", apperror.ErrConfigFile, err)
	}
	if unknown := unknownKeys(raw, reflect.TypeFor[File](), ""); len(unknown) > 0 {
		return File{}, fmt.Errorf("%w: %s", apperror.ErrUnknownKey, strings.Join(unknown, ", "))
	}

	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		if typeErr, ok := errors.AsType[*yaml.TypeError](err); ok {
			return File{}, fmt.Errorf("%w: %s", apperror.ErrInvalidValue, strings.Join(typeErr.Errors, "; "))
		}

		return File{}, fmt.Errorf("%w: %w", apperror.ErrConfigFile, err)
	}

	return f, nil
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
