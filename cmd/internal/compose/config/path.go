package config

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"syscall"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config/internal"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

// The default place of the config file: the directory below the home directory, and the name.
const (
	configDir  = ".config"
	configFile = "ff3.yaml"
)

// Lstat has the signature of [os.Lstat].
type Lstat func(path string) (fs.FileInfo, error)

// namedPath returns the path that the user has given: byFlag, the value of --config, or else that of FIREFLY_CONFIG.
func namedPath(byFlag string, lookupEnv LookupEnv) string {
	if byFlag != "" {
		return byFlag
	}
	path, _ := lookupEnv(internal.EnvConfig)

	return path
}

// filePath returns the path of the config file: [namedPath], or else the default place. It returns an empty path if
// nothing is named and the default place has no file.
//
// A file in the default place that ff3 cannot know of is left out, because calls without a config file must work for
// users without a usable home directory. Any other problem with it is an error: the file may turn on the read-only
// mode, so it must not be ignored silently. A link that leads nowhere counts as a file, and reading it fails.
func filePath(byFlag string, src Sources) (string, error) {
	if path := namedPath(byFlag, src.LookupEnv); path != "" {
		return path, nil
	}
	path := defaultPath(src.LookupEnv)
	if path == "" {
		return "", nil
	}
	_, err := src.Lstat(path)
	switch {
	case err == nil:
		return path, nil
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrPermission), errors.Is(err, syscall.ENOTDIR):
		return "", nil
	default:
		return "", fmt.Errorf("%w: %w", apperror.ErrConfigFile, err)
	}
}

// defaultPath returns the default place of the config file, or an empty path without a home directory. A directory that
// is not absolute is ignored, as the XDG specification demands: it would make the file depend on the working directory.
func defaultPath(lookupEnv LookupEnv) string {
	if dir, _ := lookupEnv(internal.EnvConfigHome); filepath.IsAbs(dir) {
		return filepath.Join(dir, configFile)
	}
	if home, _ := lookupEnv(internal.EnvHome); filepath.IsAbs(home) {
		return filepath.Join(home, configDir, configFile)
	}

	return ""
}
