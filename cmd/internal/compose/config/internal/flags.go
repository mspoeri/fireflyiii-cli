package internal

import (
	"flag"
	"fmt"
	"io"
	"time"
)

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
	return Setting[string]{"config", EnvConfig, "path to the YAML config file", ""}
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
		"token", EnvToken, "personal access token; prefer the environment variable or the config file, because flags " +
			"are visible in the process list", DefaultToken,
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

// Doc is the documentation of one defined flag.
type Doc struct {
	Flag    string
	Env     string
	Usage   string
	Type    string // "string", "duration" or "" for bool flags
	Default string
}

// Set is a flag set that records the documentation of every flag defined on it.
type Set struct {
	FS   *flag.FlagSet
	docs []Doc
}

// NewSet returns an empty Set whose flag set reports errors to the caller only.
func NewSet(name string) *Set {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	return &Set{FS: fs}
}

// Docs returns the documentation of the defined flags in definition order.
func (s *Set) Docs() []Doc { return s.docs }

// Define registers the flag of a setting. It is the only place that maps setting types to flag types.
func Define[T SettingValue](s *Set, setting Setting[T]) {
	doc := Doc{Flag: setting.Flag, Env: setting.Env, Usage: setting.Usage, Default: fmt.Sprint(setting.Default)}
	switch def := any(setting.Default).(type) {
	case string:
		s.FS.String(setting.Flag, def, setting.Usage)
		doc.Type = "string"
	case bool:
		s.FS.Bool(setting.Flag, def, setting.Usage)
	case time.Duration:
		value := durationValue(def)
		s.FS.Var(&value, setting.Flag, setting.Usage)
		doc.Type = "duration"
	default: // not reachable: SettingValue lists the cases above
	}
	s.docs = append(s.docs, doc)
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
