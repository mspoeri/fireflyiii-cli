// Package handler holds the driving adapters of the domain components: the CLI commands.
//
// A handler translates an incoming command line into calls on the domain and the result back into output.
//
// CLI commands are one file per component, for example user_cli.go with NewUserCommands(streams, logger, svc, opts),
// which returns []cli.Command.
//
// It may import internal/domain, internal/port and internal/cli (for the Command type), and it must not import
// internal/adapter. Options arrive as plain structs that a factory in cmd/internal/compose fills from the effective
// configuration; a handler never reads flags, environment variables or the config file.
package handler
