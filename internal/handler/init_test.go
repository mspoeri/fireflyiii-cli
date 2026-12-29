//go:build unit

package handler_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	initAddress = "https://firefly.test"
	initToken   = "T0KEN"
	inKeychain  = "keychain"
)

// typist is a user at a terminal: every read gives the next line at most, as a terminal does.
type typist struct{ lines []string }

func (t *typist) Read(p []byte) (int, error) {
	if len(t.lines) == 0 {
		return 0, io.EOF
	}
	n := copy(p, t.lines[0])
	if t.lines[0] = t.lines[0][n:]; t.lines[0] == "" {
		t.lines = t.lines[1:]
	}

	return n, nil
}

// setupPorts is the outside world of init. It records what init does with it.
type setupPorts struct {
	stored   string // the token in the keychain, empty for none
	readErr  error
	storeErr error
	info     port.ConfigFileInfo
	findErr  error
	// prepareErr and replaceErr are the errors of the file before and after the last step.
	prepareErr, replaceErr error
	// beforeSave runs before the last step, and discardErr comes with a failure of that step.
	beforeSave func(token string)
	discardErr error
	// probeErrs and versionErrs are the results of the tests, in their order; a missing one stands for success.
	probeErrs, versionErrs []error

	got []string
}

func (f *setupPorts) Token(context.Context, string) (string, error) {
	f.got = append(f.got, "read")
	switch {
	case f.readErr != nil:
		return "", f.readErr
	case f.stored == "":
		return "", port.ErrTokenNotStored
	default:
		return f.stored, nil
	}
}

func (f *setupPorts) Store(_ context.Context, address, token string) error {
	f.got = append(f.got, "store "+address+" "+token)
	f.stored = token

	return f.storeErr
}

func (f *setupPorts) Find() (port.ConfigFileInfo, error) { return f.info, f.findErr }

func (f *setupPorts) Save(address, token string, beforeReplace func() error) error {
	if f.prepareErr != nil {
		return f.prepareErr
	}
	if f.beforeSave != nil {
		f.beforeSave(token)
	}
	if err := beforeReplace(); err != nil {
		return errors.Join(err, f.discardErr)
	}
	if f.replaceErr != nil {
		return f.replaceErr
	}
	f.got = append(f.got, "write "+address+" "+token)

	return nil
}

func (*setupPorts) Check(_, token string) error {
	if token == "bad" {
		return fmt.Errorf("%w: %w", port.ErrNotConfigured, port.ErrTokenInvalid) // as the adapter
	}

	return nil
}

func next(errs *[]error) error {
	if len(*errs) == 0 {
		return nil
	}
	err := (*errs)[0]
	*errs = (*errs)[1:]

	return err
}

func (f *setupPorts) Probe(_ context.Context, address string) error {
	f.got = append(f.got, "probe "+address)

	return next(&f.probeErrs)
}

func (f *setupPorts) Version(_ context.Context, address, token string) (string, error) {
	f.got = append(f.got, "connect "+address+" "+token)

	return "6.7.23", next(&f.versionErrs)
}

type InitSuite struct {
	suite.Suite

	ports  *setupPorts
	opts   handler.InitOptions
	stdout string
	stderr string
}

func (s *InitSuite) SetupTest() { s.setup() }

func (s *InitSuite) SetupSubTest() { s.setup() }

func (s *InitSuite) setup() {
	s.ports = &setupPorts{info: port.ConfigFileInfo{Path: "/c/ff3.yaml"}}
	s.opts = handler.InitOptions{Terminal: true, Path: "/c/ff3.yaml", StoredToken: inKeychain}
}

// run runs init for a user who types the lines, and then nothing more. No output may have the token.
func (s *InitSuite) run(lines ...string) error {
	s.T().Helper()

	return s.runIn(s.T().Context(), lines...)
}

