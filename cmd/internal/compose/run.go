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
	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly"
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
	// HideInput belongs to the terminal behind Stdin, and StderrIsTerminal reports that questions on Stderr can be seen.
	HideInput        cli.RawMode
	StderrIsTerminal bool
	// GetSecret reads an entry of the keychain, and SetSecret writes one. RuntimeDir is the directory in which the session
	// bus of the user can be, through which both reach the keychain; it is empty on a system whose keychain needs no bus.
	GetSecret  func(service, account string) (string, error)
	SetSecret  func(service, account, secret string) error
	RuntimeDir string
	Stdout     io.Writer
	Stderr     io.Writer
}

// RunCLI loads the configuration once, creates the adapters, the service and the commands, and runs the
// command named on the command line. A token in the keychain is a part of the configuration.
func RunCLI(ctx context.Context, p *CLIProcess) error {
	cfg, err := config.LoadCLI(p.Args, config.Sources{LookupEnv: p.LookupEnv, ReadFile: p.ReadFile, Lstat: p.Lstat})
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	logger, err := Logger(p.Stderr, cfg.Logging)
	if err != nil {
		return err
	}

	logger.DebugContext(ctx, "run command", slog.String("command", cfg.Command))

	keychain := KeychainAdapter(p)
	specs := slices.Concat(handler.FireflySpecs(firefly.Operations()), handler.ToolSpecs())
	inv, err := config.LoadOperation(cfg.Command, cfg.Args, specs)
	switch {
	case errors.Is(err, flag.ErrHelp):
		cfg.Command, cfg.Args = cli.HelpCommand, []string{inv.Group, inv.Verb}
	case err != nil:
		return err
	case inv.Group != "": // a command of Firefly III
		err = config.LoadToken(ctx, &cfg, keychain)
		if err != nil {
			return err
		}
	default: // a command that needs no token
	}
	svc := FireflyDomain(FireflyAdapter(logger, cfg.Firefly), cfg.Firefly)

	streams := cli.IO{
		In: p.Stdin, Out: p.Stdout, Err: p.Stderr, InIsTerminal: p.StdinIsTerminal, Open: p.OpenFile, Stat: p.StatFile,
	}
	setup := SetupDomain(keychain, ConfigWriterAdapter(cfg.Init.Path), TesterAdapter(logger, cfg.Firefly))
	prompt := cli.NewPrompt(p.Stdin, p.Stderr, p.HideInput)
	commands := CLICommands(streams, &cfg, append(
		[]cli.Command{InitCommand(streams, prompt, p.StdinIsTerminal && p.StderrIsTerminal, setup, &cfg)},
		FireflyCommands(streams, logger, svc, specs, inv)...))

	return cli.New(p.Stdout, config.CLIUsage(specs), commands...).Run(ctx, cfg.Command, cfg.Args)
}
