// Package adapter holds implementations of the interfaces in package port (databases, HTTP clients, queues).
//
// Adapters depend on package port and external libraries. They are instantiated by factories in
// cmd/internal/compose and injected into the domain, so the domain never imports them.
package adapter
