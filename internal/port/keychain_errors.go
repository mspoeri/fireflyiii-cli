package port

import "errors"

// Errors of the keychain of the system. After each of them there is no token. Their texts are part of the output of the
// CLI.
var (
	// ErrTokenNotStored marks an address for which the keychain has no token.
	ErrTokenNotStored = errors.New("the keychain has no token")
	// ErrKeychain marks a keychain that cannot be used, or that did not answer in time.
	ErrKeychain = errors.New("cannot use the keychain")
	// ErrInterrupted marks a wait for the keychain that the user has ended.
	ErrInterrupted = errors.New("interrupted while waiting for the keychain")
)
