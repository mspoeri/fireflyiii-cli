// Package keychain keeps the token for Firefly III in the keychain of the operating system: the login keychain of
// macOS, or the secret service of a Linux desktop.
package keychain

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	// service is the name under which the keychain shows the entries of ff3.
	service = "ff3"
	// patience is how long the user has to answer a dialog of the system, for example to type a password.
	patience = time.Minute
)

// The exit codes of the program security of macOS that need an explanation: the last byte of the error code of the
// system. A program that a signal has ended has none, for which Go returns -1.
const (
	exitSignal        = -1
	exitNoInteraction = 36
	exitCancelled     = 128
)

// The causes of [port.ErrKeychain] that the keychain does not explain itself.
var (
	errNoAnswer      = errors.New("no answer within a minute")
	errNoInteraction = errors.New("it is locked, and the system cannot ask for the password here")
	errNoSessionBus  = errors.New("there is no D-Bus session")
	errNotKept       = errors.New("it did not keep the token")
	errCancelled     = errors.New("the request of the system was cancelled")
)

// exitError is the part of [exec.ExitError] that is needed here.
type exitError interface {
	error
	ExitCode() int
}

// Get has the signature of [keyring.Get].
type Get func(service, account string) (string, error)

// Set has the signature of [keyring.Set].
type Set func(service, account, token string) error

// StatFile has the signature of [os.Stat].
type StatFile func(name string) (fs.FileInfo, error)

// Options are the parts of the system that the keychain needs.
type Options struct {
	Get Get
	Set Set
	// RuntimeDir is the directory in which the D-Bus session bus of the user can be, through which Get and Set reach the
	// keychain. It is empty on a system whose keychain needs no bus.
	RuntimeDir string
	// SessionBus is the address of the bus, empty if the system names none.
	SessionBus string
	// StatFile finds the bus in RuntimeDir.
	StatFile StatFile
}

// Keychain is the keychain of the user who runs the program. It has one entry for each address of Firefly III, and it
// implements [port.Keychain].
//
// The system can ask the user for a permission or a password, so every call waits for up to a minute, or until its
// context ends. The keychain itself cannot be stopped: it goes on, and its answer is dropped.
type Keychain struct {
	get      Get
	set      Set
	statFile StatFile
	// busFiles are the files of which one shows that a session bus runs. It is empty if that need not be checked.
	busFiles []string
}

// New returns the keychain of the system. It opens nothing.
func New(opts *Options) *Keychain {
	return &Keychain{get: opts.Get, set: opts.Set, statFile: opts.StatFile, busFiles: busFiles(opts)}
}

func busFiles(opts *Options) []string {
	// "autolaunch:" asks for a new bus.
	if opts.RuntimeDir == "" || (opts.SessionBus != "" && opts.SessionBus != "autolaunch:") {
		return nil
	}

	return []string{filepath.Join(opts.RuntimeDir, "bus"), filepath.Join(opts.RuntimeDir, "dbus-session")}
}

// Token returns the token for the Firefly III at address. Another address never gets it, because the address is the
// name of the entry. The errors are [port.ErrTokenNotStored], [port.ErrKeychain], [port.ErrInterrupted] if ctx ends,
// and [port.ErrURLEmpty] or [port.ErrURLInvalid] for the address.
func (k *Keychain) Token(ctx context.Context, address string) (string, error) {
	return k.ask(ctx, address, func(account string) (string, error) { return k.get(service, account) })
}

// Store saves the token for the Firefly III at address, in place of the one that is there, and reads it back. The
// errors are those of [Keychain.Token] but for the missing entry. An error matches [port.ErrMaybeStored] too if Store
// has stopped waiting, or if the token is not there afterwards.
func (k *Keychain) Store(ctx context.Context, address, token string) error {
	if ctx.Err() != nil {
		return port.ErrInterrupted
	}
	_, err := k.ask(ctx, address, func(account string) (string, error) { return "", k.set(service, account, token) })
	if err == nil {
		err = k.confirm(ctx, address, token)
	} else if !errors.Is(err, port.ErrInterrupted) && !errors.Is(err, errNoAnswer) {
		return err
	}
	if err != nil {
		return fmt.Errorf("%w: %w", port.ErrMaybeStored, err)
	}

	return nil
}

