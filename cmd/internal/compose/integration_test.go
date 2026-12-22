//go:build integration

package compose_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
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

func TestIntegration(t *testing.T) {
	suite.Run(t, new(IntegrationSuite))
}
