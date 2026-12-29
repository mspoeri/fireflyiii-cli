package port

import "context"

// Keychain holds one token for each address of Firefly III outside the config file.
type Keychain interface {
	// Token returns the token for address, or [ErrTokenNotStored]. An address that cannot have one gives [ErrURLEmpty]
	// or [ErrURLInvalid]. The other errors are [ErrKeychain] and [ErrInterrupted].
	Token(ctx context.Context, address string) (string, error)
	// Store saves the token for address in place of another one. It returns nil only if the token is there afterwards.
	// Besides the errors of Token, it returns [ErrMaybeStored], which leaves open whether the token is there or will be;
	// after any other error, nothing has changed.
	Store(ctx context.Context, address, token string) error
}
