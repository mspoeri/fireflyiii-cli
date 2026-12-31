//go:build integration

package compose_test

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/zalando/go-keyring"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/exitcode"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

const (
	storedToken = "st0red-t0ken"
	// inKeychain is the value of the setting token that refers to the keychain.
	inKeychain = "keychain"
)

// KeychainWireSuite runs the real composition with a keychain of the test against a local server, and checks when the
// keychain is opened and which token arrives. The real keychain is never used.
type KeychainWireSuite struct {
	suite.Suite

	server *httptest.Server
	// entries is the keychain: the tokens by account.
	entries map[string]string
	opened  int
	// sent holds the header with the token of every request.
	sent []string
}

func (s *KeychainWireSuite) SetupTest() { s.setup() }

func (s *KeychainWireSuite) SetupSubTest() { s.setup() }

// setup starts a server of its own for every test and puts the token for it into the keychain.
func (s *KeychainWireSuite) setup() {
	s.opened, s.sent = 0, nil
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The program waits for the answer, so nothing else touches the list now.
		s.sent = append(s.sent, r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/bills/1" {
			fmt.Fprint(w, `{"data":{"attributes":{}}}`)

			return
		}
		fmt.Fprint(w, `{"data":[]}`)
	}))
	s.T().Cleanup(s.server.Close)
	s.entries = map[string]string{s.server.URL: storedToken}
}

// result is what a run has given.
type result struct {
	stdout, stderr string
	err            error
}

// run runs the CLI with the variables and with stdin as standard input.
func (s *KeychainWireSuite) run(vars map[string]string, stdin string, args ...string) result {
	s.T().Helper()
	var stdout, stderr bytes.Buffer
	err := compose.RunCLI(s.T().Context(), &compose.CLIProcess{
		Args: args,
		LookupEnv: func(key string) (string, bool) {
			v, ok := vars[key]

			return v, ok
		},
		ReadFile: os.ReadFile,
		Lstat:    os.Lstat,
		OpenFile: func(name string) (io.ReadCloser, error) { return os.Open(filepath.Clean(name)) },
		StatFile: func(name string) (fs.FileInfo, error) { return os.Stat(filepath.Clean(name)) },
		Stdin:    strings.NewReader(stdin),
		GetSecret: func(_, account string) (string, error) {
			s.opened++
			token, ok := s.entries[account]
			if !ok {
				return "", keyring.ErrNotFound
			}

			return token, nil
		},
		Stdout: &stdout,
		Stderr: &stderr,
	})

	return result{stdout: stdout.String(), stderr: stderr.String(), err: err}
}

// TestWhenOpened covers every kind of call with a token that is in the keychain. The keychain is opened
// for every command of Firefly III, but only if the command line is right.
func (s *KeychainWireSuite) TestWhenOpened() {
	for name, tc := range map[string]struct {
		args   []string
		stdin  string
		url    string // the address of the server if it is empty
		opened int
		sent   int
		code   int
	}{
		"version":           {args: []string{"version"}},
		"licenses":          {args: []string{"licenses"}},
		"help":              {args: []string{"help"}},
		"init":              {args: []string{"init"}, code: 2}, // it needs a terminal
		"help of a command": {args: []string{"help", "about", "get"}},
		"--help":            {args: []string{"about", "get", "--help"}},
		"--help of a group": {args: []string{"about", "--help"}},
		"--print-fields":    {args: []string{"users", "store", "--print-fields"}, opened: 1},
		"no command":        {code: 2},
		"unknown command":   {args: []string{"nope"}, code: 2},
		"missing verb":      {args: []string{"about"}, code: 2},
		"unknown verb":      {args: []string{"about", "nope"}, code: 2},
		"unknown flag":      {args: []string{"about", "get", "--nope"}, code: 2},
		"missing argument":  {args: []string{"accounts", "get"}, code: 2},
		"missing --yes":     {args: []string{"data", "destroy", "--objects", "accounts"}, code: 2},
		"dry run":           {args: []string{"categories", "store", "--dry-run"}, stdin: `{"name":"x"}`, opened: 1},
		"refused change": {
			args: []string{"--read-only", "categories", "store"}, stdin: `{"name":"x"}`, opened: 1, code: 2,
		},
		"another token":        {args: []string{"--token", "t", "about", "get"}, sent: 1},
		"no address":           {args: []string{"--url", "", "about", "get"}, code: 2},
		"no http address":      {args: []string{"about", "get"}, url: "ftp://x", code: 2},
		"negative timeout":     {args: []string{"--timeout", "-1s", "about", "get"}, opened: 1, code: 2},
		"reading":              {args: []string{"about", "get"}, opened: 1, sent: 1},
		"reading in read-only": {args: []string{"--read-only", "about", "get"}, opened: 1, sent: 1},
		"change":               {args: []string{"categories", "store"}, stdin: `{"name":"x"}`, opened: 1, sent: 1},
		"batch":                {args: []string{"about", "get", "--batch"}, stdin: "{}\n{}\n", opened: 1, sent: 2},
		"invalid JSON":         {args: []string{"categories", "store"}, stdin: "{bad", opened: 1, code: 2},
		"invalid ID":           {args: []string{"accounts", "get", "abc"}, opened: 1, code: 2},
		"missing input file":   {args: []string{"categories", "store", "/nonexistent/x.json"}, opened: 1, code: 1},
		"report that looks up an ID": {
			args:   []string{"insight", "expense-bill", "--start", "2026-01-01", "--end", "2026-01-31", "--bills", "1"},
			opened: 1, sent: 2,
		},
		"dry run of a tool": { // it ends because the list of link types is empty
			args: []string{"tools", "link-transactions", "--type", "Refund", "--dry-run", "1", "2"}, opened: 1, sent: 1, code: 1,
		},
	} {
		s.Run(name, func() {
			vars := map[string]string{"FIREFLY_URL": s.server.URL, "FIREFLY_TOKEN": inKeychain}
			if tc.url != "" {
				vars["FIREFLY_URL"] = tc.url
			}

			got := s.run(vars, tc.stdin, tc.args...)

			if tc.code == 0 {
				s.Require().NoError(got.err)
			} else {
				s.Require().Error(got.err)
				s.Equal(tc.code, exitcode.Of(got.err), got.err)
			}
			s.Equal(tc.opened, s.opened, "looks into the keychain")
			s.Len(s.sent, tc.sent, "%v", got.err)
			for _, header := range s.sent {
				s.Equal(tc.opened == 1, header == "Bearer "+storedToken)
				s.NotContains(header, inKeychain)
			}
		})
	}
}

