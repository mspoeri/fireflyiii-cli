package cli

import (
	"context"
	"fmt"
	"io/fs"
	"strings"
)

// LicensesOptions are the texts that the licenses command prints.
type LicensesOptions struct {
	// Notice names the copyright holders of the program and of the work it is derived from.
	Notice string
	// License is the license of the program.
	License string
	// ThirdParty holds the license files of the software compiled into the program. The directory of a file is the
	// name of the software.
	ThirdParty fs.FS
}

// NewLicensesCommand returns the licenses command.
func NewLicensesCommand(streams IO, opts LicensesOptions) Command {
	return Command{
		Name:    "licenses",
		Summary: "Print the license of ff3 and the notices for the software it contains",
		Run: func(_ context.Context, _ []string) error {
			fmt.Fprintf(streams.Out, "%s\n%s\n%s", opts.Notice, licenseTitle("LICENSE"), opts.License)

			err := fs.WalkDir(opts.ThirdParty, ".", func(name string, entry fs.DirEntry, err error) error {
				if err != nil || entry.IsDir() {
					return err
				}
				text, err := fs.ReadFile(opts.ThirdParty, name)
				if err != nil {
					return fmt.Errorf("read: %w", err)
				}
				fmt.Fprintf(streams.Out, "\n%s\n%s", licenseTitle(name), text)

				return nil
			})
			if err != nil {
				return fmt.Errorf("third-party licenses: %w", err)
			}

			return nil
		},
	}
}

// licenseTitle returns the heading above the text of the license file called name.
func licenseTitle(name string) string {
	const width = 80
	line := strings.Repeat("=", width)

	return line + "\n" + name + "\n" + line + "\n"
}
