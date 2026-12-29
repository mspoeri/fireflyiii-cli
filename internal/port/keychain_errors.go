package port

import "errors"

// Errors of the keychain of the system. Their texts are part of the output of the CLI.
var (
	// ErrTokenNotStored marks an address for which the keychain has no token.
	ErrTokenNotStored = errors.New("the keychain has no token")
	// ErrKeychain marks a keychain that cannot be used, or that did not answer in time, see [KeychainError].
	ErrKeychain = errors.New("cannot use the keychain")
	// ErrMaybeStored marks an attempt to store a token whose end nobody knows: the keychain cannot be stopped, so the
	// token can still appear in it.
	ErrMaybeStored = errors.New("the keychain may have stored the token")
	// ErrInterrupted marks a wait for the keychain that the user has ended.
	ErrInterrupted = errors.New("interrupted while waiting for the keychain")
)

// KeychainError holds the cause of [ErrKeychain]. It matches both.
type KeychainError struct {
	Cause error
}

// Error returns the cause after the text of [ErrKeychain].
func (e *KeychainError) Error() string { return ErrKeychain.Error() + ": " + e.Cause.Error() }

// Unwrap returns [ErrKeychain] and the cause.
func (e *KeychainError) Unwrap() []error { return []error{ErrKeychain, e.Cause} }
