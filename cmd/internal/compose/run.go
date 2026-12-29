package compose

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"slices"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
)

// CLIProcess holds the process-level inputs of RunCLI. cmd/ff3 fills it from the real process; tests fill it with
// fakes.
type CLIProcess struct {
	Args      []string
	LookupEnv config.LookupEnv
	ReadFile  config.ReadFile
	Lstat     config.Lstat
	// OpenFile opens the files named as command arguments, and StatFile describes them. Stdin is the standard input of
	// the process and StdinIsTerminal reports that it is an interactive terminal.
	OpenFile        func(name string) (io.ReadCloser, error)
	StatFile        func(name string) (fs.FileInfo, error)
	Stdin           io.Reader
	StdinIsTerminal bool
	Stdout          io.Writer
	Stderr          io.Writer
}

// RunCLI loads the configuration once, creates the adapter, the service and the commands, and runs the
// command named on the command line.
func RunCLI(ctx context.Context, p CLIProcess) error {
	cfg, err := config.LoadCLI(p.Args, config.Sources{LookupEnv: p.LookupEnv, ReadFile: p.ReadFile, Lstat: p.Lstat})
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	logger, err := Logger(p.Stderr, cfg.Logging)
	if err != nil {
		return err
	}

	logger.DebugContext(ctx, "run command", slog.String("command", cfg.Command))

	svc := FireflyDomain(FireflyAdapter(logger, cfg.Firefly), cfg.Firefly)
	specs := slices.Concat(handler.FireflySpecs(svc.Operations()), handler.ToolSpecs())
	// The flags of an operation are known only now, because they come from the operations of the service.
	inv, err := config.LoadOperation(cfg.Command, cfg.Args, specs)
	switch {
	case errors.Is(err, flag.ErrHelp):
		cfg.Command, cfg.Args = cli.HelpCommand, []string{inv.Group, inv.Verb}
	case err != nil:
		return err
	default: // run the command
	}

	streams := cli.IO{
		In: p.Stdin, Out: p.Stdout, Err: p.Stderr, InIsTerminal: p.StdinIsTerminal, Open: p.OpenFile, Stat: p.StatFile,
	}
	commands := CLICommands(streams, &cfg, FireflyCommands(streams, logger, svc, specs, inv))

	return cli.New(p.Stdout, config.CLIUsage(specs), commands...).Run(ctx, cfg.Command, cfg.Args)
}
