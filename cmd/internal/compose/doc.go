// Package compose is the composition root: the only place that creates components and connects them.
//
// It lives under cmd/internal, so only packages below cmd/ can import it. Nothing below internal/ can reach it.
//
// Every component has one exported factory function. A factory receives its configuration and dependencies as
// parameters, returns (T, error) where creation can fail, and keeps no state of its own: no package-level
// variables, no [sync.Once], no reading of flags or the environment. Configuration is loaded once by package config
// (cmd/internal/compose/config) in the Run functions and passed in as typed values; a factory maps it onto the plain
// options struct of its component, because components cannot import package config.
//
// Factories for the hexagonal layers go here as the project grows, named after what they create:
//
//	func UserAdapter(cfg config.UserStore) (*adapter.UserStore, error) // concrete adapter that implements a port
//	func UserDomain(reader port.UserReader) (*domain.UserService, error)
//	func APIRoutes(logger *slog.Logger, users *domain.UserService) (func(*http.ServeMux), error)
//	func UserCommands(streams cli.IO, logger *slog.Logger, svc *domain.UserService) []cli.Command
//
// The HTTP API is spec-first: one value implements the generated interface for every operation of the spec, and
// APIRoutes registers it once through handler.NewAPIHTTP. A domain component contributes its operations to that
// value (methods in a file like handler/user_http.go); it registers no routes of its own. UserCommands wraps
// handler.NewUserCommands and is appended in CLICommands. The handler types live in internal/handler; compose only
// constructs and wires them. Both Run functions build the adapters and the domain services eagerly: RunServer passes
// the routes to APIHandler, and RunCLI passes the services to CLICommands.
package compose
