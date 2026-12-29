//go:build unit

package cli_test

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

type InputSuite struct {
	suite.Suite
}

// trackedFile is a fake file that records when it is closed.
type trackedFile struct {
	io.Reader

	log  *[]string
	name string
	err  error
}

func (f trackedFile) Close() error {
	*f.log = append(*f.log, "close "+f.name)

	return f.err
}

// stat describes a fake file by its name; one without an entry here is regular.
func stat(name string) (fs.FileInfo, error) {
	modes := map[string]fs.FileMode{"pipe": fs.ModeNamedPipe, "pipe2": fs.ModeNamedPipe, "dir": fs.ModeDir}
	info, err := fstest.MapFS{name: {Mode: modes[name]}}.Stat(name)
	if err != nil {
		return nil, fmt.Errorf("fake file: %w", err)
	}

	return info, nil
}

// streams builds an IO with the given standard input and files. log collects which files are opened and closed.
func streams(stdin string, terminal bool, files map[string]string, log *[]string) cli.IO {
	if log == nil {
		log = &[]string{}
	}

	return cli.IO{
		In:           strings.NewReader(stdin),
		InIsTerminal: terminal,
		Open: func(name string) (io.ReadCloser, error) {
			content, ok := files[name]
			if !ok {
				return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
			}

			*log = append(*log, "open "+name)

			return trackedFile{Reader: strings.NewReader(content), log: log, name: name}, nil
		},
		Stat: stat,
	}
}

// collect reads the inputs without a limit and returns "<name>=<content>" per input, in order.
func collect(in cli.IO, args []string) ([]string, error) { return collectMax(in, args, 0) }

// collectMax is collect with a limit for the size of each input.
func collectMax(in cli.IO, args []string, maxBytes int64) ([]string, error) {
	var got []string
	err := cli.ForEachInput(in, args, maxBytes, func(name string, r io.Reader) error {
		data, readErr := io.ReadAll(r)
		if readErr != nil {
			return errors.Join(errors.New("read test input"), readErr)
		}
		got = append(got, name+"="+string(data))

		return nil
	})

	return got, err
}

func (s *InputSuite) TestSources() {
	files := map[string]string{"a.txt": "A", "b.txt": "B"}

	s.Run("no arguments read standard input", func() {
		got, err := collect(streams("in", false, files, nil), nil)

		s.Require().NoError(err)
		s.Equal([]string{"-=in"}, got)
	})

	s.Run("a dash reads standard input", func() {
		got, err := collect(streams("in", false, files, nil), []string{"-"})

		s.Require().NoError(err)
		s.Equal([]string{"-=in"}, got)
	})

	s.Run("files are read in order like cat", func() {
		got, err := collect(streams("in", false, files, nil), []string{"b.txt", "a.txt"})

		s.Require().NoError(err)
		s.Equal([]string{"b.txt=B", "a.txt=A"}, got)
	})

	s.Run("standard input can sit between files", func() {
		got, err := collect(streams("in", false, files, nil), []string{"a.txt", "-", "b.txt"})

		s.Require().NoError(err)
		s.Equal([]string{"a.txt=A", "-=in", "b.txt=B"}, got)
	})

	s.Run("all files are checked first, and then no two are open at the same time", func() {
		var log []string

		_, err := collect(streams("", false, files, &log), []string{"a.txt", "b.txt"})

		s.Require().NoError(err)
		s.Equal([]string{
			"open a.txt", "close a.txt", "open b.txt", "close b.txt",
			"open a.txt", "close a.txt", "open b.txt", "close b.txt",
		}, log)
	})

	s.Run("a pipe is opened only to read it", func() {
		var log []string
		pipes := map[string]string{"pipe": "1", "pipe2": "2"}

		got, err := collect(streams("", false, pipes, &log), []string{"pipe", "pipe2"})

		s.Require().NoError(err)
		s.Equal([]string{"pipe=1", "pipe2=2"}, got)
		s.Equal([]string{"open pipe", "close pipe", "open pipe2", "close pipe2"}, log)
	})
}

func (s *InputSuite) TestTerminalGuard() {
	files := map[string]string{"a.txt": "A"}

	s.Run("no arguments on a terminal is a usage error and reads nothing", func() {
		got, err := collect(streams("in", true, files, nil), nil)

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Contains(err.Error(), "terminal")
		s.Empty(got)
		s.Require().ErrorIs(err, apperror.ErrUsage)
	})

	s.Run("a dash on a terminal is a usage error before any file is read", func() {
		got, err := collect(streams("in", true, files, nil), []string{"a.txt", "-"})

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Empty(got)
	})

	s.Run("files on a terminal are fine", func() {
		got, err := collect(streams("in", true, files, nil), []string{"a.txt"})

		s.Require().NoError(err)
		s.Equal([]string{"a.txt=A"}, got)
	})
}

