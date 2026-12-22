// Package internal declares every setting of the project: defaults, environment variable names, flag names with
// usage text, and the model of the YAML config file.
//
// The files hold one kind of fact each: const.go the defaults, env.go the environment variable names, flags.go one
// descriptor per setting with its flag name and usage, and file.go the YAML keys. The parent package reads the
// values.
package internal

import "time"

// Defaults shared by the server and the CLI.
const (
	DefaultLogLevel = "info"
)

// Defaults of the server binary.
const (
	DefaultServerLogFormat = "json"

	DefaultAPIAddr              = ":8080"
	DefaultInternalAddr         = ":9090"
	DefaultReadHeaderTimeout    = 5 * time.Second
	DefaultReadTimeout          = 15 * time.Second
	DefaultWriteTimeout         = 30 * time.Second
	DefaultInternalWriteTimeout = 2 * time.Minute // longer than a 30 second CPU profile
	DefaultIdleTimeout          = 2 * time.Minute
	DefaultShutdownDelay        = 0 * time.Second
	DefaultShutdownTimeout      = 30 * time.Second
)

// Defaults of the CLI binary and its commands.
const (
	DefaultCLILogFormat = "text"

	DefaultVersionShort = false
)
