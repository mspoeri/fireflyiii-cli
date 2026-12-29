package handler

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	initCommand = "init"
	// keepWord stands for the current token at the question for the token.
	keepWord = "keep"
)

// InitOptions are the settings of the init command.
type InitOptions struct {
	// Terminal tells that a user can see the questions and answer them.
	Terminal bool
	// Path is the place of the config file, empty if there is none. PathByFlag tells that it comes from --config.
	Path       string
	PathByFlag bool
	DryRun     bool
	// Overrides are the names of the environment variables that win over the config file.
	Overrides []string
	// Address and Token are the settings in effect. TokenInKeychain tells that the keychain has the token for Address.
	Address, Token  string
	TokenInKeychain bool
	// StoredToken is the word that the config file has in place of a token that is in the keychain.
	StoredToken string
}

// NewInitCommand returns the command init, which asks the user for the address and the token, tests them and saves
// them. The questions go to streams.Err, so standard output has only the line of a dry run.
func NewInitCommand(streams cli.IO, prompt *cli.Prompt, svc *domain.Setup, opts InitOptions) cli.Command {
	return cli.Command{
		Name:    initCommand,
		Args:    "[flags]",
		Summary: "Set up the connection to Firefly III: ask for address and token, test and save them",
		Run: func(ctx context.Context, _ []string) error {
			r := &initRun{streams: streams, prompt: prompt, svc: svc, opts: opts}

			return r.run(ctx)
		},
	}
}

// knownConnection is a connection whose token the user need not type again.
type knownConnection struct {
	domain.Connection

	// inKeychain tells that the token has not been read from the keychain yet.
	inKeychain bool
}

// initRun is one run of the init command.
type initRun struct {
	streams cli.IO
	prompt  *cli.Prompt
	svc     *domain.Setup
	opts    InitOptions
	file    port.ConfigFileInfo

	known knownConnection
	// maybeStored is the address whose token the keychain may have stored, although saving has failed.
	maybeStored string
	// left is the temporary file that is still there after the keychain has failed.
	left *port.LeftFileError
}

func (r *initRun) run(ctx context.Context) error {
	if !r.opts.Terminal {
		return fmt.Errorf("%w: init: needs a terminal for its questions; set FIREFLY_URL and FIREFLY_TOKEN, or write the "+
			"config file yourself", apperror.ErrUsage)
	}
	if r.opts.Path == "" {
		return fmt.Errorf("%w: init: no place for the config file, because HOME is not set; name one with --config",
			apperror.ErrConfig)
	}
	var err error
	if r.file, err = r.svc.File(); errors.Is(err, port.ErrFileNotEditable) {
		return fmt.Errorf("%w: %w%s", apperror.ErrConfig, err, fileHint(r.opts.Path))
	} else if err != nil {
		return fmt.Errorf("%w: %w", apperror.ErrConfig, err)
	}

	r.sayf("This sets up ff3 for one Firefly III and writes %s.", r.file.Path)
	if r.file.Exists {
		r.sayf("The file exists. Only url and token change.")
	}
	if r.opts.DryRun {
		r.sayf("This is a dry run: nothing is saved.")
	}
	r.sayf("")
	c, err := r.connection(ctx)
	if err != nil {
		return r.ended(ctx, err)
	}
	if r.opts.DryRun {
		return writeLine(r.streams.Out, initPlan{
			Command: initCommand, Result: resultPlanned, Config: r.file.Path, URL: c.Address, Token: r.opts.StoredToken,
		})
	}
	if err := r.save(ctx, c); err != nil {
		return r.ended(ctx, err)
	}
	r.goodbye()

	return nil
}

// initPlan is the output of a dry run.
type initPlan struct {
	Command string `json:"command"`
	Result  string `json:"result"`
	Config  string `json:"config"`
	URL     string `json:"url"`
	// Token is the place of the token, never the token itself.
	Token string `json:"token"`
}

func (r *initRun) sayf(format string, args ...any) { fmt.Fprintf(r.streams.Err, format+"\n", args...) }

// connection asks until a connection works, or until the user wants to save one that cannot be tested.
func (r *initRun) connection(ctx context.Context) (domain.Connection, error) {
	address, err := normalAddress(r.opts.Address)
	if err != nil {
		address = "" // no suggestion
	}
	r.known = knownConnection{
		Address: address, Token: r.opts.Token, inKeychain: r.opts.TokenInKeychain,
	}
	for {
		var tested, accepted bool
		if address, err = r.askAddress(ctx, address); err != nil {
			return domain.Connection{}, err
		}
		if tested, accepted, err = r.probe(ctx, address); err != nil {
			return domain.Connection{}, err
		}
		if !accepted {
			continue
		}
		c, err := r.askToken(ctx, address, tested)
		if err != nil || !tested {
			return c, err
		}
		if accepted, err = r.connect(ctx, c); err != nil || accepted {
			return c, err
		}
	}
}

