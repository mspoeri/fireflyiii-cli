// Package internal declares every setting of the project: defaults, environment variable names, flag names with
// usage text, and the model of the YAML config file.
//
// The files hold one kind of fact each: const.go the defaults, env.go the environment variable names, flags.go one
// descriptor per setting with its flag name and usage, and file.go the YAML keys. The parent package reads the
// values.
package internal

import "time"

// Defaults of the CLI binary and its commands.
const (
	DefaultLogLevel     = "info"
	DefaultCLILogFormat = "text"
	DefaultURL          = ""
	DefaultToken        = ""
	DefaultTimeout      = 30 * time.Second
	DefaultReadOnly     = false

	DefaultVersionShort = false
)