func (s *InitSuite) runIn(ctx context.Context, lines ...string) error {
	s.T().Helper()
	typed := make([]string, 0, len(lines))
	for _, line := range lines {
		end := "\n"
		if secret, ok := strings.CutPrefix(line, "secret:"); ok {
			line, end = "\x1b[200~"+secret+"\x1b[201~", "\r" // as a terminal marks a pasted text
		}
		typed = append(typed, line+end)
	}
	var stdout, stderr bytes.Buffer
	streams := cli.IO{Out: &stdout, Err: &stderr}
	prompt := cli.NewPrompt(&typist{lines: typed}, &stderr, func() (func() error, error) {
		return func() error { return nil }, nil
	})
	svc := domain.NewSetup(s.ports, s.ports, s.ports, domain.SetupOptions{StoredToken: inKeychain})

	err := handler.NewInitCommand(streams, prompt, svc, s.opts).Run(ctx, nil)

	s.stdout, s.stderr = stdout.String(), strings.NewReplacer(
		"\r\n", "\n", "\x1b[?2004h", "", "\x1b[?2004l", "",
	).Replace(stderr.String())
	s.NotContains(s.stdout+s.stderr, initToken)
	if err != nil {
		s.NotContains(err.Error(), initToken)
	}

	return err
}

func (s *InitSuite) TestDialogue() {
	s.Run("a new user", func() {
		s.Require().NoError(s.run(" Firefly.test/ ", "secret:"+initToken))

		s.Empty(s.stdout)
		s.Equal(`This sets up ff3 for one Firefly III and writes /c/ff3.yaml.

Address of Firefly III, as in the browser: 
Firefly III answers at https://firefly.test
Your token will be sent to this address. If it is wrong, stop with Ctrl-C.

Create a personal access token on this page ("Remote access and tokens" in the user menu):
  https://firefly.test/profile/oauth
Token (not shown): 

Connected to Firefly III 6.7.23.
Waiting for the keychain; your system may ask for permission.
Saved the token in the keychain, and the address in /c/ff3.yaml.
Try it: ff3 about get
`, s.stderr)
		s.Equal([]string{
			"probe " + initAddress, "probe " + initAddress, "connect " + initAddress + " " + initToken, "read",
			"store " + initAddress + " " + initToken, "write " + initAddress + " " + inKeychain,
		}, s.ports.got)
	})

	s.Run("notes at the start and at the end", func() {
		s.ports.info = port.ConfigFileInfo{Path: "/dot/ff3.yaml", Exists: true, ReadableByOthers: true}
		s.opts.Overrides, s.opts.PathByFlag = []string{"FIREFLY_URL", "FIREFLY_TOKEN"}, true

		s.Require().NoError(s.run("firefly.test", "secret:"+initToken))

		s.Contains(s.stderr, "writes /dot/ff3.yaml.\nThe file exists. Only url and token change.\n")
		s.Contains(s.stderr, "Other users of this computer could read the old file. The new one is only for you.\n"+
			"Note: ff3 uses FIREFLY_URL and FIREFLY_TOKEN from your environment, not what the file says.\n"+
			"Try it: ff3 --config /c/ff3.yaml about get\n")
	})

	s.Run("a dry run asks and tests, but does not touch keychain and file", func() {
		s.opts.DryRun = true

		s.Require().NoError(s.run("firefly.test", "secret:"+initToken))

		s.JSONEq(`{"command":"init","result":"planned","config":"/c/ff3.yaml","url":"https://firefly.test",`+
			`"token":"keychain"}`, s.stdout)
		s.Contains(s.stderr, "This is a dry run: nothing is saved.\n")
		s.Equal([]string{
			"probe " + initAddress, "probe " + initAddress, "connect " + initAddress + " " + initToken,
		}, s.ports.got)
	})
}

