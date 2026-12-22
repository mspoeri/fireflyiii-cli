package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

// stdinName is the input argument that stands for standard input, as in cat.
const stdinName = "-"

// ErrInputTooLarge is returned when an input exceeds the limit set with WithMaxBytes.
var ErrInputTooLarge = errors.New("input too large")

// IO holds the streams of a command. cmd/firefly fills it from the process, tests fill it with fakes.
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
}

// InputOption customizes ForEachInput.
type InputOption func(*inputOptions)

type inputOptions struct {
	maxBytes int64
}

// WithMaxBytes limits the size of every single input; an input that is larger fails with ErrInputTooLarge, which
// takes precedence over an error of the callback. The callback sees at most one byte more than the limit. Use it for
// commands that hold a whole input in memory, such as parsers of a complete document. Streaming commands need no
// limit: the example command lines reads its input in blocks and does not use this option.
func WithMaxBytes(n int64) InputOption {
	return func(o *inputOptions) { o.maxBytes = n }
}

// ForEachInput calls fn once per input of a command, in order, like cat: the files named by args, standard input for
// the argument "-", and standard input alone if there are no arguments. name is the argument ("-" for standard
// input). The reader is valid during the call only.
//
// If standard input would be read but is an interactive terminal, ForEachInput fails with an error that matches
// [apperror.ErrUsage] before it reads anything, instead of waiting for input. A file that cannot be opened and an
// error returned by fn stop the iteration and are returned with the input name.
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
		if err := readInput(streams, name, fn, options); err != nil {
			return err
		}
	}

	return nil
}

func readInput(streams IO, name string, fn func(string, io.Reader) error, options inputOptions) error {
	r, closeInput, err := openInput(streams, name)
	if err != nil {
		return err
	}
	readErr := consume(name, r, fn, options)
	if closeErr := closeInput(); closeErr != nil {
		return errors.Join(readErr, fmt.Errorf("close %s: %w", name, closeErr))
	}

	return readErr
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

// openInput returns the reader of an input and the function that closes it.
func openInput(streams IO, name string) (io.Reader, func() error, error) {
	noClose := func() error { return nil }
	if name == stdinName {
		if streams.In == nil {
			return nil, noClose, fmt.Errorf("%w: no standard input available", apperror.ErrUsage)
		}

		return streams.In, noClose, nil
	}
	if streams.Open == nil {
		return nil, noClose, fmt.Errorf("%w: reading files is not available, got %q", apperror.ErrUsage, name)
	}
	f, err := streams.Open(name)
	if err != nil {
		return nil, noClose, err
	}

	return f, f.Close, nil
}
