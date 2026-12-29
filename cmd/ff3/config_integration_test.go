//go:build integration

package main_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
)

// home returns a home directory with content as the config file in its default place.
func (s *ProcessSuite) home(content string) string {
	s.T().Helper()
	dir := s.T().TempDir()
	s.Require().NoError(os.Mkdir(filepath.Join(dir, ".config"), 0o700))
	s.Require().NoError(os.WriteFile(filepath.Join(dir, ".config", "ff3.yaml"), []byte(content), 0o600))

	return dir
}

// TestDefaultConfigFile covers what the main passes on: the variables of the system, and the look for the file.
func (s *ProcessSuite) TestDefaultConfigFile() {
	s.Run("address and token come from the file", func() {
		sent := make(chan string, 1)
		server := s.serve(func(w http.ResponseWriter, r *http.Request) {
			sent <- r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, "{}")
		})
		home := s.home("url: " + server.URL + "\ntoken: " + token + "\n")

		p := s.start([]string{"HOME=" + home}, "about", "get")
		out, code := s.finish(p)

		s.Equal(0, code, p.stderr)
		s.Equal("{}\n", out)
		s.Equal("Bearer "+token, <-sent)
	})

	s.Run("a home directory that is none is no error", func() {
		p := s.start([]string{"HOME=" + os.DevNull}, "version")
		_, code := s.finish(p)

		s.Equal(0, code, p.stderr)
		s.Empty(p.stderr.String())
	})

	s.Run("a link that leads nowhere is an error", func() {
		home := s.home("")
		file := filepath.Join(home, ".config", "ff3.yaml")
		s.Require().NoError(os.Remove(file))
		s.Require().NoError(os.Symlink("missing", file))

		p := s.start([]string{"HOME=" + home}, "version")
		_, code := s.finish(p)

		s.Equal(2, code)
		s.Equal("error: load configuration: invalid config file: open "+file+": no such file or directory\n",
			p.stderr.String())
	})
}
