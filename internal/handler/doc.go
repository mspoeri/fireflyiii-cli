// Package handler holds the driving adapters of the domain components: HTTP handlers and CLI commands.
//
// A handler translates an incoming call (an HTTP request or a command line) into calls on the domain and the result
// back into a response or output.
//
// The HTTP API is spec-first (api/openapi.yaml). One value implements the generated interface for all operations
// and NewAPIHTTP registers it once on the API mux with request validation; a component adds its operations as
// methods in a file such as user_http.go and registers no routes of its own. CLI commands are one file per
// component, for example user_cli.go with NewUserCommands(streams, logger, svc, opts), which returns []cli.Command.
//
// It may import internal/domain, internal/port and internal/cli (for the Command type), and it must not import
// internal/adapter. Options arrive as plain structs that a factory in cmd/internal/compose fills from the effective
// configuration; a handler never reads flags, environment variables or the config file.
package handler