func (s *InitSuite) TestNotReady() {
	for name, tc := range map[string]struct {
		prepare func()
		want    string
	}{
		"no terminal": {
			func() { s.opts.Terminal, s.opts.Path = false, "" }, "usage error: init: needs a terminal for its questions; " +
				"set FIREFLY_URL and FIREFLY_TOKEN, or write the config file yourself",
		},
		"no place for the file": {
			func() { s.opts.Path = "" },
			"invalid configuration: init: no place for the config file, because HOME is not set; name one with --config",
		},
		"a file that cannot be edited": {
			func() { s.ports.findErr = port.ErrFileNotEditable }, "invalid configuration: cannot change the config file; " +
				"correct /c/ff3.yaml and run 'ff3 init' again",
		},
		"unusable file": {
			func() { s.ports.findErr = port.ErrFileUnusable }, "invalid configuration: cannot use the config file",
		},
	} {
		s.Run(name, func() {
			tc.prepare()

			err := s.run()

			s.Require().ErrorIs(err, apperror.ErrUsage)
			s.Require().EqualError(err, tc.want)
			s.Empty(s.stdout + s.stderr)
			s.Empty(s.ports.got)
		})
	}
}

// TestAddress covers what counts as the same address. A question about http is answered with yes.
func (s *InitSuite) TestAddress() {
	for typed, want := range map[string]string{
		"firefly.test":                  initAddress,
		"https://firefly.test//":        initAddress,
		"HTTPS://Firefly.TEST/":         initAddress,
		"https://firefly.test/v1":       "https://firefly.test/v1",
		"https://[FE80::1]/":            "https://[fe80::1]",
		"https://[fe80::1%25Lo]:8443/":  "https://[fe80::1%25Lo]:8443",
		"firefly.test:8443/money/":      "https://firefly.test:8443/money",
		"http://localhost:8080":         "http://localhost:8080",
		"http://127.0.0.2":              "http://127.0.0.2",
		"http://[::1]:8080/":            "http://[::1]:8080",
		"https://firefly.test/My%20one": "https://firefly.test/My%20one",
	} {
		s.Run(typed, func() {
			s.Require().NoError(s.run(typed, "secret:"+initToken))

			s.Equal("probe "+want, s.ports.got[0])
			s.NotContains(s.stderr, "unencrypted")
		})
	}

	for typed, reason := range map[string]string{
		"":                              "this is not the address of a website",
		"ftp://firefly.test":            "this is not the address of a website",
		"https://":                      "this is not the address of a website",
		"https://%zz":                   "this is not the address of a website",
		strings.Repeat("a", 254):        "this is not the address of a website",
		"https://firefly.test/?a=1":     `leave out what follows the "?" or the "#"`,
		"https://firefly.test/#a":       `leave out what follows the "?" or the "#"`,
		"https://me:pass@firefly.test/": "leave out the user name and the password, which would end up in the config file",
	} {
		s.Run("refused "+typed, func() {
			s.Require().NoError(s.run(typed, "firefly.test", "secret:"+initToken))

			s.Contains(s.stderr, "Please try again: "+reason+".\nAddress of")
			s.Equal("probe "+initAddress, s.ports.got[0])
		})
	}

	s.Run("http needs a yes, and a no asks again", func() {
		s.Require().NoError(s.run("http://firefly.test", "", "http://10.0.0.1", "y", "secret:"+initToken))

		s.Equal(2, strings.Count(s.stderr, "The token would be sent unencrypted. Use http anyway? [y/N] "))
		s.Equal("probe http://10.0.0.1", s.ports.got[0])
	})
}