// confirm checks that the keychain has the token: some systems report success after the user has refused to save.
func (k *Keychain) confirm(ctx context.Context, address, token string) error {
	stored, err := k.Token(ctx, address)
	if errors.Is(err, port.ErrTokenNotStored) || (err == nil && stored != token) {
		return &port.KeychainError{Cause: errNotKept}
	}

	return err
}

// ask calls the keychain with the name of the entry for address and waits for the answer.
func (k *Keychain) ask(
	ctx context.Context, address string, call func(account string) (string, error),
) (string, error) {
	account, err := accountName(address)
	if err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", port.ErrInterrupted
	}
	if !k.hasBus() {
		return "", &port.KeychainError{Cause: errNoSessionBus}
	}
	type answer struct {
		token string
		err   error
	}
	answered := make(chan answer, 1) // so that a late answer does not block
	go func() {
		token, err := call(account)
		answered <- answer{token: token, err: err}
	}()
	timer := time.NewTimer(patience)
	defer timer.Stop()
	select {
	case got := <-answered:
		if got.err != nil {
			return "", callError(ctx, account, got.err)
		}

		return got.token, nil
	case <-timer.C:
		return "", &port.KeychainError{Cause: errNoAnswer}
	case <-ctx.Done():
		return "", port.ErrInterrupted
	}
}

// hasBus tells whether the library behind the keychain finds the session bus that it needs. Without one, the library
// would start a bus of its own, which has no keychain and goes on running after ff3.
func (k *Keychain) hasBus() bool {
	return len(k.busFiles) == 0 || slices.ContainsFunc(k.busFiles, func(name string) bool {
		_, err := k.statFile(name)

		return !errors.Is(err, fs.ErrNotExist)
	})
}

// callError returns the error for err, with which the keychain has answered.
func callError(ctx context.Context, account string, err error) error {
	code := exitCode(err)
	switch {
	case ctx.Err() != nil, code == exitSignal:
		// Ctrl-C in a terminal also ends the program of the system, perhaps before ctx ends.
		return port.ErrInterrupted
	case errors.Is(err, keyring.ErrNotFound):
		return fmt.Errorf("%w for %s", port.ErrTokenNotStored, account)
	case code == exitNoInteraction:
		err = errNoInteraction
	case code == exitCancelled:
		err = errCancelled
	default: // the text of the keychain says enough
	}

	return &port.KeychainError{Cause: err}
}

// exitCode returns the exit code of the program that has caused err, or 0 if err comes from no program.
func exitCode(err error) int {
	if exit, ok := errors.AsType[exitError](err); ok {
		return exit.ExitCode()
	}

	return 0
}

// accountName returns the name of the entry for address, which is the same for every way to write the address. It has
// no user name and no password, because other users can see it in the process list while the keychain is read.
func accountName(address string) (string, error) {
	if address == "" {
		return "", port.ErrURLEmpty
	}
	u, err := url.Parse(address) // writes the scheme in lower case
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", port.ErrURLInvalid
	}
	host, number := strings.ToLower(u.Hostname()), u.Port()
	switch {
	case number != "" && !isDefaultPort(u.Scheme, number):
		host = net.JoinHostPort(host, number)
	case strings.Contains(host, ":"): // IPv6
		host = "[" + host + "]"
	default: // the name alone
	}

	return u.Scheme + "://" + host + strings.TrimRight(u.EscapedPath(), "/"), nil
}

func isDefaultPort(scheme, number string) bool {
	return (scheme == "https" && number == "443") || (scheme == "http" && number == "80")
}
