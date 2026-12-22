// Package version holds build information injected at link time.
package version

import "fmt"

// Version and Commit are set via -ldflags "-X .../internal/version.Version=..." (see the Makefile).
var (
	Version = "dev"  //nolint:gochecknoglobals // set via -ldflags
	Commit  = "none" //nolint:gochecknoglobals // set via -ldflags
)

// String returns a single-line description of the build.
func String() string {
	return fmt.Sprintf("%s (commit %s)", Version, Commit)
}
