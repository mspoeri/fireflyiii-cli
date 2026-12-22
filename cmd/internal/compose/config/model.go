// Package config resolves the effective configuration of the server and the CLI once, at start-up.
//
// Every setting has one flag, one environment variable, one YAML key and one default. Opening the files in
// internal/ shows all of them: const.go (defaults), env.go (environment variable names), flags.go (flag names,
// usage, registration) and file.go (YAML keys).
//
// Precedence, highest first: command-line flags, environment variables, the YAML config file, defaults. The
// config file path comes from --config or FIREFLY_CONFIG; without a path no file is read, and a path that cannot be
// read is an error.
package config

import "time"

// Logging holds the logging settings of both binaries.
type Logging struct {
	Level  string
	Format string
}

// Server holds the server settings.
type Server struct {
	APIAddr              string
	InternalAddr         string
	ReadHeaderTimeout    time.Duration
	ReadTimeout          time.Duration
	WriteTimeout         time.Duration
	InternalWriteTimeout time.Duration
	IdleTimeout          time.Duration
	ShutdownDelay        time.Duration
	ShutdownTimeout      time.Duration
}

// Version holds the settings of the version command.
type Version struct {
	Short bool
}

// ServerConfig is the effective configuration of the server binary.
type ServerConfig struct {
	Logging Logging
	Server  Server
}

// CLIConfig is the effective configuration of the CLI binary. Command is the name of the command to run and Args
// the arguments left for it. A request for help (-h or --help, globally or for a command) is reported as the
// command "help".
type CLIConfig struct {
	Logging Logging
	Command string
	Args    []string
	Version Version
}
