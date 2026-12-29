//go:build unit

package configwriter_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/configwriter"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

var _ port.ConfigWriter = (*configwriter.Writer)(nil)

type WriterSuite struct {
	suite.Suite

	dir, path string
}

func (s *WriterSuite) SetupTest() { s.setUp() }

func (s *WriterSuite) SetupSubTest() { s.setUp() }

func (s *WriterSuite) setUp() {
	s.dir = s.T().TempDir()
	s.path = filepath.Join(s.dir, "ff3.yaml")
}

// edit shows what it gets.
func edit(old []byte, address, token string) ([]byte, error) {
	return []byte(string(old) + "|" + address + "|" + token), nil
}

func nothing() error { return nil }

func (s *WriterSuite) write(path, content string, mode fs.FileMode) {
	s.T().Helper()
	s.Require().NoError(os.WriteFile(path, []byte(content), mode))
}

// requireFile requires the content of the file, that only the user can read it, and that nothing else is in its
// directory.
func (s *WriterSuite) requireFile(path, content string) {
	s.T().Helper()
	got, err := os.ReadFile(filepath.Clean(path))
	s.Require().NoError(err)
	s.Equal(content, string(got))
	info, err := os.Lstat(path)
	s.Require().NoError(err)
	s.Equal(fs.FileMode(0o600), info.Mode())
	s.requireNames(filepath.Dir(path), filepath.Base(path))
}

func (s *WriterSuite) requireNames(dir string, want ...string) {
	s.T().Helper()
	entries, err := os.ReadDir(dir)
	s.Require().NoError(err)
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	s.ElementsMatch(want, names)
}

func (s *WriterSuite) TestSave() {
	s.Run("creates the file and its directory for the user alone", func() {
		path := filepath.Join(s.dir, "new", "config", "ff3.yaml")

		s.Require().NoError(configwriter.New(path, edit).Save("a", "t", nothing))

		s.requireFile(path, "|a|t")
		info, err := os.Stat(filepath.Dir(path))
		s.Require().NoError(err)
		s.Equal(fs.FileMode(0o700), info.Mode().Perm())
	})

	s.Run("replaces the file, also one that others can read", func() {
		s.write(s.path, "old", 0o644)

		s.Require().NoError(configwriter.New(s.path, edit).Save("a", "t", nothing))

		s.requireFile(s.path, "old|a|t")
	})

	s.Run("keeps a link and changes the file behind it", func() {
		target := filepath.Join(s.T().TempDir(), "dotfile")
		s.write(target, "old", 0o600)
		s.Require().NoError(os.Symlink(target, s.path))

		s.Require().NoError(configwriter.New(s.path, edit).Save("a", "t", nothing))

		s.requireFile(target, "old|a|t")
		linked, err := os.Readlink(s.path)
		s.Require().NoError(err)
		s.Equal(target, linked)
	})

	s.Run("the old file is there until the last step", func() {
		s.write(s.path, "old", 0o600)

		s.Require().NoError(configwriter.New(s.path, edit).Save("a", "t", func() error {
			got, err := os.ReadFile(s.path)
			s.Require().NoError(err)
			s.Equal("old", string(got))

			return nil
		}))
	})
}

func (s *WriterSuite) TestErrorBeforeLastStep() {
	called := false
	last := func() error {
		called = true

		return nil
	}

	s.Run("the content does not allow the change", func() {
		s.write(s.path, "old", 0o600)
		refused := errors.New("alias")

		err := configwriter.New(s.path, func([]byte, string, string) ([]byte, error) { return nil, refused }).
			Save("a", "t", last)

		s.Require().ErrorIs(err, port.ErrFileNotEditable)
		s.Require().ErrorIs(err, refused)
		s.requireFile(s.path, "old")
	})

	for name, prepare := range map[string]func(){
		"a directory in which nothing can be written": func() {
			dir := filepath.Join(s.dir, "locked")
			s.Require().NoError(os.Mkdir(dir, 0o500))
			s.path = filepath.Join(dir, "ff3.yaml")
		},
		"a file in place of the directory": func() {
			s.write(filepath.Join(s.dir, "file"), "", 0o600)
			s.path = filepath.Join(s.dir, "file", "ff3.yaml")
		},
		"a link in place of the directory that leads nowhere": func() {
			s.Require().NoError(os.Symlink(filepath.Join(s.dir, "none"), filepath.Join(s.dir, "link")))
			s.path = filepath.Join(s.dir, "link", "ff3.yaml")
		},
		"a link that leads nowhere": func() {
			s.Require().NoError(os.Symlink(filepath.Join(s.dir, "none"), s.path))
		},
		"a file that cannot be read": func() { s.write(s.path, "", 0o200) },
		"a directory":                func() { s.path = s.dir },
	} {
		s.Run(name, func() {
			prepare()

			s.Require().ErrorIs(configwriter.New(s.path, edit).Save("a", "t", last), port.ErrFileUnusable)
		})
	}
	s.False(called)
}