func (s *InitSuite) TestCurrentSettings() {
	s.Run("Enter takes the address, and a word the token of the same address", func() {
		s.opts.Address, s.opts.Token = "https://FIREFLY.test/", initToken

		s.Require().NoError(s.run("", "secret:keep"))

		s.Contains(s.stderr, "Address of Firefly III, as in the browser [https://firefly.test]: ")
		s.Contains(s.stderr, "Token (not shown; keep for the current one): ")
		s.Contains(s.ports.got, "store "+initAddress+" "+initToken)
	})

	s.Run("an empty line does not keep the token", func() {
		s.opts.Address, s.opts.Token = initAddress, "OTHER"

		s.Require().NoError(s.run("", "secret:", "secret:"+initToken))

		s.Equal(2, strings.Count(s.stderr, "Token (not shown; keep for the current one): "))
		s.Contains(s.ports.got, "connect "+initAddress+" "+initToken)
	})

	s.Run("a token of another address is not offered", func() {
		s.opts.Address, s.opts.Token = "https://other.test", "OTHER"

		s.Require().NoError(s.run("firefly.test", "secret:", "secret:"+initToken))

		s.NotContains(s.stderr, "for the current one")
		s.Contains(s.ports.got, "connect "+initAddress+" "+initToken)
	})

	s.Run("an address with a password is no suggestion", func() {
		s.opts.Address = "https://me:pass@firefly.test"

		s.Require().NoError(s.run("firefly.test", "secret:"+initToken))

		s.NotContains(s.stderr, "pass@")
	})

	s.Run("a token in the keychain is kept, and not stored again", func() {
		s.opts.Address, s.opts.TokenInKeychain, s.ports.stored = initAddress, true, initToken

		s.Require().NoError(s.run("", "secret:keep"))

		s.Equal([]string{
			"probe " + initAddress, "read", "probe " + initAddress, "connect " + initAddress + " " + initToken, "read",
			"write " + initAddress + " " + inKeychain,
		}, s.ports.got)
	})

	s.Run("a missing token in the keychain is asked for", func() {
		s.opts.Address, s.opts.TokenInKeychain = initAddress, true

		s.Require().NoError(s.run("", "secret:keep", "secret:"+initToken))

		s.Contains(s.stderr, "There is no current token: the keychain has no token.\nToken (not shown): ")
	})

	s.Run("an unusable token in the keychain is asked for", func() {
		s.opts.Address, s.opts.TokenInKeychain, s.ports.stored = initAddress, true, "bad"

		s.Require().NoError(s.run("", "secret:keep", "secret:"+initToken, "y"))

		s.Contains(s.stderr, "This is not a token: token contains a line break or another invalid character.\n"+
			"Token (not shown): ")
	})

	s.Run("Ctrl-C while the keychain is read", func() {
		s.opts.Address, s.opts.TokenInKeychain, s.ports.readErr = initAddress, true, port.ErrInterrupted

		s.Require().EqualError(s.run("", "secret:keep"), "init was cancelled; nothing was changed")
	})
}

func (s *InitSuite) TestUnusableToken() {
	s.Require().NoError(s.run("firefly.test", "secret:keychain", "secret:bad", "secret: "+initToken+" "))

	s.Contains(s.stderr, "This is not a token.\n")
	s.Contains(s.stderr, "This is not a token: token contains a line break or another invalid character.\n")
	s.Contains(s.ports.got, "connect "+initAddress+" "+initToken)
	s.NotContains(s.stderr, "for the current one")
}

