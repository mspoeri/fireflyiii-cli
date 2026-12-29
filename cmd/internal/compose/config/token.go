package config

import (
	"context"
	"errors"
	"fmt"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config/internal"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// LoadToken gets the token for the address in effect from keychain if the setting token says that it is there. Call
// it only for a command of Firefly III whose command line is right, because the system can ask the user for a password.
// An interruption is no wrong setting, so its error stays as it is.
func LoadToken(ctx context.Context, cfg *CLIConfig, keychain port.Keychain) error {
	if !cfg.Firefly.TokenInKeychain {
		return nil
	}
	token, err := keychain.Token(ctx, cfg.Firefly.URL)
	switch {
	case errors.Is(err, port.ErrInterrupted):
		return err
	case err != nil:
		return fmt.Errorf("%w: %w; %s", apperror.ErrConfig, err, keychainHint(err))
	}
	cfg.Firefly.Token, cfg.Firefly.TokenInKeychain = token, false

	return nil
}

// keychainHint returns the way out of an error of the keychain.
func keychainHint(err error) string {
	switch {
	case errors.Is(err, port.ErrURLEmpty):
		return "run 'ff3 init', or set " + internal.EnvURL + " or --url"
	case errors.Is(err, port.ErrURLInvalid):
		return "set " + internal.EnvURL + " or --url"
	case errors.Is(err, port.ErrTokenNotStored):
		return "run 'ff3 init', or set " + internal.EnvToken
	default:
		return "set " + internal.EnvToken + ", or put the token into the config file"
	}
}
