package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"syscall"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

// stdinName is the input argument that stands for standard input, as in cat.
const stdinName = "-"

// errNotOpened stands for an error whose text can show a secret.
var errNotOpened = errors.New("cannot be opened")

// ErrInputTooLarge is returned when an input exceeds the limit set with WithMaxBytes.
var ErrInputTooLarge = errors.New("input too large")

// IO holds the streams of a command. cmd/ff3 fills it from the process, tests fill it with fakes.
//
// Output belongs on Out. Err is for diagnostics and the logger; a command never writes results to it and never
// writes log lines to Out, so that the output of a command can be piped.
type IO struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
	// InIsTerminal reports that In is an interactive terminal; reading it would block until a person types.
	InIsTerminal bool
	// Open opens a file by name. It is injected like the other process inputs so that tests need no file system.
	Open func(name string) (io.ReadCloser, error)
	// Stat describes a file by name without opening it.
	Stat func(name string) (fs.FileInfo, error)
}

// InputOption customizes ForEachInput.
type InputOption func(*inputOptions)

type inputOptions struct {
	maxBytes int64
}

// WithMaxBytes limits the size of every single input; an input that is larger fails with ErrInputTooLarge, which
// takes precedence over an error of the callback. The callback sees at most one byte more than the limit. Use it for
// commands that hold a whole input in memory, such as parsers of a complete document. Streaming commands that read
// their input in blocks need no limit.
func WithMaxBytes(n int64) InputOption {
	return func(o *inputOptions) { o.maxBytes = n }
}

// ForEachInput calls fn once per input of a command, in order, like cat: the files named by args, standard input for
// the argument "-", and standard input alone if there are no arguments. name is the argument ("-" for standard
// input). The reader is valid during the call only.
//
// All arguments are checked before the first call of fn, so that a wrong name does not stop a command halfway: a file
// must exist, be readable and not be a directory. Every file is opened only when it is its turn, because a pipe can
// wait for the one before it, and a process cannot hold any number of open files. If a file fails the check, or if
// standard input would be read but is an interactive terminal, ForEachInput fails before it reads anything. The errors
// for the terminal and for an empty name match [apperror.ErrUsage]. An error returned by fn stops the iteration and is
// returned with the input name.
func ForEachInput(streams IO, args []string, fn func(name string, r io.Reader) error, opts ...InputOption) error {
	var options inputOptions
	for _, opt := range opts {
		opt(&options)
	}
	if len(args) == 0 {
		args = []string{stdinName}
	}
	if slices.Contains(args, stdinName) && streams.InIsTerminal {
		return fmt.Errorf("%w: no input: standard input is a terminal; pipe data in or pass file names",
			apperror.ErrUsage)
	}

	for _, name := range args {
		if err := checkInput(streams, name); err != nil {
			return err
		}
	}
	for _, name := range args {
		if err := readInput(streams, name, fn, options); err != nil {
			return err
		}
	}

	return nil
}

// checkInput returns the error that reading the input would give, as far as it can be known without waiting for data.
func checkInput(streams IO, name string) error {
	switch {
	case name == stdinName && streams.In == nil:
		return fmt.Errorf("%w: no standard input available", apperror.ErrUsage)
	case name == stdinName:
		return nil
	case name == "":
		return fmt.Errorf("%w: a file name is empty", apperror.ErrUsage)
	case streams.Open == nil || streams.Stat == nil:
		return fmt.Errorf("%w: reading files is not available, got %q", apperror.ErrUsage, ShownArg(name))
	default:
		return checkFile(streams, name)
	}
}

// checkFile opens and closes a regular file, which shows a missing permission. A file that Stat does not find is opened
// too, for the error. Opening a pipe would wait for its writer, and closing it would end the writer.
func checkFile(streams IO, name string) error {
	info, err := streams.Stat(name)
	if err == nil && info.IsDir() {
		return openError(name, &fs.PathError{Op: "read", Path: name, Err: syscall.EISDIR})
	}
	if err == nil && !info.Mode().IsRegular() {
		return nil
	}
	f, err := streams.Open(name)
	if err != nil {
		return openError(name, err)
	}

	return closeInput(name, f)
}

// openError returns the error for an input that cannot be read. If name is a flag, it is one behind "--", and err
// shows its value, which can be a secret. Then only the reason is kept.
func openError(name string, err error) error {
	shown := ShownArg(name)
	if shown == name {
		return err
	}
	reason := errNotOpened
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		reason = pathErr.Err
	}

	return fmt.Errorf("open input: open %s: %w", shown, reason)
}

// readInput passes an input that checkInput has accepted to fn.
func readInput(streams IO, name string, fn func(string, io.Reader) error, options inputOptions) error {
	if name == stdinName {
		return consume(name, streams.In, fn, options)
	}
	f, err := streams.Open(name)
	if err != nil {
		return openError(name, err)
	}
	readErr := consume(name, f, fn, options)
	if closeErr := closeInput(name, f); closeErr != nil {
		return errors.Join(readErr, closeErr)
	}

	return readErr
}

func closeInput(name string, f io.Closer) error {
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", ShownArg(name), err)
	}

	return nil
}

// consume passes the input to fn, limited if the options ask for it.
func consume(name string, r io.Reader, fn func(string, io.Reader) error, options inputOptions) error {
	// Reading one byte more than allowed is enough to detect an input that is too large.
	limited := &io.LimitedReader{R: r, N: options.maxBytes + 1}
	if options.maxBytes > 0 {
		r = limited
	}
	fnErr := fn(name, r)
	if options.maxBytes > 0 && limited.N <= 0 {
		return fmt.Errorf("read %s: %w (limit %d bytes)", name, ErrInputTooLarge, options.maxBytes)
	}
	if fnErr != nil {
		return fmt.Errorf("read %s: %w", name, fnErr)
	}

	return nil
}