func (s *InitSuite) TestFailedTest() {
	const foreign = "\nSomething answered, but not the API of Firefly III. Check the address; a login page in front of " +
		"it blocks ff3. If your server lets only requests with a token through, set FIREFLY_URL and FIREFLY_TOKEN, or " +
		"write the config file yourself.\n"
	refused := &port.TransportError{Cause: errors.New("connection refused")}

	for name, tc := range map[string]struct {
		err       error
		want      string
		temporary bool
	}{
		"no answer":      {refused, "\nNo answer: connection refused\n", true},
		"a server error": {&port.ResponseError{Kind: port.ErrServer}, "\nfirefly api: server error\n", true},
		"a server error with a text that a terminal would obey": {
			&port.ResponseError{Kind: port.ErrServer, Message: "a\x1b[2Jb\r\u009b\u202ec ä"},
			"\nfirefly api: server error: a [2Jb   c ä\n", true,
		},
		"another refusal":  {&port.ResponseError{Kind: port.ErrUnauthorized}, foreign, false},
		"a web page":       {&port.ResponseError{Kind: port.ErrUnexpected, UnexpectedFormat: true}, foreign, false},
		"an unusable text": {port.ErrAnswer, foreign, false},
		"a redirect": {
			&port.ResponseError{Kind: port.ErrRedirected}, "\nThe server redirects to another address. Either the address " +
				"needs https instead of http, or a login page in front of Firefly III blocks ff3. If your server lets only " +
				"requests with a token through, set FIREFLY_URL and FIREFLY_TOKEN, or write the config file yourself.\n", false,
		},
	} {
		s.Run("before the token: "+name, func() {
			s.ports.probeErrs = []error{tc.err}
			lines := []string{"firefly.test", "", "secret:" + initToken}
			if tc.temporary {
				lines = []string{"firefly.test", "n", "", "secret:" + initToken}
			}

			s.Require().NoError(s.run(lines...))

			s.Contains(s.stderr, tc.want)
			s.Equal(tc.temporary, strings.Contains(s.stderr, "Save anyway? [y/N] "))
			s.Contains(s.stderr, "in the browser [https://firefly.test]: ")
			s.NotContains(s.stderr, "for the current one")
		})

		s.Run("with the token: "+name, func() {
			s.ports.versionErrs = []error{tc.err}
			lines := []string{"firefly.test", "secret:" + initToken, "", "secret:keep"}
			if tc.temporary {
				lines = slices.Insert(lines, 2, "n")
			}

			s.Require().NoError(s.run(lines...))

			s.Contains(s.stderr, tc.want)
			s.Contains(s.stderr, "keep for the current one")
		})
	}

	s.Run("a wrong token is not offered again", func() {
		s.ports.versionErrs = []error{&port.ResponseError{Kind: port.ErrUnauthorized, Unauthenticated: true}}

		s.Require().NoError(s.run("firefly.test", "secret:WRONG", "", "secret:"+initToken))

		s.Contains(s.stderr, "\nFirefly III does not accept the token. Copy it completely; it is shown only once.\n")
		s.NotContains(s.stderr, "for the current one")
		s.NotContains(s.stderr, "Save anyway?")
	})

	s.Run("saved without a test, the token is sent nowhere", func() {
		s.ports.probeErrs = []error{refused}

		s.Require().NoError(s.run("firefly.test", "y", "secret:"+initToken))

		s.Contains(s.stderr, "The token will be saved without a test.\n")
		s.NotContains(s.stderr, "will be sent to this address")
		s.NotContains(s.ports.got, "connect "+initAddress+" "+initToken)
		s.Contains(s.ports.got, "write "+initAddress+" "+inKeychain)
	})

	s.Run("a setting that no answer changes ends the dialogue", func() {
		s.ports.probeErrs = []error{errors.Join(port.ErrNotConfigured, port.ErrTimeoutNegative)}

		err := s.run("firefly.test")

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Require().ErrorContains(err, "set FIREFLY_TIMEOUT or --timeout")
	})
}

func leftFile(path string) error { return &port.LeftFileError{Path: path, Cause: errors.New("denied")} }

