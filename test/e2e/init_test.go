//go:build e2e

package e2e_test

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const (
	// debianImage is a system with a shell and with packages for a keyring; the image of the CLI has neither. Its user is
	// root.
	debianImage = "debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979"
	// keyringInstallTimeout covers the download of the packages. It takes about 20 seconds.
	keyringInstallTimeout = 5 * time.Minute
	// keyringBus is the variable with the address of the session bus in the container with the keyring.
	keyringBus = "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/session-bus"
	// keyringConfigFile is the config file of root, who runs ff3 in that container.
	keyringConfigFile = "/root/.config/" + configFileName

	// tokenStartLength is how much of a token the tests look for in an output: a program that shows it could wrap it.
	tokenStartLength = 20
)

// InitSuite covers `ff3 init`, which asks for the address and the token and stores them. No test reaches the keychain
// of the host: ff3 runs only in containers, and the one with a keyring has its own session bus.
type InitSuite struct {
	groupSuite
}

// removeAfterwards removes the docker object of kind, such as volume, when the test ends.
func (s *InitSuite) removeAfterwards(kind, name string) {
	s.T().Helper()

	t := s.T()
	t.Cleanup(func() {
		res, err := docker(context.WithoutCancel(t.Context()), kind, "rm", "--force", name)
		if err != nil || res.exitCode != 0 {
			t.Errorf("remove %s %s: %v %s", kind, name, err, res.stderr)
		}
	})
}

// connect answers the questions of `ff3 init` in term up to the test of the connection to the shared instance.
func (s *InitSuite) connect(term *terminal) {
	s.T().Helper()

	shared := s.env.shared
	term.answer(s.T(), "Address of Firefly III, as in the browser: ", shared.networkURL+"/")
	term.answer(s.T(), "The token would be sent unencrypted. Use http anyway? [y/N]", "y")
	term.waitFor(s.T(), "Firefly III answers at "+shared.networkURL)
	term.paste(s.T(), "Token (not shown): ", shared.token)
	term.waitFor(s.T(), "Connected to Firefly III ")
}

// requireConfig requires that the config file content has the address of the shared instance and token, and nothing
// else.
func (s *InitSuite) requireConfig(content, token string) {
	s.T().Helper()

	var config map[string]string
	s.Require().NoError(yaml.Unmarshal([]byte(content), &config), content)
	s.Equal(map[string]string{"url": s.env.shared.networkURL, "token": token}, config)
}

// startKeyring starts a container on the test network with the program of the CLI image as `ff3`, a session bus at
// keyringBus and an unlocked, empty keyring of GNOME. It returns the name of the container, which is removed when the
// test ends.
func (s *InitSuite) startKeyring() string {
	s.T().Helper()

	name := s.env.network + "-keyring-" + randomSuffix()
	source := name + "-source"
	s.removeAfterwards("container", source)
	s.removeAfterwards("container", name)

	program := filepath.Join(s.T().TempDir(), "ff3")
	mustDocker(s.T(), "create", "--name", source, "--label", e2eLabel, setting(s.T(), envCLIImage))
	mustDocker(s.T(), "cp", source+":/app", program)
	mustDocker(s.T(), "run", "--detach", "--name", name, "--network", s.env.network, "--label", e2eLabel,
		debianImage, "sleep", "infinity")
	mustDocker(s.T(), "cp", program, name+":/usr/local/bin/ff3")

	res, err := execute(s.T().Context(), keyringInstallTimeout, "", "docker", "exec",
		"--env", "DEBIAN_FRONTEND=noninteractive", name, "sh", "-ec",
		`apt-get -o Acquire::Retries=5 update
		apt-get -o Acquire::Retries=5 install --yes --no-install-recommends dbus-bin dbus-daemon gnome-keyring`)
	s.Require().NoError(err)
	s.Require().Zero(res.exitCode, "install the keyring:\n%s%s", res.stdout, res.stderr)

	// The keyring gets its password from standard input. It is ready when it has its name on the bus.
	res, err = execute(s.T().Context(), dockerTimeout, "password", "docker", "exec", "--interactive",
		"--env", keyringBus, name, "timeout", "60", "sh", "-ec",
		`dbus-daemon --session --fork --address="$DBUS_SESSION_BUS_ADDRESS"
		gnome-keyring-daemon --unlock --components=secrets
		until dbus-send --session --print-reply --dest=org.freedesktop.DBus / org.freedesktop.DBus.NameHasOwner \
			string:org.freedesktop.secrets | grep -q 'boolean true'; do sleep 0.1; done`)
	s.Require().NoError(err)
	s.Require().Zero(res.exitCode, "start the keyring:\n%s%s", res.stdout, res.stderr)

	return name
}

// TestFile uses the image of the CLI, which has no keychain, so the token can only go into the config file.
func (s *InitSuite) TestFile() {
	s.Run("without a keychain init saves the token in the config file, and the next container uses it", func() {
		name := s.env.network + "-init-" + randomSuffix()
		s.removeAfterwards("volume", name)
		s.removeAfterwards("container", name)
		mustDocker(s.T(), "volume", "create", "--label", e2eLabel, name)
		home := []string{name + ":/home/nonroot"}

		term := startTerminal(s.T(), containerArgs(setting(s.T(), envCLIImage), containerOptions{
			name: name, network: s.env.network, volumes: home, terminal: true,
		}, []string{"init"})...)
		s.connect(term)
		term.waitFor(s.T(), "The keychain cannot be used: ")
		term.answer(s.T(), "Save the token in the config file instead?", "y")
		output := term.requireSuccess(s.T())

		s.NotContains(output, s.env.shared.token[:tokenStartLength])
		file := runContainer(s.T(), debianImage, containerOptions{volumes: home},
			"sh", "-ec", `stat --format %a "$1"; cat "$1"`, "sh", homeConfigDir+"/"+configFileName)
		s.Require().Zero(file.exitCode, file.stderr)
		mode, content, _ := strings.Cut(file.stdout, "\n")
		s.Equal("600", mode, "permissions of the config file")
		s.requireConfig(content, s.env.shared.token)

		about := s.requireJSON(runContainer(s.T(), setting(s.T(), envCLIImage), containerOptions{
			network: s.env.network, volumes: home,
		}, "about", "get"))
		s.Equal("pgsql", s.str(about, "data", "driver"))
	})
}

func (s *InitSuite) TestKeyring() {
	name := s.startKeyring()

	s.Run("init saves the token in the keyring, and the next command reads it there", func() {
		term := startTerminal(s.T(), "exec", "--interactive", "--tty", "--env", keyringBus, name, "ff3", "init")
		s.connect(term)
		term.waitFor(s.T(), "Saved the token in the keychain, and the address in "+keyringConfigFile+".")
		output := term.requireSuccess(s.T())

		s.NotContains(output, s.env.shared.token[:tokenStartLength])
		s.requireConfig(mustDocker(s.T(), "exec", name, "cat", keyringConfigFile), "keychain")

		res, err := docker(s.T().Context(), "exec", "--env", keyringBus, name, "ff3", "about", "get")
		s.Require().NoError(err)
		s.Equal("pgsql", s.str(s.requireJSON(res), "data", "driver"))
	})
}
