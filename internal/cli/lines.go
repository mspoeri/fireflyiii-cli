package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
)

// NewLinesCommand returns the lines command: it prints the number of lines of the files named by its arguments, or of
// standard input. It is an example of a command that reads input with ForEachInput and can be deleted.
func NewLinesCommand(streams IO, logger *slog.Logger) Command {
	return Command{
		Name:    "lines",
		Summary: "Count the lines of the given files, or of standard input",
		Run: func(ctx context.Context, args []string) error {
			total := 0
			err := ForEachInput(streams, args, func(name string, r io.Reader) error {
				n, err := countLines(r)
				if err != nil {
					return err
				}
				logger.DebugContext(ctx, "counted lines", "input", name, "lines", n)
				total += n

				return nil
			})
			if err != nil {
				return err
			}
			fmt.Fprintln(streams.Out, total)

			return nil
		},
	}
}

// lineCounter counts the lines written to it; a last line without a newline counts as a line.
type lineCounter struct {
	lines int
	last  byte
	seen  bool
}

func (c *lineCounter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	c.lines += bytes.Count(p, []byte{'\n'})
	c.last = p[len(p)-1]
	c.seen = true

	return len(p), nil
}

func (c *lineCounter) total() int {
	if c.seen && c.last != '\n' {
		return c.lines + 1
	}

	return c.lines
}

func countLines(r io.Reader) (int, error) {
	var c lineCounter
	if _, err := io.Copy(&c, r); err != nil {
		return 0, fmt.Errorf("count lines: %w", err)
	}

	return c.total(), nil
}