func (s *InitSuite) TestSaveInFile() {
	const warning = " Save the token in the config file instead? Everyone who can read your files or backups can read " +
		"it there. [y/N] "
	locked := &port.KeychainError{Cause: errors.New("locked")}

	for name, tc := range map[string]struct {
		prepare func()
		answers []string
		want    string
	}{
		"no keychain": {
			func() { s.ports.readErr = locked }, []string{"y"}, "The keychain cannot be used: locked.",
		},
		"another token that stays": {
			func() { s.ports.stored = "OTHER" },
			[]string{"n", "y"},
			"The keychain has another token for this address. Replace it? [y/N] The keychain keeps the other token.",
		},
		"no answer in time": {
			func() { s.ports.storeErr = errors.Join(port.ErrMaybeStored, locked) },
			[]string{"y"},
			"The keychain cannot be used: locked. It may still store the token, which would then be in both places.",
		},
	} {
		s.Run(name, func() {
			tc.prepare()

			s.Require().NoError(s.run(append([]string{"firefly.test", "secret:" + initToken}, tc.answers...)...))

			s.Contains(s.stderr, tc.want+warning)
			s.Contains(s.stderr, "Saved the address and the token in /c/ff3.yaml.\n")
			s.Equal(!errors.Is(s.ports.storeErr, port.ErrMaybeStored),
				strings.Contains(s.stderr, "in /c/ff3.yaml.\nTry it: ff3 about get\n"))
			s.Equal("write "+initAddress+" "+initToken, s.ports.got[len(s.ports.got)-1])
		})
	}

	s.Run("after an unclear end, the last lines name the keychain too", func() {
		s.ports.storeErr = errors.Join(port.ErrMaybeStored, locked)

		s.Require().NoError(s.run("firefly.test", "secret:"+initToken, "y"))

		s.Contains(s.stderr, "Saved the address and the token in /c/ff3.yaml.\n"+
			"The keychain may also contain the token (ff3, https://firefly.test).\nTry it: ff3 about get\n")
	})

	s.Run("a temporary file that is left is named", func() {
		s.ports.storeErr = errors.Join(locked, leftFile("/c/.ff3-1.tmp"))

		s.Require().NoError(s.run("firefly.test", "secret:"+initToken, "y"))

		s.Contains(s.stderr, "Saved the address and the token in /c/ff3.yaml.\n"+
			"Note: cannot remove the temporary file /c/.ff3-1.tmp: denied; delete the temporary file.\nTry it: ff3 about get\n")
	})

	s.Run("another token is replaced after a yes", func() {
		s.ports.stored = "OTHER"

		s.Require().NoError(s.run("firefly.test", "secret:"+initToken, "y"))

		s.Equal(initToken, s.ports.stored)
	})
}

func (s *InitSuite) TestNotSaved() {
	const maybe = "; the keychain may already contain the token (ff3, https://firefly.test); " +
		"the config file was not changed"
	// The file of the attempt with the keychain has no token.
	const left = "; cannot remove the temporary file /c/.ff3-1.tmp: denied; delete the temporary file"
	locked := &port.KeychainError{Cause: errors.New("locked")}

	for name, tc := range map[string]struct {
		prepare func()
		answers []string
		want    string
	}{
		"no to the file": {
			func() { s.ports.readErr = locked }, []string{"n"}, "the token was not saved; nothing was changed",
		},
		"no to the file after an unclear end": {
			func() { s.ports.storeErr = errors.Join(port.ErrMaybeStored, locked) },
			[]string{""},
			"the token was not saved" + maybe,
		},
		"Ctrl-C at the question about the file": {
			func() { s.ports.readErr = locked }, nil, "init was cancelled; nothing was changed",
		},
		"Ctrl-C at the question about another token": {
			func() { s.ports.stored = "OTHER" }, nil, "init was cancelled; nothing was changed",
		},
		"Ctrl-C while the token is stored": {
			func() { s.ports.storeErr = errors.Join(port.ErrMaybeStored, port.ErrInterrupted) }, nil,
			"init was cancelled" + maybe,
		},
		"the file cannot be edited any more": {
			func() { s.ports.prepareErr = port.ErrFileNotEditable }, nil,
			"cannot change the config file; nothing was changed; correct /c/ff3.yaml and run 'ff3 init' again",
		},
		"Ctrl-C, and a temporary file is left": {
			func() {
				s.ports.storeErr = errors.Join(port.ErrInterrupted, leftFile("/c/.ff3-1.tmp"))
			},
			nil,
			"init was cancelled" + left + "; nothing was changed",
		},
		"no to the file, and a temporary file is left": {
			func() { s.ports.storeErr = errors.Join(locked, leftFile("/c/.ff3-1.tmp")) },
			[]string{"n"},
			"the token was not saved" + left + "; nothing was changed",
		},
		"Ctrl-C at the question about the file, and a temporary file is left": {
			func() { s.ports.storeErr = errors.Join(locked, leftFile("/c/.ff3-1.tmp")) },
			nil,
			"init was cancelled" + left + "; nothing was changed",
		},
		"the last step fails too, and both temporary files are left": {
			func() {
				s.ports.storeErr = errors.Join(locked, leftFile("/c/.ff3-1.tmp"))
				s.ports.replaceErr = fmt.Errorf("%w; %w", port.ErrFileNotReplaced, leftFile("/c/.ff3-2.tmp"))
			},
			[]string{"y"},
			"cannot write the config file; cannot remove the temporary file /c/.ff3-2.tmp: denied; " +
				"it can contain the token; delete the temporary file" + left,
		},
		"the file cannot be prepared": {
			func() { s.ports.prepareErr = port.ErrFileUnusable }, nil, "cannot use the config file; nothing was changed",
		},
		"the last step fails after the keychain": {
			func() { s.ports.replaceErr = port.ErrFileNotReplaced }, nil, "the token is in the keychain, but ff3 cannot " +
				"write the config file; correct this and run 'ff3 init' again",
		},
		"the last step fails without the keychain": {
			func() { s.ports.readErr, s.ports.replaceErr = locked, port.ErrFileNotReplaced },
			[]string{"y"},
			"cannot write the config file",
		},
		"the last step fails after an unclear end": {
			func() {
				s.ports.storeErr = errors.Join(port.ErrMaybeStored, locked)
				s.ports.replaceErr = port.ErrFileNotReplaced
			},
			[]string{"y"},
			"cannot write the config file" + maybe,
		},
	} {
		s.Run(name, func() {
			tc.prepare()

			err := s.run(append([]string{"firefly.test", "secret:" + initToken}, tc.answers...)...)

			s.Require().EqualError(err, tc.want)
			s.Require().NotErrorIs(err, apperror.ErrUsage)
			s.NotContains(s.stderr, "Try it")
		})
	}
}

