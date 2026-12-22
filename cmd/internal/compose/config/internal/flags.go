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

// LogLevel is the log level of both binaries.
func LogLevel() Setting[string] {
	return Setting[string]{"log-level", EnvLogLevel, "log level: debug, info, warn or error", DefaultLogLevel}
}

// LogFormatServer is the log format of the server.
func LogFormatServer() Setting[string] {
	return Setting[string]{"log-format", EnvLogFormat, "log format: json or text", DefaultServerLogFormat}
}

// LogFormatCLI is the log format of the CLI.
func LogFormatCLI() Setting[string] {
	return Setting[string]{"log-format", EnvLogFormat, "log format: json or text", DefaultCLILogFormat}
}

// APIAddr is the listen address of the API server.
func APIAddr() Setting[string] {
	return Setting[string]{"api-addr", EnvAPIAddr, "listen address of the API server", DefaultAPIAddr}
}

// AddrInternal is the listen address of the internal server. The names AddrInternal and WriteTimeoutInternal put
// "internal" last: outside this package, which is called internal, InternalAddr would read internal.InternalAddr.
func AddrInternal() Setting[string] {
	return Setting[string]{
		"internal-addr", EnvInternalAddr,
		"listen address of the internal server (metrics, pprof); never expose it publicly", DefaultInternalAddr,
	}
}

// ReadHeaderTimeout limits reading the request headers.
func ReadHeaderTimeout() Setting[time.Duration] {
	return Setting[time.Duration]{
		"read-header-timeout", EnvReadHeaderTimeout, "time allowed to read request headers", DefaultReadHeaderTimeout,
	}
}

// ReadTimeout limits reading a whole request.
func ReadTimeout() Setting[time.Duration] {
	return Setting[time.Duration]{
		"read-timeout", EnvReadTimeout, "time allowed to read the whole request", DefaultReadTimeout,
	}
}

// WriteTimeout limits writing an API response.
func WriteTimeout() Setting[time.Duration] {
	return Setting[time.Duration]{
		"write-timeout", EnvWriteTimeout, "time allowed to write an API response", DefaultWriteTimeout,
	}
}

// WriteTimeoutInternal limits writing an internal response.
func WriteTimeoutInternal() Setting[time.Duration] {
	return Setting[time.Duration]{
		"internal-write-timeout", EnvInternalWriteTimeout,
		"time allowed to write an internal response; must exceed the longest pprof profile",
		DefaultInternalWriteTimeout,
	}
}

// IdleTimeout limits how long an idle keep-alive connection stays open.
func IdleTimeout() Setting[time.Duration] {
	return Setting[time.Duration]{
		"idle-timeout", EnvIdleTimeout, "time an idle keep-alive connection stays open", DefaultIdleTimeout,
	}
}

// ShutdownDelay is the time the server keeps serving after readiness started to fail.
func ShutdownDelay() Setting[time.Duration] {
	return Setting[time.Duration]{
		"shutdown-delay", EnvShutdownDelay,
		"time to keep serving with readiness failing before shutdown starts, so load balancers can drain",
		DefaultShutdownDelay,
	}
}

// ShutdownTimeout limits the graceful shutdown.
func ShutdownTimeout() Setting[time.Duration] {
	return Setting[time.Duration]{
		"shutdown-timeout", EnvShutdownTimeout, "time allowed for graceful shutdown", DefaultShutdownTimeout,
	}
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
		s.FS.Duration(setting.Flag, def, setting.Usage)
		doc.Type = "duration"
	default: // not reachable: SettingValue lists the cases above
	}
	s.docs = append(s.docs, doc)
}

// RegisterServer defines the flags of the server binary.
func RegisterServer(s *Set) {
	Define(s, Config())
	Define(s, LogLevel())
	Define(s, LogFormatServer())
	Define(s, APIAddr())
	Define(s, AddrInternal())
	Define(s, ReadHeaderTimeout())
	Define(s, ReadTimeout())
	Define(s, WriteTimeout())
	Define(s, WriteTimeoutInternal())
	Define(s, IdleTimeout())
	Define(s, ShutdownDelay())
	Define(s, ShutdownTimeout())
}

// RegisterCLI defines the global flags of the CLI binary.
func RegisterCLI(s *Set) {
	Define(s, Config())
	Define(s, LogLevel())
	Define(s, LogFormatCLI())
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
