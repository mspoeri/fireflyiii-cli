package internal

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"
)

// ErrNotBoolean is the reason to refuse the value of a switch.
var ErrNotBoolean = errors.New("expected true or false")

// SettingValue lists the types a setting can have.
type SettingValue interface {
	string | bool | time.Duration
}

// Setting describes one setting: its flag, its environment variable, its usage text and its default. The YAML key
// of a setting is its flag name.
type Setting[T SettingValue] struct {
	Flag    string
	Env     string
	Usage   string
	Default T
}

// Settings are constructor functions, not variables, so the package has no global state. Each takes its default
// and environment variable name from const.go and env.go.

// Config is the path of the YAML config file; the file cannot set it.
func Config() Setting[string] {
	return Setting[string]{"config", EnvConfig, "path to the YAML config file; without it, ff3 reads ff3.yaml in " +
		"$XDG_CONFIG_HOME or ~/.config, if there is one", ""}
}

// LogLevel is the log level of the CLI.
func LogLevel() Setting[string] {
	return Setting[string]{"log-level", EnvLogLevel, "log level: debug, info, warn or error", DefaultLogLevel}
}

// LogFormatCLI is the log format of the CLI.
func LogFormatCLI() Setting[string] {
	return Setting[string]{"log-format", EnvLogFormat, "log format: json or text", DefaultCLILogFormat}
}

// URL is the address of Firefly III.
func URL() Setting[string] {
	return Setting[string]{"url", EnvURL, "address of Firefly III as in the browser, without /api", DefaultURL}
}

// Token is the personal access token for Firefly III.
func Token() Setting[string] {
	return Setting[string]{
		"token", EnvToken, "personal access token, or \"keychain\" for the one in the keychain of the system; prefer the " +
			"environment variable or the config file, because flags are visible in the process list", DefaultToken,
	}
}

// Timeout limits the pauses of a request to Firefly III.
func Timeout() Setting[time.Duration] {
	return Setting[time.Duration]{
		"timeout", EnvTimeout, "limit for connecting, for the wait for an answer and for each pause while reading it; " +
			"0 for none", DefaultTimeout,
	}
}

// ReadOnly refuses every command that changes something.
func ReadOnly() Setting[bool] {
	return Setting[bool]{"read-only", EnvReadOnly, "refuse every command that changes something", DefaultReadOnly}
}

// VersionShort is the --short flag of the version command.
func VersionShort() Setting[bool] {
	return Setting[bool]{"short", EnvVersionShort, "print only the version number", DefaultVersionShort}
}

// Doc describes one defined flag.
type Doc struct {
	Flag    string
	Env     string
	Usage   string
	Type    string // "string", "duration" or "" for bool flags
	Default string
	// Set parses the value of the flag on the command line and keeps it for [Given]. Its error is that of [Parse].
	Set func(raw string) error
}

// Set holds the flags of the CLI or of a command, and their values on the command line.
type Set struct {
	docs  []Doc
	given map[string]any
}

// NewSet returns an empty Set.
func NewSet() *Set { return &Set{given: map[string]any{}} }

// Docs returns the defined flags in definition order.
func (s *Set) Docs() []Doc { return s.docs }

// Define registers the flag of a setting.
func Define[T SettingValue](s *Set, setting Setting[T]) {
	doc := Doc{
		Flag: setting.Flag, Env: setting.Env, Usage: setting.Usage, Default: fmt.Sprint(setting.Default),
		Set: func(raw string) error {
			var value T
			if err := Parse(raw, &value); err != nil {
				return err
			}
			s.given[setting.Flag] = value

			return nil
		},
	}
	switch any(setting.Default).(type) {
	case string:
		doc.Type = "string"
	case time.Duration:
		doc.Type = "duration"
	default: // a bool flag needs no value
	}
	s.docs = append(s.docs, doc)
}

// Given sets *dst to the value of a setting on the command line, if there is one.
func Given[T SettingValue](s *Set, dst *T, setting Setting[T]) {
	if value, ok := s.given[setting.Flag].(T); ok {
		*dst = value
	}
}

// Parse parses the text of a flag or an environment variable into dst, which points to a [SettingValue].
func Parse(raw string, dst any) error {
	var err error
	switch p := dst.(type) {
	case *string:
		*p = raw
	case *bool:
		if *p, err = strconv.ParseBool(raw); err != nil {
			err = ErrNotBoolean // the text of strconv names its function
		}
	case *time.Duration:
		if *p, err = time.ParseDuration(raw); MissesUnit(raw) {
			err = ErrMissingUnit
		}
	default: // not reachable: SettingValue lists the cases above
	}

	return err
}

// RegisterCLI defines the global flags of the CLI binary.
func RegisterCLI(s *Set) {
	Define(s, Config())
	Define(s, LogLevel())
	Define(s, LogFormatCLI())
	Define(s, URL())
	Define(s, Token())
	Define(s, Timeout())
	Define(s, ReadOnly())
}

// RegisterVersion defines the flags of the version command.
func RegisterVersion(s *Set) {
	Define(s, VersionShort())
}

// WriteUsage writes the documented flags as a titled section; it writes nothing if no flag is defined.
func (s *Set) WriteUsage(w io.Writer, title string) {
	if len(s.docs) == 0 {
		return
	}
	fmt.Fprintf(w, "\n%s:\n", title)
	for _, d := range s.docs {
		name := "--" + d.Flag
		if d.Type != "" {
			name += " " + d.Type
		}
		fmt.Fprintf(w, "  %s\n        %s", name, d.Usage)
		if d.Default != "" {
			fmt.Fprintf(w, " (default %s)", d.Default)
		}
		fmt.Fprintf(w, " [env %s]\n", d.Env)
	}
}
