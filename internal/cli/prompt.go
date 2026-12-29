package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ErrCancelled is returned by a [Prompt] whose question the user has not answered: the context has ended, or Ctrl-C or
// Ctrl-D has ended the input.
var ErrCancelled = errors.New("cancelled")

// RawMode stops the terminal from showing and from interpreting what is typed. The returned function turns this back.
type RawMode func() (func() error, error)

// Prompt asks the user questions in a terminal.
//
// A read from a terminal cannot be stopped, so every question reads in a goroutine of its own and also waits for its
// context. After [ErrCancelled], that goroutine can still take a line from the terminal, so a program should then end.
type Prompt struct {
	in  io.Reader
	out io.Writer
	raw RawMode
}

// NewPrompt returns a Prompt that writes the questions to out and reads the answers from in. raw belongs to the
// terminal behind in.
func NewPrompt(in io.Reader, out io.Writer, raw RawMode) *Prompt {
	return &Prompt{in: in, out: out, raw: raw}
}

// Line shows question and returns the line that is typed, without white space around it. What is typed ahead stays in
// the terminal for the next question.
func (p *Prompt) Line(ctx context.Context, question string) (string, error) {
	fmt.Fprint(p.out, question)
	line, err := wait(ctx, func() (string, error) { return readLine(p.in) })
	if err != nil {
		fmt.Fprintln(p.out)

		return "", err
	}

	return strings.TrimSpace(line), nil
}

// Confirm shows question and tells whether the answer is yes. Any other answer is no, also an empty one.
func (p *Prompt) Confirm(ctx context.Context, question string) (bool, error) {
	line, err := p.Line(ctx, question+" [y/N] ")
	if err != nil {
		return false, err
	}

	return strings.EqualFold(line, "y") || strings.EqualFold(line, "yes"), nil
}

// wait returns what read returns, or [ErrCancelled] if ctx ends or read finds the end of the input.
func wait(ctx context.Context, read func() (string, error)) (string, error) {
	if ctx.Err() != nil {
		return "", ErrCancelled
	}
	type answer struct {
		text string
		err  error
	}
	answered := make(chan answer, 1) // so that a late answer does not block
	go func() {
		text, err := read()
		answered <- answer{text: text, err: err}
	}()
	select {
	case got := <-answered:
		if errors.Is(got.err, io.EOF) {
			return "", ErrCancelled
		}

		return got.text, got.err
	case <-ctx.Done():
		return "", ErrCancelled
	}
}

// readLine reads up to the next line break, one byte at a time: a buffer would swallow what follows.
func readLine(r io.Reader) (string, error) {
	var line []byte
	for {
		next, err := readByte(r)
		if err != nil {
			return "", err
		}
		if next == '\n' {
			return string(line), nil
		}
		line = append(line, next)
	}
}

func readByte(r io.Reader) (byte, error) {
	next := make([]byte, 1)
	if _, err := io.ReadFull(r, next); err != nil {
		return 0, fmt.Errorf("read answer: %w", err)
	}

	return next[0], nil
}