// TestNoToken covers that a keychain without a token hides neither the help nor a mistake in the command line.
func (s *KeychainWireSuite) TestNoToken() {
	for name, tc := range map[string]struct {
		args   []string
		stdout string
		err    string
	}{
		"--help":          {args: []string{"about", "get", "--help"}, stdout: "Usage: ff3 [global flags] about get "},
		"unknown command": {args: []string{"nope"}, err: `unknown command "nope"`},
		"unknown verb":    {args: []string{"about", "nope"}, err: `unknown command "about nope"`},
	} {
		s.Run(name, func() {
			s.entries = nil

			got := s.run(map[string]string{"FIREFLY_URL": s.server.URL, "FIREFLY_TOKEN": inKeychain}, "", tc.args...)

			if tc.err == "" {
				s.Require().NoError(got.err)
			} else {
				s.Require().ErrorIs(got.err, apperror.ErrUsage)
				s.Require().ErrorContains(got.err, tc.err)
			}
			s.Contains(got.stdout, tc.stdout)
			s.Zero(s.opened)
			s.Empty(s.sent)
		})
	}
}

// TestSources covers the word in every source of the setting, and that a token in a source that wins is used instead.
func (s *KeychainWireSuite) TestSources() {
	home := s.T().TempDir()
	s.Require().NoError(os.WriteFile(filepath.Join(home, "ff3.yaml"), []byte("token: keychain\n"), 0o600))

	for name, tc := range map[string]struct {
		vars map[string]string
		args []string
		want string
	}{
		"the file":     {want: storedToken},
		"the variable": {vars: map[string]string{"FIREFLY_TOKEN": inKeychain, "XDG_CONFIG_HOME": ""}, want: storedToken},
		"the flag over a variable": {
			vars: map[string]string{"FIREFLY_TOKEN": "of-env"}, args: []string{"--token", inKeychain}, want: storedToken,
		},
		"a variable over the file": {vars: map[string]string{"FIREFLY_TOKEN": "of-env"}, want: "of-env"},
	} {
		s.Run(name, func() {
			vars := map[string]string{"FIREFLY_URL": s.server.URL, "XDG_CONFIG_HOME": home}
			maps.Copy(vars, tc.vars)

			got := s.run(vars, "", append(tc.args, "about", "get")...)

			s.Require().NoError(got.err)
			s.Equal([]string{"Bearer " + tc.want}, s.sent)
		})
	}
}

// TestOtherAddress covers that a token never goes to another address than the one it was stored for.
func (s *KeychainWireSuite) TestOtherAddress() {
	vars := map[string]string{"FIREFLY_URL": "https://firefly.test", "FIREFLY_TOKEN": inKeychain}
	s.entries = map[string]string{"https://firefly.test": storedToken}

	got := s.run(vars, "", "--url", s.server.URL, "about", "get")

	s.Require().EqualError(got.err, "invalid configuration: the keychain has no token for "+
		s.server.URL+"; run 'ff3 init', or set FIREFLY_TOKEN")
	s.Equal(1, s.opened)
	s.Empty(s.sent)
}

// TestHidden covers the log and the error of a server that sends the token back.
func (s *KeychainWireSuite) TestHidden() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"message":"no rights with Bearer `+storedToken+`"}`)
	}))
	defer server.Close()
	s.entries[server.URL] = storedToken
	vars := map[string]string{"FIREFLY_URL": server.URL, "FIREFLY_TOKEN": inKeychain}

	got := s.run(vars, "", "--log-level", "debug", "about", "get")

	s.Require().EqualError(got.err, "firefly api: forbidden: no rights with Bearer [token]")
	s.Contains(got.stderr, "firefly api call")
	s.NotContains(got.stderr, storedToken)
	s.Empty(got.stdout)
}

func TestKeychainWire(t *testing.T) {
	suite.Run(t, new(KeychainWireSuite))
}
