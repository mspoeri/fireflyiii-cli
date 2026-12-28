package handler

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
)

// NewFireflyCommands returns one command per group of specs, which must be sorted by group. The arguments of a group
// are parsed before the commands exist: its command runs inv and ignores the raw arguments it receives.
func NewFireflyCommands(
	streams cli.IO, logger *slog.Logger, svc *domain.Firefly, specs []cli.OperationSpec, inv cli.Invocation,
) []cli.Command {
	var commands []cli.Command
	for i := range specs {
		group := specs[i].Group
		if len(commands) == 0 || commands[len(commands)-1].Name != group {
			commands = append(commands, cli.Command{Name: group, Summary: "Firefly III API: " + group})
		}
		command := &commands[len(commands)-1]
		command.Verbs = append(command.Verbs, specs[i].Verb)
		if group == inv.Group && specs[i].Verb == inv.Verb {
			run := &fireflyRun{streams: streams, logger: logger, svc: svc, spec: &specs[i], inv: inv}
			command.Run = func(ctx context.Context, _ []string) error { return run.run(ctx) }
		}
	}
	for i := range commands {
		if commands[i].Run == nil {
			group := commands[i].Name
			commands[i].Run = func(context.Context, []string) error { return cli.NoVerbError(group) }
		}
	}

	return commands
}

// fireflyRun is one run of an operation.
type fireflyRun struct {
	streams cli.IO
	logger  *slog.Logger
	svc     *domain.Firefly
	spec    *cli.OperationSpec
	inv     cli.Invocation
}

// run checks before it reads any input that the operation is allowed, and then the settings. Printing the fields of the
// body and a dry run send nothing: they are always allowed and need no settings.
func (r *fireflyRun) run(ctx context.Context) error {
	if r.inv.PrintFields {
		if _, err := fmt.Fprintln(r.streams.Out, r.spec.BodyShape); err != nil {
			return outputError(err)
		}

		return nil
	}
	if !r.inv.DryRun {
		if err := r.svc.Allow(r.spec.OperationID); err != nil {
			return readOnlyError(r.spec)
		}
		if err := r.svc.Check(); err != nil {
			return settingsError(err)
		}
	}
	r.logger.DebugContext(ctx, "run operation",
		slog.String("operation", r.spec.OperationID), slog.Bool("batch", r.inv.Batch),
		slog.Bool("dry_run", r.inv.DryRun))
	if r.inv.Batch {
		return r.batch(ctx)
	}

	return r.single(ctx)
}
