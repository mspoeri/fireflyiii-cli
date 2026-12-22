// Package cli implements the command dispatcher of cmd/firefly.
//
// Usage: firefly [global flags] <command> [command flags] [args]
//
// The dispatcher knows commands by name only. Flags, environment variables and the config file are resolved before
// the dispatcher runs; each command receives its settings as a typed options value through its constructor.
package cli

import (
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

const program = "firefly"

// Command is one subcommand of the CLI.
type Command struct {
	Name    string
	Summary string
	// Run executes the command with the arguments left over after flag parsing and the context passed to
	// [Dispatcher.Run]. The context carries no logger: a command that logs receives its [*log/slog.Logger] through
	// its constructor, see the factories in cmd/internal/compose.
	Run func(ctx context.Context, args []string) error
}

// Usage writes the flags of a command to w as a titled section with their environment variables and defaults, or
// nothing if the command has no flags. An empty command means the global flags.
type Usage func(w io.Writer, command string)

// Dispatcher runs commands by name and provides the help command.
type Dispatcher struct {
	stdout   io.Writer
	usage    Usage
	commands []Command
}

// New returns a Dispatcher for commands. The help command is added to them.
func New(stdout io.Writer, usage Usage, commands ...Command) *Dispatcher {
	d := &Dispatcher{stdout: stdout, usage: usage, commands: slices.Clone(commands)}
	d.commands = append(d.commands, Command{
		Name:    "help",
		Summary: "Show help for the CLI or for one command",
		Run:     d.runHelp,
	})

	return d
}

// Run runs the command called name with args. Invocation errors (no command, unknown command) match
// [apperror.ErrUsage].
func (d *Dispatcher) Run(ctx context.Context, name string, args []string) error {
	if name == "" {
		return fmt.Errorf("%w: no command given, see '%s help'", apperror.ErrUsage, program)
	}
	cmd, err := d.find(name)
	if err != nil {
		return err
	}

	return cmd.Run(ctx, args)
}

func (d *Dispatcher) find(name string) (Command, error) {
	for _, c := range d.commands {
		if c.Name == name {
			return c, nil
		}
	}

	return Command{}, fmt.Errorf("%w: unknown command %q, see '%s help'", apperror.ErrUsage, name, program)
}

func (d *Dispatcher) runHelp(_ context.Context, args []string) error {
	switch len(args) {
	case 0:
		d.printHelp()

		return nil
	case 1:
		cmd, err := d.find(args[0])
		if err != nil {
			return err
		}
		d.printCommandHelp(cmd)

		return nil
	default:
		return fmt.Errorf("%w: help takes at most one command name", apperror.ErrUsage)
	}
}

func (d *Dispatcher) printHelp() {
	fmt.Fprintf(d.stdout, "Usage: %s [global flags] <command> [command flags] [args]\n\nCommands:\n", program)
	for _, c := range d.commands {
		fmt.Fprintf(d.stdout, "  %-10s %s\n", c.Name, c.Summary)
	}
	d.usage(d.stdout, "")
	fmt.Fprintf(d.stdout, "\nRun '%s help <command>' for the flags of a command.\n", program)
}

func (d *Dispatcher) printCommandHelp(c Command) {
	fmt.Fprintf(d.stdout, "Usage: %s [global flags] %s [flags] [args]\n\n%s\n", program, c.Name, c.Summary)
	d.usage(d.stdout, c.Name)
}
