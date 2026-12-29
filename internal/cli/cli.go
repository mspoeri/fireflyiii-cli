// Package cli implements the command dispatcher of cmd/ff3.
//
// Usage: ff3 [global flags] <command> [command flags] [args]
//
// A command can be a group of verbs: ff3 [global flags] <group> <verb> [flags] [args].
//
// The dispatcher knows commands by name only. Flags, environment variables and the config file are resolved before
// the dispatcher runs; each command receives its settings as a typed options value through its constructor.
package cli

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

const program = "ff3"

// HelpCommand is the name of the help command, which every [Dispatcher] has.
const HelpCommand = "help"

// Command is one subcommand of the CLI.
type Command struct {
	Name    string
	Summary string
	// Args is what the help shows behind the name of a command without verbs: its flags and arguments, if it has any.
	Args string
	// Verbs are the verbs of a command group. The help command knows them; the group's Run handles its verb itself.
	Verbs []string
	// Run executes the command with the arguments left over after flag parsing and the context passed to
	// [Dispatcher.Run]. The context carries no logger: a command that logs receives its [*log/slog.Logger] through
	// its constructor, see the factories in cmd/internal/compose.
	Run func(ctx context.Context, args []string) error
}

// Usage writes the details of the help to w: for a command its flags as a titled section with their environment
// variables and defaults, for a command group its verbs, and nothing if there is neither. An empty command means the
// global flags. With a verb of a command group, it writes the whole help of that verb.
type Usage func(w io.Writer, command, verb string)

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
		Name:    HelpCommand,
		Args:    "[<command> [<verb>]]",
		Summary: "Show help for the CLI, a command or a verb of a command",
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

	return Command{}, fmt.Errorf("%w: unknown command %q, see '%s help'", apperror.ErrUsage, ShownArg(name), program)
}

func (d *Dispatcher) runHelp(_ context.Context, args []string) error {
	if len(args) == 0 {
		d.printHelp()

		return nil
	}
	cmd, err := d.find(args[0])
	if err != nil {
		return err
	}
	switch rest := args[1:]; {
	case len(rest) == 0:
		d.printCommandHelp(cmd)

		return nil
	case len(rest) > 1 || len(cmd.Verbs) == 0:
		return fmt.Errorf("%w: help takes at most a command and one of its verbs", apperror.ErrUsage)
	case !slices.Contains(cmd.Verbs, rest[0]):
		return UnknownVerbError(cmd.Name, rest[0])
	default:
		d.usage(d.stdout, cmd.Name, rest[0])

		return nil
	}
}

// NoVerbError returns the usage error for a command group without a verb.
func NoVerbError(group string) error {
	return fmt.Errorf("%w: no command given, see '%s help %s'", apperror.ErrUsage, program, group)
}

// UnknownVerbError returns the usage error for a verb the command group does not have.
func UnknownVerbError(group, verb string) error {
	return fmt.Errorf("%w: unknown command %q, see '%s help %s'", apperror.ErrUsage, group+" "+ShownArg(verb), program,
		group)
}

// ShownArg returns the command-line argument arg as error messages show it: a flag in the wrong place without its
// value, which can be a secret, as in --token=<token>. Quotes, or a variable in zsh, put white space in place of the
// "=".
func ShownArg(arg string) string {
	flag := strings.TrimLeftFunc(arg, unicode.IsSpace)
	if !strings.HasPrefix(flag, "-") {
		return arg
	}
	end := strings.IndexFunc(flag, func(r rune) bool { return r == '=' || unicode.IsSpace(r) })
	switch {
	case end < 0:
		return flag
	case flag[end] == '=':
		return flag[:end+1]
	default:
		return flag[:end]
	}
}

func (d *Dispatcher) printHelp() {
	fmt.Fprintf(d.stdout, "Usage: %s [global flags] <command> [command flags] [args]\n\nCommands:\n", program)
	width := 0
	for _, c := range d.commands {
		width = max(width, len(c.Name))
	}
	for _, c := range d.commands {
		fmt.Fprintf(d.stdout, "  %-*s %s\n", width, c.Name, c.Summary)
	}
	d.usage(d.stdout, "", "")
	fmt.Fprintf(d.stdout, "\nRun '%s help <command>' for the flags or verbs of a command.\n", program)
}

func (d *Dispatcher) printCommandHelp(c Command) {
	synopsis := c.Name
	if len(c.Verbs) > 0 {
		synopsis += " <verb> [flags] [args]"
	} else if c.Args != "" {
		synopsis += " " + c.Args
	}
	fmt.Fprintf(d.stdout, "Usage: %s [global flags] %s\n\n%s\n", program, synopsis, c.Summary)
	d.usage(d.stdout, c.Name, "")
	if len(c.Verbs) > 0 {
		fmt.Fprintf(d.stdout, "\nRun '%s help %s <verb>' for the flags of a verb.\n", program, c.Name)
	}
}
