package port

import "context"

// Keychain holds one token for each address of Firefly III outside the config file.
type Keychain interface {
	// Token returns the token for address, or [ErrTokenNotStored]. An address that cannot have one gives [ErrURLEmpty]
	// or [ErrURLInvalid]. The other errors are [ErrKeychain] and [ErrInterrupted].
	Token(ctx context.Context, address string) (string, error)
}
