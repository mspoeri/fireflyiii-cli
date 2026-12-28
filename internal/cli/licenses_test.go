//go:build unit

package cli_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"testing/fstest"

	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

func (s *CLISuite) TestLicenses() {
	run := func(thirdParty fs.FS) (string, error) {
		stdout := &bytes.Buffer{}
		opts := cli.LicensesOptions{Notice: "the notice\n", License: "the license\n", ThirdParty: thirdParty}
		err := cli.NewLicensesCommand(cli.IO{Out: stdout}, opts).Run(s.T().Context(), nil)

		return stdout.String(), err
	}

	s.Run("prints the notice, the license and every third-party file under its name", func() {
		out, err := run(fstest.MapFS{
			"example.com/b/LICENSE": {Data: []byte("license of b\n")},
			"example.com/a/NOTICE":  {Data: []byte("notice of a\n")},
			"example.com/a/LICENSE": {Data: []byte("license of a\n")},
		})

		s.Require().NoError(err)
		s.Equal(`the notice

================================================================================
LICENSE
================================================================================

the license

================================================================================
example.com/a/LICENSE
================================================================================

license of a

================================================================================
example.com/a/NOTICE
================================================================================

notice of a

================================================================================
example.com/b/LICENSE
================================================================================

license of b
`, out)
	})

	s.Run("reports a file that cannot be read", func() {
		dir := s.T().TempDir()
		s.Require().NoError(os.Symlink("missing", filepath.Join(dir, "LICENSE")))

		_, err := run(os.DirFS(dir))

		s.Require().ErrorIs(err, fs.ErrNotExist)
		s.Require().ErrorContains(err, "third-party licenses: read: ")
	})

	s.Run("reports a directory that cannot be read", func() {
		_, err := run(os.DirFS(filepath.Join(s.T().TempDir(), "missing")))

		s.Require().ErrorIs(err, fs.ErrNotExist)
	})
}
