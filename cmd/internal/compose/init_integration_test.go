//go:build integration

package compose_test

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/zalando/go-keyring"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
)

const (
	typedToken = "typ3d-t0ken"
	// pasted is the token as a terminal marks a pasted text, and the Enter key.
	pasted = "\x1b[200~" + typedToken + "\x1b[201~\r"
)

// linesReader gives one line with every read at most, as a terminal does.
type linesReader struct{ lines []string }

func (r *linesReader) Read(p []byte) (int, error) {
	if len(r.lines) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.lines[0])
	if r.lines[0] = r.lines[0][n:]; r.lines[0] == "" {
		r.lines = r.lines[1:]
	}

	return n, nil
}

// InitWireSuite runs init and the command after it with the real composition, real files, a keychain of the test and
// local servers. The real keychain is never used.
type InitWireSuite struct {
	suite.Suite

	home    string
	entries map[string]string
	noStore bool // the keychain cannot be used
}

func (s *InitWireSuite) SetupTest() { s.setup() }

func (s *InitWireSuite) SetupSubTest() { s.setup() }

func (s *InitWireSuite) setup() {
	s.home, s.entries, s.noStore = s.T().TempDir(), map[string]string{}, false
}

// run runs the CLI at a terminal at which the user types the lines.
func (s *InitWireSuite) run(lines []string, args ...string) result {
	s.T().Helper()
	var stdout, stderr bytes.Buffer
	err := compose.RunCLI(s.T().Context(), &compose.CLIProcess{
		Args: args,
		LookupEnv: func(key string) (string, bool) {
			if key == "HOME" {
				return s.home, true
			}

			return "", false
		},
		ReadFile:         os.ReadFile,
		Lstat:            os.Lstat,
		OpenFile:         func(name string) (io.ReadCloser, error) { return os.Open(filepath.Clean(name)) },
		StatFile:         func(name string) (fs.FileInfo, error) { return os.Stat(filepath.Clean(name)) },
		Stdin:            &linesReader{lines: lines},
		StdinIsTerminal:  true,
		StderrIsTerminal: true,
		HideInput:        func() (func() error, error) { return func() error { return nil }, nil },
		GetSecret: func(_, account string) (string, error) {
			token, ok := s.entries[account]
			switch {
			case s.noStore:
				return "", io.ErrUnexpectedEOF
			case !ok:
				return "", keyring.ErrNotFound
			default:
				return token, nil
			}
		},
		SetSecret: func(_, account, token string) error {
			s.entries[account] = token

			return nil
		},
		Stdout: &stdout,
		Stderr: &stderr,
	})
	s.NotContains(stdout.String()+stderr.String(), typedToken)
	if err != nil {
		s.NotContains(err.Error(), typedToken)
	}

	return result{stdout: stdout.String(), stderr: stderr.String(), err: err}
}

// firefly starts a server that answers like Firefly III and knows typedToken. It returns its address and the headers
// with the token of all requests.
func (s *InitWireSuite) firefly() (string, *[]string) {
	s.T().Helper()

	return s.serve(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer "+typedToken {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"message":"Unauthenticated.","exception":"AuthenticationException"}`)

			return
		}
		fmt.Fprint(w, `{"data":{"version":"6.7.23"}}`)
	})
}

func (s *InitWireSuite) serve(handler http.HandlerFunc) (string, *[]string) {
	s.T().Helper()
	var sent []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The program waits for the answer, so nothing else touches the list now.
		sent = append(sent, r.Header.Get("Authorization"))
		handler(w, r)
	}))
	s.T().Cleanup(server.Close)

	return server.URL, &sent
}

func (s *InitWireSuite) file() string {
	s.T().Helper()
	path := filepath.Join(s.home, ".config", "ff3.yaml")
	info, err := os.Stat(path)
	s.Require().NoError(err)
	s.Equal(fs.FileMode(0o600), info.Mode())
	data, err := os.ReadFile(filepath.Clean(path))
	s.Require().NoError(err)

	return string(data)
}

