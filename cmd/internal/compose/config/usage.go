package config

import "io"

// WriteCLIUsage writes the flags of a CLI command to w, or the global flags of the CLI for an empty command.
func WriteCLIUsage(w io.Writer, command string) {
	switch command {
	case "":
		cliSet().WriteUsage(w, "Global flags")
	case commandVersion:
		versionSet().WriteUsage(w, "Flags")
	default: // the command has no flags
	}
}
