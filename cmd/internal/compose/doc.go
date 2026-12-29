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
// The factories of the hexagonal layers are named after what they create: [FireflyAdapter] returns a concrete adapter
// that implements a port, [FireflyDomain] the service on top of it and [FireflyCommands] the commands of the service,
// which [CLICommands] appends to the others. The handler types live in internal/handler; compose only constructs and
// wires them. [RunCLI] builds the adapters and the domain services eagerly.
//
// The flags of the Firefly III commands come from the operations of the adapter, which need no settings. So RunCLI
// parses the command line first, with config.LoadOperation, and then reads a token in the keychain, with
// config.LoadToken. The adapter is created last and gets a plain token.
package compose
