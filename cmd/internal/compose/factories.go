package compose

import (
	"fmt"
	"io"
	"log/slog"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly"
	"github.com/mspoeri/fireflyiii-cli/internal/adapter/keychain"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
	"github.com/mspoeri/fireflyiii-cli/internal/licenses"
	"github.com/mspoeri/fireflyiii-cli/internal/logging"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// envSessionBus is the variable of the system with the address of the D-Bus session bus. It is no setting of ff3.
const envSessionBus = "DBUS_SESSION_BUS_ADDRESS"

// Logger creates the process logger writing to w.
func Logger(w io.Writer, cfg config.Logging) (*slog.Logger, error) {
	logger, err := logging.New(w, logging.Options{Level: cfg.Level, Format: cfg.Format})
	if err != nil {
		return nil, fmt.Errorf("create logger: %w", err)
	}

	return logger, nil
}

// KeychainAdapter creates the keychain of the user. It opens nothing.
func KeychainAdapter(p *CLIProcess) *keychain.Keychain {
	bus, _ := p.LookupEnv(envSessionBus)

	return keychain.New(&keychain.Options{
		Get: p.GetSecret, Set: p.SetSecret, RuntimeDir: p.RuntimeDir, SessionBus: bus, StatFile: p.StatFile,
	})
}

// FireflyAdapter creates the client of the Firefly III API. It cannot fail: unusable settings are reported when a
// command needs them.
func FireflyAdapter(logger *slog.Logger, cfg config.Firefly) *firefly.API {
	return firefly.New(logger, firefly.Options{URL: cfg.URL, Token: cfg.Token, Timeout: cfg.Timeout})
}

// FireflyDomain creates the service on top of the Firefly III API.
func FireflyDomain(api port.FireflyAPI, cfg config.Firefly) *domain.Firefly {
	return domain.NewFirefly(api, domain.FireflyOptions{ReadOnly: cfg.ReadOnly})
}

// FireflyCommands creates the command groups of the Firefly III API and the group tools. inv is the parsed command line
// of the group to run, empty if the command is no group.
func FireflyCommands(
	streams cli.IO, logger *slog.Logger, svc *domain.Firefly, specs []cli.OperationSpec, inv cli.Invocation,
) []cli.Command {
	return handler.NewFireflyCommands(streams, logger, svc, specs, inv)
}

// CLICommands creates the command set of the CLI: the commands without a domain component, set up from the effective
// configuration, and the given command groups. Add new commands here.
func CLICommands(streams cli.IO, cfg *config.CLIConfig, groups []cli.Command) []cli.Command {
	return append([]cli.Command{
		cli.NewVersionCommand(streams, cli.VersionOptions{Short: cfg.Version.Short}),
		cli.NewLicensesCommand(streams, cli.LicensesOptions{
			Notice: licenses.Notice, License: licenses.License, ThirdParty: licenses.ThirdParty,
		}),
	}, groups...)
}
