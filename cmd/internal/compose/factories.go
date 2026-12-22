package compose

import (
	"fmt"
	"io"
	"log/slog"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/logging"
)

// Logger creates the process logger writing to w.
func Logger(w io.Writer, cfg config.Logging) (*slog.Logger, error) {
	logger, err := logging.New(w, logging.Options{Level: cfg.Level, Format: cfg.Format})
	if err != nil {
		return nil, fmt.Errorf("create logger: %w", err)
	}

	return logger, nil
}

// CLICommands creates the command set of the CLI from the effective configuration. Add new commands here.
func CLICommands(streams cli.IO, cfg config.CLIConfig) []cli.Command {
	return []cli.Command{
		cli.NewVersionCommand(streams, cli.VersionOptions{Short: cfg.Version.Short}),
	}
}