func (s *InitSuite) TestCancelled() {
	const want = "init was cancelled; nothing was changed"

	for name, lines := range map[string][]string{
		"at the address":              nil,
		"at the question about http":  {"http://firefly.test"},
		"at the token":                {"firefly.test"},
		"at the token, with Ctrl-C":   {"firefly.test", "abc\x03"},
		"at the address a second one": {"ftp://x"},
	} {
		s.Run(name, func() {
			s.Require().EqualError(s.run(lines...), want)
		})
	}

	s.Run("during a test", func() {
		ctx, cancel := context.WithCancel(s.T().Context())
		s.ports.probeErrs = []error{&port.TransportError{Cause: context.Canceled}}
		s.ports.info.Path = "x"
		svc := &cancelling{setupPorts: s.ports, cancel: cancel}
		var stderr bytes.Buffer
		prompt := cli.NewPrompt(&typist{lines: []string{"firefly.test\n"}}, &stderr, nil)

		err := handler.NewInitCommand(cli.IO{Err: &stderr}, prompt,
			domain.NewSetup(svc, svc, svc, domain.SetupOptions{}), s.opts).Run(ctx, nil)

		s.Require().EqualError(err, want)
		s.NotContains(stderr.String(), "No answer")
	})
}

// cancelling ends the context during the first test.
type cancelling struct {
	*setupPorts

	cancel context.CancelFunc
}

func (c *cancelling) Probe(ctx context.Context, address string) error {
	c.cancel()

	return c.setupPorts.Probe(ctx, address)
}

// TestCancelledWhileSaving covers a signal while the token goes into the file, which can leave the file with the token.
func (s *InitSuite) TestCancelledWhileSaving() {
	ctx, cancel := context.WithCancel(s.T().Context())
	s.ports.readErr = &port.KeychainError{Cause: errors.New("locked")}
	s.ports.beforeSave = func(token string) {
		if token == initToken {
			cancel()
		}
	}
	s.ports.discardErr = leftFile("/c/.ff3-1.tmp")

	err := s.runIn(ctx, "firefly.test", "secret:"+initToken, "y")

	const left = "cannot remove the temporary file /c/.ff3-1.tmp: denied; "
	s.Require().EqualError(err, "init was cancelled; "+left+"it can contain the token; delete the temporary file; "+left+
		"delete the temporary file; nothing was changed")
}

func TestInit(t *testing.T) {
	suite.Run(t, new(InitSuite))
}
