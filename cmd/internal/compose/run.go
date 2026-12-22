package compose

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

// CLIProcess holds the process-level inputs of RunCLI. cmd/firefly fills it from the real process; tests fill it with
// fakes.
type CLIProcess struct {
	Args      []string
	LookupEnv config.LookupEnv
	ReadFile  config.ReadFile
	// OpenFile opens the files named as command arguments; Stdin is the standard input of the process and
	// StdinIsTerminal reports that it is an interactive terminal.
	OpenFile        func(name string) (io.ReadCloser, error)
	Stdin           io.Reader
	StdinIsTerminal bool
	Stdout          io.Writer
	Stderr          io.Writer
}

// RunCLI loads the configuration once, creates the commands and runs the one named on the command line.
func RunCLI(ctx context.Context, p CLIProcess) error {
	cfg, err := config.LoadCLI(p.Args, config.Sources{LookupEnv: p.LookupEnv, ReadFile: p.ReadFile})
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	logger, err := Logger(p.Stderr, cfg.Logging)
	if err != nil {
		return err
	}

	logger.DebugContext(ctx, "run command", slog.String("command", cfg.Command))

	streams := cli.IO{In: p.Stdin, Out: p.Stdout, Err: p.Stderr, InIsTerminal: p.StdinIsTerminal, Open: p.OpenFile}
	dispatcher := cli.New(p.Stdout, config.WriteCLIUsage, CLICommands(streams, cfg)...)

	return dispatcher.Run(ctx, cfg.Command, cfg.Args)
}
