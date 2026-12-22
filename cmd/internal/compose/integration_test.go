//go:build integration

package compose_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
)

type IntegrationSuite struct {
	suite.Suite
}

func (s *IntegrationSuite) TestRealCLI() {
	s.Run("reads the config file from the file system", func() {
		path := filepath.Join(s.T().TempDir(), "firefly.yaml")
		s.Require().NoError(os.WriteFile(path, []byte("version:\n  short: true\n"), 0o600))
		var stdout, stderr bytes.Buffer

		err := compose.RunCLI(s.T().Context(), compose.CLIProcess{
			Args:      []string{"--config", path, "version"},
			LookupEnv: func(string) (string, bool) { return "", false },
			ReadFile:  os.ReadFile,
			Stdout:    &stdout,
			Stderr:    &stderr,
		})

		s.Require().NoError(err, stderr.String())
		s.Regexp(`^\S+\n$`, stdout.String(), "short version from the file")
	})
}

// sampleArgs returns a command line for spec with a value for every argument and every flag.
func sampleArgs(spec *cli.OperationSpec) []string {
	args := make([]string, 0, len(spec.Params)+len(spec.Args)+2)
	args = append(args, spec.Group, spec.Verb)
	for _, param := range spec.Params {
		var value string
		switch {
		case len(param.Enum) > 0:
			value = param.Enum[0]
		case param.Type == "integer", param.Type == "number":
			value = "7"
		case param.Type == "boolean":
			value = "true"
		default:
			value = "2026-01-31"
		}
		args = append(args, "--"+param.Flag+"="+value)
	}
	for range spec.Args {
		args = append(args, "7")
	}

	return args
}

// TestEveryOperation runs every enabled operation of the Firefly III API through the real composition against a local
// server, with the settings from the environment, the config file and a flag.
func (s *IntegrationSuite) TestEveryOperation() {
	const token = "s3cret-t0ken"
	var got *http.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer server.Close()
	configFile := filepath.Join(s.T().TempDir(), "firefly.yaml")
	s.Require().NoError(os.WriteFile(configFile, []byte("token: "+token+"\n"), 0o600))

	operations := compose.FireflyAdapter(slog.New(slog.DiscardHandler), config.Firefly{}).Operations()
	if len(operations) == 0 {
		s.T().Skip("no operation is enabled in api/firefly-iii/operations.yaml yet")
	}
	specs := handler.FireflySpecs(operations)
	for i := range specs {
		spec := &specs[i]
		s.Run(spec.Group+" "+spec.Verb, func() {
			var stdout, stderr bytes.Buffer
			err := compose.RunCLI(s.T().Context(), compose.CLIProcess{
				Args: append([]string{"--config", configFile, "--timeout", "5s", "--log-level", "debug"},
					sampleArgs(spec)...),
				LookupEnv: func(key string) (string, bool) { return server.URL, key == "FIREFLY_URL" },
				ReadFile:  os.ReadFile,
				Stdin:     strings.NewReader("{}"),
				Stdout:    &stdout,
				Stderr:    &stderr,
			})

			s.Require().NoError(err)
			s.Equal("{\"ok\":true}\n", stdout.String())
			s.True(strings.HasPrefix(got.URL.Path, "/api/v1/"+spec.Group), got.URL.Path)
			s.Equal("Bearer "+token, got.Header.Get("Authorization"))
			s.Contains(stderr.String(), "firefly api call")
			s.NotContains(stderr.String(), token)
		})
	}
}

func TestIntegration(t *testing.T) {
	suite.Run(t, new(IntegrationSuite))
}
