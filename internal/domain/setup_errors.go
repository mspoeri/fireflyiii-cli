package domain

import "errors"

var (
	// ErrOtherToken marks a token that was not saved because the keychain has another one for the address, which the user
	// wants to keep. Nothing was changed.
	ErrOtherToken = errors.New("another token is stored for this address")
	// ErrTokenInFile comes with a [port.LeftFileError] whose file can contain the token.
	ErrTokenInFile = errors.New("it can contain the token")
)
