//go:build unit

package licenses_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/licenses"
)

type LicensesSuite struct {
	suite.Suite
}

func (s *LicensesSuite) TestLicense() {
	original, err := os.ReadFile("../../LICENSE")
	s.Require().NoError(err)

	if licenses.License != string(original) {
		s.Fail("internal/licenses/LICENSE differs from LICENSE in the root")
	}
}

func (s *LicensesSuite) TestModules() {
	licenseFile := regexp.MustCompile(`(?i)^(licen[sc]e|notice|copying)`)

	for _, goos := range []string{"linux", "darwin"} {
		cmd := exec.CommandContext(s.T().Context(), "go", "list", "-deps", "-f",
			"{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}", "../../cmd/ff3")
		cmd.Env = append(cmd.Environ(), "CGO_ENABLED=0", "GOOS="+goos)
		modules, err := cmd.Output()
		s.Require().NoError(err)
		s.Require().NotEmpty(strings.Fields(string(modules)))

		for line := range strings.Lines(string(modules)) {
			module, dir, found := strings.Cut(strings.TrimSpace(line), " ")
			if !found {
				continue
			}
			entries, err := os.ReadDir(dir)
			s.Require().NoError(err)
			copies := 0
			for _, entry := range entries {
				if !licenseFile.MatchString(entry.Name()) || filepath.Ext(entry.Name()) == ".go" {
					continue
				}
				original, err := os.ReadFile(filepath.Clean(filepath.Join(dir, entry.Name())))
				s.Require().NoError(err)
				text, err := licenses.ThirdParty.ReadFile("third_party/" + module + "/" + entry.Name())
				s.Require().NoError(err, "copy %s from %s", entry.Name(), dir)
				if !bytes.Equal(text, original) {
					s.Failf("a license has changed", "copy %s from %s", entry.Name(), dir)
				}
				copies++
			}
			s.Positive(copies, "%s has no license file", dir)
		}
	}
}

func TestLicenses(t *testing.T) {
	suite.Run(t, new(LicensesSuite))
}
