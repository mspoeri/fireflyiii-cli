// Package configwriter changes the address and the token in the config file.
package configwriter

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	dirMode = 0o700
	// tempPattern is the name of the temporary file. [os.CreateTemp] puts a random number in place of the "*" and lets
	// only the user read the file.
	tempPattern = ".ff3-*.tmp"
	// readableByOthers are the permissions of the group and of everybody to read a file.
	readableByOthers = 0o044
)

var errNotRegular = errors.New("it is no regular file")

// Edit returns the content of a config file with another address and token.
type Edit func(old []byte, address, token string) ([]byte, error)

// Writer changes the config file at a path. It implements [port.ConfigWriter].
type Writer struct {
	path string
	edit Edit
}

// New returns the writer of the config file at path. edit knows the format of the file. New opens nothing.
func New(path string, edit Edit) *Writer { return &Writer{path: path, edit: edit} }

// Find is [port.ConfigWriter.Find]. It writes nothing, so only Save notices that the directory cannot be written.
func (w *Writer) Find() (port.ConfigFileInfo, error) {
	info, _, err := w.prepare("", "")

	return info, err
}

// Save is [port.ConfigWriter.Save]. The file is written anew next to the old one and then replaces it, so there is
// never half a file. The new one can be read only by the user.
func (w *Writer) Save(address, token string, beforeReplace func() error) error {
	info, data, err := w.prepare(address, token)
	if err != nil {
		return err
	}
	temp, err := writeTemp(filepath.Dir(info.Path), data)
	if err != nil {
		return fmt.Errorf("%w: %w", port.ErrFileUnusable, err)
	}
	if err := beforeReplace(); err != nil {
		return discard(temp, err)
	}
	if err := os.Rename(temp, info.Path); err != nil {
		return discard(temp, fmt.Errorf("%w: %w", port.ErrFileNotReplaced, err))
	}

	return nil
}

// prepare finds the file and returns its content with another address and token.
func (w *Writer) prepare(address, token string) (port.ConfigFileInfo, []byte, error) {
	info, err := w.locate()
	if err != nil {
		return port.ConfigFileInfo{}, nil, err
	}
	var old []byte
	if info.Exists {
		if old, err = os.ReadFile(filepath.Clean(info.Path)); err != nil {
			return port.ConfigFileInfo{}, nil, fmt.Errorf("%w: %w", port.ErrFileUnusable, err)
		}
	}
	data, err := w.edit(old, address, token)
	if err != nil {
		return port.ConfigFileInfo{}, nil, fmt.Errorf("%w: %w", port.ErrFileNotEditable, err)
	}

	return info, data, nil
}

// locate describes the file without opening it. A link that leads nowhere is an error, because the place where its file
// should be can be a mistake.
func (w *Writer) locate() (port.ConfigFileInfo, error) {
	target := w.path
	info, err := os.Lstat(target)
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		if target, err = filepath.EvalSymlinks(w.path); err == nil {
			info, err = os.Lstat(target)
		}
	} else if errors.Is(err, fs.ErrNotExist) {
		return port.ConfigFileInfo{Path: target}, nil
	}
	if err != nil {
		return port.ConfigFileInfo{}, fmt.Errorf("%w: %w", port.ErrFileUnusable, err)
	}
	if !info.Mode().IsRegular() {
		return port.ConfigFileInfo{}, fmt.Errorf("%w: %s: %w", port.ErrFileUnusable, target, errNotRegular)
	}

	return port.ConfigFileInfo{
		Path: target, Exists: true, ReadableByOthers: info.Mode().Perm()&readableByOthers != 0,
	}, nil
}

// writeTemp writes data to a new file in dir, which it creates if it is missing, and returns the name of the file.
func writeTemp(dir string, data []byte) (string, error) {
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return "", fmt.Errorf("create directory: %w", err)
	}
	f, err := os.CreateTemp(dir, tempPattern)
	if err != nil {
		return "", fmt.Errorf("create temporary file: %w", err)
	}
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		return "", discard(f.Name(), fmt.Errorf("write temporary file: %w", err))
	}

	return f.Name(), nil
}

// discard removes the temporary file and returns err. If the file stays, the error also says so.
func discard(temp string, err error) error {
	if removeErr := os.Remove(temp); removeErr != nil {
		return fmt.Errorf("%w; %w", err, &port.LeftFileError{Path: temp, Cause: removeErr})
	}

	return err
}
