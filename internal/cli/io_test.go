//go:build unit

package cli_test

import (
	"errors"
	"io"
	"io/fs"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

type InputSuite struct {
	suite.Suite
}

// trackedFile is a fake file that records whether it was closed.
type trackedFile struct {
	io.Reader

	closed *[]string
	name   string
	err    error
}

func (f trackedFile) Close() error {
	*f.closed = append(*f.closed, f.name)

	return f.err
}

// streams builds an IO with the given standard input and files. closed collects the names of the files closed.
func streams(stdin string, terminal bool, files map[string]string, closed *[]string) cli.IO {
	if closed == nil {
		closed = &[]string{}
	}

	return cli.IO{
		In:           strings.NewReader(stdin),
		InIsTerminal: terminal,
		Open: func(name string) (io.ReadCloser, error) {
			content, ok := files[name]
			if !ok {
				return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
			}

			return trackedFile{Reader: strings.NewReader(content), closed: closed, name: name}, nil
		},
	}
}

// collect reads the inputs and returns "<name>=<content>" per input, in order.
func collect(in cli.IO, args []string, opts ...cli.InputOption) ([]string, error) {
	var got []string
	err := cli.ForEachInput(in, args, func(name string, r io.Reader) error {
		data, readErr := io.ReadAll(r)
		if readErr != nil {
			return errors.Join(errors.New("read test input"), readErr)
		}
		got = append(got, name+"="+string(data))

		return nil
	}, opts...)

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

	s.Run("files are closed after reading", func() {
		var closed []string

		_, err := collect(streams("", false, files, &closed), []string{"a.txt", "b.txt"})

		s.Require().NoError(err)
		s.Equal([]string{"a.txt", "b.txt"}, closed)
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

	s.Run("an error of the callback stops the iteration", func() {
		var closed []string
		calls := 0
		boom := errors.New("boom")

		err := cli.ForEachInput(streams("", false, map[string]string{"a": "", "b": ""}, &closed), []string{"a", "b"},
			func(string, io.Reader) error {
				calls++

				return boom
			})

		s.Require().ErrorIs(err, boom)
		s.Equal(1, calls)
		s.Equal([]string{"a"}, closed, "the file is closed although the callback failed")
	})

	s.Run("a close error is reported", func() {
		closeErr := errors.New("close failed")
		withBadClose := cli.IO{Open: func(string) (io.ReadCloser, error) {
			return trackedFile{Reader: strings.NewReader(""), closed: &[]string{}, err: closeErr}, nil
		}}

		_, err := collect(withBadClose, []string{"a"})

		s.Require().ErrorIs(err, closeErr)
	})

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
		got, err := collect(streams("", false, files, nil), []string{"small"}, cli.WithMaxBytes(5))

		s.Require().NoError(err)
		s.Equal([]string{"small=12345"}, got)
	})

	s.Run("an input over the limit fails", func() {
		_, err := collect(streams("", false, files, nil), []string{"big"}, cli.WithMaxBytes(5))

		s.Require().ErrorIs(err, cli.ErrInputTooLarge)
		s.Contains(err.Error(), "big")
		s.Require().NotErrorIs(err, apperror.ErrUsage)
	})

	s.Run("standard input is limited as well", func() {
		_, err := collect(streams("123456", false, nil, nil), nil, cli.WithMaxBytes(5))

		s.Require().ErrorIs(err, cli.ErrInputTooLarge)
	})

	s.Run("the limit takes precedence over an error of the callback", func() {
		err := cli.ForEachInput(streams("", false, files, nil), []string{"big"},
			func(_ string, r io.Reader) error {
				if _, copyErr := io.Copy(io.Discard, r); copyErr != nil {
					return errors.Join(errors.New("drain input"), copyErr)
				}

				return errors.New("parse error")
			}, cli.WithMaxBytes(5))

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
