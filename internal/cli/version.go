package cli

import (
	"context"
	"fmt"

	"github.com/mspoeri/fireflyiii-cli/internal/version"
)

// VersionOptions are the settings of the version command.
type VersionOptions struct {
	// Short prints only the version number.
	Short bool
}

// NewVersionCommand returns the version command. New commands follow this shape: a constructor that takes the
// streams and a typed options value, and an entry in compose.CLICommands.
func NewVersionCommand(streams IO, opts VersionOptions) Command {
	return Command{
		Name:    "version",
		Args:    "[flags]",
		Summary: "Print the version of this build",
		Run: func(_ context.Context, _ []string) error {
			if opts.Short {
				fmt.Fprintln(streams.Out, version.Version)

				return nil
			}
			fmt.Fprintf(streams.Out, "%s %s\n", program, version.String())

			return nil
		},
	}
}
