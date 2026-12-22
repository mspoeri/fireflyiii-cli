package config

import (
	"fmt"
	"io"
)

// WriteServerUsage writes the flags of the server binary to w.
func WriteServerUsage(w io.Writer) {
	fmt.Fprintf(w, "Usage: %s [flags]\n", programServer)
	serverSet().WriteUsage(w, "Flags")
}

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
