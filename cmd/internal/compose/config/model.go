// Package config resolves the effective configuration of the CLI once, at start-up.
//
// Every setting has one flag, one environment variable, one YAML key and one default. Opening the files in
// internal/ shows all of them: const.go (defaults), env.go (environment variable names), flags.go (flag names,
// usage, registration) and file.go (YAML keys).
//
// Precedence, highest first: command-line flags, environment variables, the YAML config file, defaults. The
// config file path comes from --config or FIREFLY_CONFIG, and a file named there must exist. Without a path, the
// file in its default place is read, if there is one.
package config

import "time"

// Logging holds the logging settings.
type Logging struct {
	Level  string
	Format string
}

// KeychainToken is the value of the setting token that stands for the token in the keychain of the system.
const KeychainToken = "keychain"

// Firefly holds the settings of the connection to Firefly III and of its use. An empty URL or Token is not an error
// here, because not every command needs them.
type Firefly struct {
	URL   string
	Token string
	// TokenInKeychain tells that the keychain has the token for URL. Token is then empty until [LoadToken] gets it.
	TokenInKeychain bool

	Timeout time.Duration
	// ReadOnly refuses every operation that changes something.
	ReadOnly bool
}

// Version holds the settings of the version command.
type Version struct {
	Short bool
}

// Init holds what the init command needs beside the settings, which it takes for suggestions.
type Init struct {
	// Path is the place of the config file, which need not exist. It is empty if there is none to choose.
	Path string
	// NamedByFlag tells that Path comes from --config, so the next command needs the flag too.
	NamedByFlag bool
	// DryRun leaves out every change. It is no setting.
	DryRun bool
	// Overrides are the names of the environment variables that win over the address and the token in the file.
	Overrides []string
}

// CLIConfig is the effective configuration of the CLI binary. Command is the name of the command to run and Args
// the arguments left for it. A request for help (-h or --help, globally or for a command) is reported as the
// command "help".
type CLIConfig struct {
	Logging Logging
	Firefly Firefly
	Command string
	Args    []string
	Version Version
	Init    Init
}