// askAddress asks for an address, with a suggestion that Enter takes, if there is one.
func (r *initRun) askAddress(ctx context.Context, suggestion string) (string, error) {
	question := "Address of Firefly III, as in the browser: "
	if suggestion != "" {
		question = "Address of Firefly III, as in the browser [" + suggestion + "]: "
	}
	for {
		text, err := r.prompt.Line(ctx, question)
		if err != nil {
			return "", err
		}
		if text == "" {
			text = suggestion
		}
		address, err := normalAddress(text)
		if err != nil {
			r.sayf("Please try again: %s.", err)

			continue
		}
		if !isUnencrypted(address) {
			return address, nil
		}
		if ok, err := r.prompt.Confirm(ctx, "The token would be sent unencrypted. Use http anyway?"); err != nil || ok {
			return address, err
		}
	}
}

// probe tests the address without a token. It tells whether the test has passed, and whether to go on with the address.
func (r *initRun) probe(ctx context.Context, address string) (bool, bool, error) {
	err := r.svc.Probe(ctx, address)
	if err == nil {
		return true, true, nil
	}
	accepted, err := r.failed(ctx, err)

	return false, accepted, err
}

// connect tests the connection with the token. It tells whether to save it.
func (r *initRun) connect(ctx context.Context, c domain.Connection) (bool, error) {
	version, err := r.svc.Connect(ctx, c)
	if err == nil {
		r.sayf("\nConnected to Firefly III %s.", version)

		return true, nil
	}
	if answer, ok := errors.AsType[*port.ResponseError](err); ok && answer.Unauthenticated {
		r.known = knownConnection{}
	}

	return r.failed(ctx, err)
}

// failed shows why a test has failed, and asks whether to save nevertheless if that is allowed.
func (r *initRun) failed(ctx context.Context, err error) (bool, error) {
	if ctx.Err() != nil {
		return false, cli.ErrCancelled
	}
	if errors.Is(err, port.ErrNotConfigured) { // such as a negative timeout, which no answer changes
		return false, settingsError(err)
	}
	r.sayf("\n%s", testFailure(err))
	if !r.svc.CanSaveUntested(err) {
		return false, nil
	}

	return r.prompt.Confirm(ctx, "Save anyway?")
}

// askToken asks for a token for address. tested tells that address has answered like Firefly III; without it the token
// is sent nowhere.
func (r *initRun) askToken(ctx context.Context, address string, tested bool) (domain.Connection, error) {
	if tested {
		r.sayf("\nFirefly III answers at %s\nYour token will be sent to this address. If it is wrong, stop with Ctrl-C.",
			address)
	} else {
		r.sayf("\nThe token will be saved without a test.")
	}
	r.sayf("\nCreate a personal access token on this page (\"Remote access and tokens\" in the user menu):\n"+
		"  %s/profile/oauth", address)
	for {
		c, again, err := r.askTokenOnce(ctx, address)
		if err != nil || !again {
			return c, err
		}
	}
}

// askTokenOnce tells whether to ask again.
func (r *initRun) askTokenOnce(ctx context.Context, address string) (domain.Connection, bool, error) {
	keep := r.known.Address == address && (r.known.Token != "" || r.known.inKeychain)
	question := "Token (not shown): "
	if keep {
		question = "Token (not shown; " + keepWord + " for the current one): "
	}
	token, err := r.prompt.Secret(ctx, question)
	if err != nil {
		return domain.Connection{}, false, err
	}
	switch {
	case token == r.opts.StoredToken:
		// The word would stand for a token in the keychain.
		r.sayf("This is not a token.")

		return domain.Connection{}, true, nil
	case !keep || token != keepWord:
		return r.checkedToken(domain.Connection{Address: address, Token: token})
	case r.known.inKeychain:
		return r.storedToken(ctx, address)
	default:
		return r.checkedToken(r.known.Connection)
	}
}

// checkedToken returns c, or tells to ask again if its token cannot be sent.
func (r *initRun) checkedToken(c domain.Connection) (domain.Connection, bool, error) {
	if err := r.svc.Check(c); err != nil {
		for _, finding := range []error{port.ErrTokenEmpty, port.ErrTokenInvalid} {
			if errors.Is(err, finding) {
				err = finding // without the text about missing settings
			}
		}
		r.sayf("This is not a token: %s.", err)
		r.known = knownConnection{}

		return c, true, nil
	}
	r.known = knownConnection{Connection: c}

	return c, false, nil
}

// storedToken returns the connection with the token in the keychain, or tells to ask again.
func (r *initRun) storedToken(ctx context.Context, address string) (domain.Connection, bool, error) {
	r.sayWaiting()
	token, err := r.svc.StoredToken(ctx, address)
	switch {
	case errors.Is(err, port.ErrInterrupted):
		return domain.Connection{}, false, err
	case err != nil:
		r.sayf("There is no current token: %s.", err)
		r.known = knownConnection{}

		return domain.Connection{}, true, nil
	}

	return r.checkedToken(domain.Connection{Address: address, Token: token})
}

func (r *initRun) sayWaiting() {
	r.sayf("Waiting for the keychain; your system may ask for permission.")
}

// goodbye shows what the user has to know after a success.
func (r *initRun) goodbye() {
	if r.file.ReadableByOthers {
		r.sayf("Other users of this computer could read the old file. The new one is only for you.")
	}
	if len(r.opts.Overrides) > 0 {
		r.sayf("Note: ff3 uses %s from your environment, not what the file says.", strings.Join(r.opts.Overrides, " and "))
	}
	if r.opts.PathByFlag {
		r.sayf("Try it: ff3 --config %s about get", r.opts.Path)
	} else {
		r.sayf("Try it: ff3 about get")
	}
}