func (s *WriterSuite) TestErrorAtTheEnd() {
	s.Run("an error of beforeReplace is returned and changes nothing", func() {
		s.write(s.path, "old", 0o600)
		want := errors.New("keychain")

		err := configwriter.New(s.path, edit).Save("a", "t", func() error { return want })

		s.Require().ErrorIs(err, want)
		s.requireFile(s.path, "old")
	})

	s.Run("a temporary file that cannot be removed is named", func() {
		want := errors.New("keychain")
		var temp string

		err := configwriter.New(s.path, edit).Save("a", "t", func() error {
			names, err := filepath.Glob(filepath.Join(s.dir, ".ff3-*.tmp"))
			s.Require().NoError(err)
			s.Require().Len(names, 1)
			temp = names[0]
			// A directory with a file in it cannot be removed either.
			s.Require().NoError(os.Remove(temp))
			s.Require().NoError(os.MkdirAll(filepath.Join(temp, "file"), 0o700))

			return want
		})

		s.Require().ErrorIs(err, want)
		left, ok := errors.AsType[*port.LeftFileError](err)
		s.Require().True(ok)
		s.Equal(temp, left.Path)
		s.Require().ErrorContains(err, "keychain; cannot remove the temporary file "+temp+": ")
	})

	s.Run("a file that cannot be replaced leaves no temporary one", func() {
		err := configwriter.New(s.path, edit).Save("a", "t", func() error { return os.Mkdir(s.path, 0o700) })

		s.Require().ErrorIs(err, port.ErrFileNotReplaced)
		s.requireNames(s.dir, "ff3.yaml")
	})
}

func (s *WriterSuite) TestFind() {
	for name, tc := range map[string]struct {
		mode   fs.FileMode
		others bool
	}{
		"only for the user":  {0o600, false},
		"for the group":      {0o640, true},
		"for everybody":      {0o604, true},
		"writable by others": {0o622, false},
	} {
		s.Run(name, func() {
			s.write(s.path, "", 0o600)
			s.Require().NoError(os.Chmod(s.path, tc.mode))

			info, err := configwriter.New(s.path, edit).Find()

			s.Require().NoError(err)
			s.Equal(port.ConfigFileInfo{Path: s.path, Exists: true, ReadableByOthers: tc.others}, info)
		})
	}

	s.Run("a file that Save would refuse is an error", func() {
		s.write(s.path, "old", 0o600)
		refused := errors.New("alias")

		_, err := configwriter.New(s.path, func([]byte, string, string) ([]byte, error) { return nil, refused }).Find()

		s.Require().ErrorIs(err, port.ErrFileNotEditable)
		s.Require().ErrorIs(err, refused)
		s.requireFile(s.path, "old")
	})

	s.Run("a file that cannot be read is an error", func() {
		s.write(s.path, "", 0o200)

		_, err := configwriter.New(s.path, edit).Find()

		s.Require().ErrorIs(err, port.ErrFileUnusable)
	})

	s.Run("a missing directory stays missing", func() {
		dir := filepath.Join(s.dir, "new")

		_, err := configwriter.New(filepath.Join(dir, "ff3.yaml"), edit).Find()

		s.Require().NoError(err)
		s.NoDirExists(dir)
	})

	s.Run("no file", func() {
		info, err := configwriter.New(s.path, edit).Find()

		s.Require().NoError(err)
		s.Equal(port.ConfigFileInfo{Path: s.path}, info)
	})
}

func TestWriter(t *testing.T) {
	suite.Run(t, new(WriterSuite))
}