func (s *InitWireSuite) TestSetUp() {
	s.Run("token in the keychain, then a command that uses it", func() {
		address, sent := s.firefly()

		got := s.run([]string{address + "\n", pasted}, "--log-level", "debug", "init")

		s.Require().NoError(got.err)
		s.Empty(got.stdout)
		s.Contains(got.stderr, "firefly api call")
		s.Equal([]string{"", "", "Bearer " + typedToken}, *sent, "the token follows a refusal without it")
		s.Equal(map[string]string{address: typedToken}, s.entries)
		s.Equal("---\nurl: "+address+"\ntoken: keychain\n", s.file())

		got = s.run(nil, "about", "get")

		s.Require().NoError(got.err)
		s.JSONEq(`{"data":{"version":"6.7.23"}}`, got.stdout)
	})

	s.Run("token in the file, then in the keychain with a second init that keeps it", func() {
		address, _ := s.firefly()
		s.noStore = true

		got := s.run([]string{address + "\n", pasted, "y\n"}, "init")

		s.Require().NoError(got.err)
		s.Empty(s.entries)
		s.Equal("---\nurl: "+address+"\ntoken: "+typedToken+"\n", s.file())
		s.Require().NoError(s.run(nil, "about", "get").err)

		s.noStore = false
		got = s.run([]string{"\n", "\x1b[200~keep\x1b[201~\r"}, "init")

		s.Require().NoError(got.err)
		s.Equal(map[string]string{address: typedToken}, s.entries)
		s.Equal("---\nurl: "+address+"\ntoken: keychain\n", s.file())
	})

	s.Run("a dry run leaves nothing behind", func() {
		address, _ := s.firefly()

		got := s.run([]string{address + "\n", pasted}, "init", "--dry-run")

		s.Require().NoError(got.err)
		s.JSONEq(`{"command":"init","result":"planned","config":"`+filepath.Join(s.home, ".config", "ff3.yaml")+
			`","url":"`+address+`","token":"keychain"}`, got.stdout)
		s.Empty(s.entries)
		s.NoDirExists(filepath.Join(s.home, ".config"))
	})
}

// TestExistingFile covers the settings of the file: they apply to init, also the read-only mode, and stay.
func (s *InitWireSuite) TestExistingFile() {
	address, _ := s.firefly()
	path := filepath.Join(s.home, "mine.yaml")
	s.Require().NoError(os.WriteFile(path, []byte("# mine\nurl: "+address+"\nread-only: true\n"), 0o600))

	got := s.run([]string{"\n", pasted}, "--config", path, "init")

	s.Require().NoError(got.err)
	data, err := os.ReadFile(filepath.Clean(path))
	s.Require().NoError(err)
	s.Equal("---\n# mine\nurl: "+address+"\nread-only: true\ntoken: keychain\n", string(data))
}

// TestAliasBeforeKeychain covers that a file that cannot be changed is noticed before the first question.
func (s *InitWireSuite) TestAliasBeforeKeychain() {
	address, _ := s.firefly()
	path := filepath.Join(s.home, "alias.yaml")
	const content = "url: &a info\nlog-level: *a\n"
	s.Require().NoError(os.WriteFile(path, []byte(content), 0o600))

	got := s.run([]string{address + "\n", pasted}, "--config", path, "init")

	s.Require().ErrorContains(got.err, "cannot change the config file: another line refers to url or token by an alias; "+
		"correct "+path+" and run 'ff3 init' again")
	s.NotContains(got.stderr, "Address of Firefly III")
	s.Empty(s.entries)
	data, err := os.ReadFile(filepath.Clean(path))
	s.Require().NoError(err)
	s.Equal(content, string(data))
}

// TestOtherServers covers that no server but one that answers like Firefly III gets the token.
func (s *InitWireSuite) TestOtherServers() {
	for name, handler := range map[string]http.HandlerFunc{
		"answers everybody": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"data":{"version":"6.7.23"}}`)
		},
		"redirects": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", http.StatusFound) },
		"fails":     func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
	} {
		s.Run(name, func() {
			address, sent := s.serve(handler)

			// After a failure of the server, the user saves the token without a test. Otherwise the first line is wrong at
			// the question for the address, and the user gives up.
			got := s.run([]string{address + "\n", "ftp://y\n", "y\n", pasted}, "init")

			s.Require().NotEmpty(*sent)
			for _, header := range *sent {
				s.Empty(header, "%s", got.stderr)
			}
		})
	}
}

func TestInitWire(t *testing.T) {
	suite.Run(t, new(InitWireSuite))
}
