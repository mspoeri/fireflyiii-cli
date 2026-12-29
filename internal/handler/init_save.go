package handler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

var (
	errInitCancelled = errors.New("init was cancelled")
	errNotSaved      = errors.New("the token was not saved")
)

const (
	// deleteLeft is what to do about a [port.LeftFileError].
	deleteLeft = "delete the temporary file"
	saveInFile = "Save the token in the config file instead? Everyone who can read your files or backups can " +
		"read it there."
	// ownSetup is the way for a server that ff3 can use, but that init cannot test.
	ownSetup = "If your server lets only requests with a token through, set FIREFLY_URL and FIREFLY_TOKEN, or write the " +
		"config file yourself."
)

// save saves the token in the keychain, or in the config file if that is not possible and the user agrees.
func (r *initRun) save(ctx context.Context, c domain.Connection) error {
	r.sayWaiting()
	err := r.svc.SaveInKeychain(ctx, c, func() (bool, error) {
		return r.prompt.Confirm(ctx, "The keychain has another token for this address. Replace it?")
	})
	if err == nil {
		r.sayf("Saved the token in the keychain, and the address in %s.", r.file.Path)

		return nil
	}
	if errors.Is(err, port.ErrMaybeStored) {
		r.maybeStored = c.Address
	}
	if errors.Is(err, port.ErrFileNotReplaced) {
		return fmt.Errorf("the token is in the keychain, but ff3 %w; correct this and run 'ff3 init' again", err)
	}
	if !r.svc.CanSaveInFile(err) {
		return err
	}
	r.left, _ = errors.AsType[*port.LeftFileError](err)
	ok, err := r.prompt.Confirm(ctx, keychainFailure(err)+" "+saveInFile)
	if err != nil {
		return err
	}
	if !ok {
		return errNotSaved
	}
	if err := r.svc.SaveInFile(ctx, c); err != nil {
		return err
	}
	r.sayf("Saved the address and the token in %s.", r.file.Path)
	if r.maybeStored != "" {
		r.sayf("The keychain may also contain the token (ff3, %s).", r.maybeStored)
	}
	if r.left != nil {
		r.sayf("Note: %s; %s.", r.left, deleteLeft)
	}

	return nil
}

// keychainFailure explains why the token is not in the keychain, for an err that [domain.Setup.CanSaveInFile] accepts.
func keychainFailure(err error) string {
	if errors.Is(err, domain.ErrOtherToken) {
		return "The keychain keeps the other token."
	}
	reason := err
	if keychain, ok := errors.AsType[*port.KeychainError](err); ok {
		reason = keychain.Cause
	}
	text := "The keychain cannot be used: " + reason.Error() + "."
	if errors.Is(err, port.ErrMaybeStored) {
		text += " It may still store the token, which would then be in both places."
	}

	return text
}

// ended adds to an error what is left behind.
func (r *initRun) ended(ctx context.Context, err error) error {
	state := "nothing was changed"
	switch {
	case errors.Is(err, port.ErrFileNotReplaced) && r.maybeStored == "", errors.Is(err, port.ErrNotConfigured):
		return r.withLeft(advised(err)) // which says what happened, or that nothing did
	case errors.Is(err, cli.ErrCancelled), errors.Is(err, port.ErrInterrupted), ctx.Err() != nil:
		err = cancelled(err)
	default: // err says why
	}
	err = r.withLeft(advised(err))
	switch {
	case r.maybeStored != "":
		state = "the keychain may already contain the token (ff3, " + r.maybeStored + "); the config file was not changed"
	case errors.Is(err, port.ErrFileNotEditable):
		state += fileHint(r.file.Path)
	default: // the state says enough
	}

	return fmt.Errorf("%w; %s", err, state)
}

// withLeft adds to a later error the temporary file that is left from the attempt with the keychain.
func (r *initRun) withLeft(err error) error {
	if r.left == nil {
		return err
	}

	return fmt.Errorf("%w; %w; %s", err, r.left, deleteLeft)
}

// advised adds to an error that names a temporary file what to do about it.
func advised(err error) error {
	if _, ok := errors.AsType[*port.LeftFileError](err); ok {
		return fmt.Errorf("%w; %s", err, deleteLeft)
	}

	return err
}

// cancelled is the error of an init that the user has ended with err. It keeps only what the user has to do.
func cancelled(err error) error {
	left, ok := errors.AsType[*port.LeftFileError](err)
	switch {
	case !ok:
		return errInitCancelled
	case errors.Is(err, domain.ErrTokenInFile):
		return fmt.Errorf("%w; %w; %w", errInitCancelled, left, domain.ErrTokenInFile)
	default:
		return fmt.Errorf("%w; %w", errInitCancelled, left)
	}
}

// fileHint is the way out of a [port.ErrFileNotEditable]. The error itself says what is wrong with the file.
func fileHint(path string) string { return "; correct " + path + " and run 'ff3 init' again" }

// printable returns text without the characters that a terminal obeys. Nothing is known yet about the server that has
// sent it.
func printable(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}

		return ' '
	}, text)
}

// testFailure explains a failed test.
func testFailure(err error) string {
	if transport, ok := errors.AsType[*port.TransportError](err); ok {
		return "No answer: " + printable(transport.Cause.Error())
	}
	answer, ok := errors.AsType[*port.ResponseError](err)
	switch {
	case ok && errors.Is(answer, port.ErrServer):
		return "firefly api: " + printable(answer.Error()+answerMessage(answer))
	case ok && answer.Unauthenticated:
		return "Firefly III does not accept the token. Copy it completely; it is shown only once."
	case ok && errors.Is(answer, port.ErrRedirected):
		return "The server redirects to another address. Either the address needs https instead of http, or a login page " +
			"in front of Firefly III blocks ff3. " + ownSetup
	default:
		return "Something answered, but not the API of Firefly III. Check the address; a login page in front of it blocks " +
			"ff3. " + ownSetup
	}
}
