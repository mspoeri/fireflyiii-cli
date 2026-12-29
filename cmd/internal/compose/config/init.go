package config

import (
	"errors"
	"flag"
	"fmt"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config/internal"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

// loadInit parses the arguments of the init command and finds the place of the config file. cfg.Init.Path is the value
// of --config when it is called. A request for help turns cfg into the help command for the init command.
func loadInit(cfg *CLIConfig, src Sources) error {
	rest, err := parseInit(cfg.Args, &cfg.Init.DryRun)
	switch {
	case errors.Is(err, flag.ErrHelp):
		cfg.Command, cfg.Args = helpCommand, []string{commandInit}

		return nil
	case err != nil:
		return err
	case len(rest) > 0:
		// The argument is not repeated, because it can be the token.
		return fmt.Errorf("%w: %s takes no arguments, see '%s help %s'", apperror.ErrUsage, commandInit, programCLI,
			commandInit)
	}
	cfg.Args = nil
	cfg.Init.NamedByFlag = cfg.Init.Path != ""
	cfg.Init.Path = namedPath(cfg.Init.Path, src.LookupEnv)
	if cfg.Init.Path == "" {
		cfg.Init.Path = defaultPath(src.LookupEnv)
	}
	for _, name := range []string{internal.EnvURL, internal.EnvToken} {
		if value, _ := src.LookupEnv(name); value != "" {
			cfg.Init.Overrides = append(cfg.Init.Overrides, name)
		}
	}

	return nil
}

// parseInit parses the flags of the init command and returns the arguments behind them. --dry-run is no setting, as for
// the operations: a forgotten variable would silently turn it on.
func parseInit(args []string, dryRun *bool) ([]string, error) {
	defs := map[string]flagDef{dryRunFlag: {isSwitch: true, set: func(given givenFlag) error {
		if err := internal.Parse(given.value, dryRun); err != nil {
			return valueError(given, err)
		}

		return nil
	}}}
	for _, name := range GlobalFlags() {
		defs[name] = flagDef{isSwitch: true, set: func(given givenFlag) error {
			return fmt.Errorf("%w: %s: unexpected argument %q; global flags go before the command, see '%s help'",
				apperror.ErrUsage, commandInit, cli.ShownArg(given.last), programCLI)
		}}
	}
	rest, _, err := takeFlags(defs, args)

	return rest, err
}