func (s *InputSuite) TestErrors() {
	s.Run("a missing file is a runtime error that names the file", func() {
		_, err := collect(streams("", false, nil, nil), []string{"nope.txt"})

		s.Require().ErrorIs(err, fs.ErrNotExist)
		s.Contains(err.Error(), "nope.txt")
		s.Require().NotErrorIs(err, apperror.ErrUsage)
	})

	s.Run("a flag is shown without its value", func() {
		const flag = "--token=SECRET"
		_, err := collect(streams("", false, nil, nil), []string{flag})

		s.Require().ErrorIs(err, fs.ErrNotExist)
		s.Require().EqualError(err, "open input: open --token=: file does not exist")

		for want, open := range map[string]func(string) (io.ReadCloser, error){
			"open input: open --token=: cannot be opened": func(name string) (io.ReadCloser, error) {
				return nil, errors.New(name)
			},
			`usage error: reading files is not available, got "--token="`: nil,
		} {
			_, err := collect(cli.IO{Open: open, Stat: stat}, []string{flag})

			s.Require().EqualError(err, want)
		}
	})

	s.Run("a flag with its value behind white space is shown without it", func() {
		_, err := collect(streams("", false, nil, nil), []string{"--token SECRET"})

		s.Require().EqualError(err, "open input: open --token: file does not exist")
	})

	s.Run("a directory, and a file that fails to close, are shown without the value too", func() {
		const flag = "--token=SECRET"
		open := func(name string) (io.ReadCloser, error) {
			return trackedFile{Reader: strings.NewReader(""), log: &[]string{}, name: name, err: fs.ErrClosed}, nil
		}
		for want, mode := range map[string]fs.FileMode{
			"open input: open --token=: is a directory": fs.ModeDir,
			"close --token=: file already closed":       0,
		} {
			_, err := collect(cli.IO{Open: open, Stat: func(name string) (fs.FileInfo, error) {
				return fstest.MapFS{name: {Mode: mode}}.Stat(name)
			}}, []string{flag})

			s.Require().EqualError(err, want)
		}
	})

	s.Run("an error of the callback stops the iteration", func() {
		var log []string
		calls := 0
		boom := errors.New("boom")

		err := cli.ForEachInput(
			streams("", false, map[string]string{"pipe": "", "pipe2": ""}, &log), []string{"pipe", "pipe2"}, 0,
			func(string, io.Reader) error {
				calls++

				return boom
			})

		s.Require().ErrorIs(err, boom)
		s.Equal(1, calls)
		s.Equal([]string{"open pipe", "close pipe"}, log, "the file is closed although the callback failed")
	})

	for name, tc := range map[string]struct {
		file string
		want error
		text string
	}{
		"does not exist": {"nope", fs.ErrNotExist, "nope"},
		"is a directory": {"dir", syscall.EISDIR, "read dir: is a directory"},
		"has no name":    {"", apperror.ErrUsage, "a file name is empty"},
	} {
		s.Run("nothing is read if a later file "+name, func() {
			var log []string
			files := map[string]string{"a": "A", "b": "B", "dir": "", "": ""}

			got, err := collect(streams("in", false, files, &log), []string{"-", "a", tc.file, "b"})

			s.Require().ErrorIs(err, tc.want)
			s.Contains(err.Error(), tc.text)
			s.Empty(got)
			s.Equal([]string{"open a", "close a"}, log)
		})
	}

	s.Run("a file that disappears after the check is an error", func() {
		in := streams("", false, map[string]string{"a": "A"}, nil)
		open, calls := in.Open, 0
		in.Open = func(name string) (io.ReadCloser, error) {
			calls++
			if calls > 1 {
				return nil, fs.ErrNotExist
			}

			return open(name)
		}

		got, err := collect(in, []string{"a"})

		s.Require().ErrorIs(err, fs.ErrNotExist)
		s.Empty(got)
	})

	// The check closes a regular file before anything is read, and a pipe is closed only after reading.
	for file, want := range map[string][]string{"a": nil, "pipe": {"pipe="}} {
		s.Run("a close error is reported for "+file, func() {
			closeErr := errors.New("close failed")
			withBadClose := cli.IO{Stat: stat, Open: func(name string) (io.ReadCloser, error) {
				return trackedFile{Reader: strings.NewReader(""), log: &[]string{}, name: name, err: closeErr}, nil
			}}

			got, err := collect(withBadClose, []string{file})

			s.Require().ErrorIs(err, closeErr)
			s.Contains(err.Error(), "close "+file)
			s.Equal(want, got)
		})
	}

	s.Run("files without an opener are a usage error", func() {
		_, err := collect(cli.IO{In: strings.NewReader("")}, []string{"a.txt"})

		s.Require().ErrorIs(err, apperror.ErrUsage)
	})

	s.Run("a dash without standard input is a usage error", func() {
		_, err := collect(cli.IO{}, []string{"-"})

		s.Require().ErrorIs(err, apperror.ErrUsage)
	})
}

func (s *InputSuite) TestSizeLimit() {
	files := map[string]string{"small": "12345", "big": "123456"}

	s.Run("an input within the limit is read completely", func() {
		got, err := collectMax(streams("", false, files, nil), []string{"small"}, 5)

		s.Require().NoError(err)
		s.Equal([]string{"small=12345"}, got)
	})

	s.Run("an input over the limit fails", func() {
		_, err := collectMax(streams("", false, files, nil), []string{"big"}, 5)

		s.Require().ErrorIs(err, cli.ErrInputTooLarge)
		s.Contains(err.Error(), "big")
		s.Require().NotErrorIs(err, apperror.ErrUsage)
	})

	s.Run("standard input is limited as well", func() {
		_, err := collectMax(streams("123456", false, nil, nil), nil, 5)

		s.Require().ErrorIs(err, cli.ErrInputTooLarge)
	})

	s.Run("the limit takes precedence over an error of the callback", func() {
		err := cli.ForEachInput(streams("", false, files, nil), []string{"big"}, 5,
			func(_ string, r io.Reader) error {
				if _, copyErr := io.Copy(io.Discard, r); copyErr != nil {
					return errors.Join(errors.New("drain input"), copyErr)
				}

				return errors.New("parse error")
			})

		s.Require().ErrorIs(err, cli.ErrInputTooLarge)
	})

	s.Run("without the option there is no limit", func() {
		got, err := collect(streams(strings.Repeat("x", 100000), false, nil, nil), nil)

		s.Require().NoError(err)
		s.Len(got[0], len("-=")+100000)
	})
}

func TestInputs(t *testing.T) {
	suite.Run(t, new(InputSuite))
}
