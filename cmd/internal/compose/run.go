package compose

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/server"
)

// ServerProcess holds the process-level inputs of RunServer. cmd/server fills it from the real process; tests fill
// it with fakes.
type ServerProcess struct {
	Args      []string
	LookupEnv config.LookupEnv
	ReadFile  config.ReadFile
	Stdout    io.Writer
	Stderr    io.Writer
	// OnListening, if set, is called once both listeners are open, with their addresses. Tests use it to learn the
	// ports chosen for ":0" addresses.
	OnListening func(api, internal net.Addr)
}

// RunServer loads the configuration once, creates all components and serves until ctx is canceled or a listener
// fails.
func RunServer(ctx context.Context, p ServerProcess) error {
	cfg, err := config.LoadServer(p.Args, config.Sources{LookupEnv: p.LookupEnv, ReadFile: p.ReadFile})
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			config.WriteServerUsage(p.Stdout)

			return nil
		}

		return fmt.Errorf("load configuration: %w", err)
	}

	logger, err := Logger(p.Stderr, cfg.Logging)
	if err != nil {
		return err
	}
	metrics, err := Metrics()
	if err != nil {
		return err
	}
	readiness := &server.Readiness{}
	// Adapter and domain factories are created here; their services go into the one value that implements the API.
	greetingRoutes, err := GreetingRoutes(logger)
	if err != nil {
		return err
	}
	apiHandler := APIHandler(logger, metrics, readiness, greetingRoutes)
	srv, err := Servers(cfg.Server, logger, readiness, apiHandler, InternalHandler(metrics))
	if err != nil {
		return err
	}

	apiLn, internalLn, err := listen(ctx, cfg.Server)
	if err != nil {
		return err
	}
	if p.OnListening != nil {
		p.OnListening(apiLn.Addr(), internalLn.Addr())
	}

	return srv.Serve(ctx, apiLn, internalLn)
}

func listen(ctx context.Context, cfg config.Server) (net.Listener, net.Listener, error) {
	var lc net.ListenConfig
	api, err := lc.Listen(ctx, "tcp", cfg.APIAddr)
	if err != nil {
		return nil, nil, fmt.Errorf("listen api: %w", err)
	}
	internal, err := lc.Listen(ctx, "tcp", cfg.InternalAddr)
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("listen internal: %w", err), api.Close())
	}

	return api, internal, nil
}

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

	streams := cli.IO{In: p.Stdin, Out: p.Stdout, Err: p.Stderr, InIsTerminal: p.StdinIsTerminal, Open: p.OpenFile}
	dispatcher := cli.New(p.Stdout, config.WriteCLIUsage, CLICommands(streams, logger, cfg)...)

	return dispatcher.Run(ctx, cfg.Command, cfg.Args)
}
