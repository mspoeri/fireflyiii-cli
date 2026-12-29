//go:build e2e

package e2e_test

import (
	"os"
	"strconv"
)

const (
	// configFileName is the name of the config file in its default places.
	configFileName = "ff3.yaml"
	// homeConfigDir is the default directory of the config file in the CLI container.
	homeConfigDir = "/home/nonroot/.config"
)

// ConfigFileSuite covers the default place of the config file in the image, which depends on the home directory of its
// user.
type ConfigFileSuite struct {
	groupSuite
}

func (s *ConfigFileSuite) TestDefaultPlace() {
	shared := s.env.shared

	s.Run("the file in ~/.config is read", func() {
		content := "---\nurl: " + shared.networkURL + "\ntoken: " + shared.token + "\n"

		about := s.requireJSON(runContainer(s.T(), setting(s.T(), envCLIImage), containerOptions{
			network:  s.env.network,
			volumes:  []string{writeInputs(s.T(), map[string]string{configFileName: content}) + ":" + homeConfigDir + ":ro"},
			groupAdd: strconv.Itoa(os.Getgid()),
		}, "about", "get"))

		s.Equal("pgsql", s.str(about, "data", "driver"))
	})
}
