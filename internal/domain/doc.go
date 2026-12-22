// Package domain holds the business logic.
//
// The domain may import the standard library and package port, nothing else: depguard enforces an allow list for
// non-test files. To allow another library, add it to the allow list of the "domain-allow" rule in .golangci.yaml.
// Test files may use test libraries; they are still denied adapters, handlers and the HTTP or CLI layers.
package domain
