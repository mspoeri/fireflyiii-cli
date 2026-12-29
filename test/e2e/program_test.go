//go:build e2e

package e2e_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// program is the form in which a test run starts ff3.
type program interface {
	// requireThere fails the test with one clear message if there is no ff3 to run.
	requireThere(t *testing.T)
	// url returns the base URL of f as ff3 reaches it.
	url(f *firefly) string
	// inputPath returns the path under which ff3 reads the file name of [cliInput.files].
	inputPath(name string) string
	// run runs ff3 once with args and the input in, whose env is the whole environment, and returns its output. network
	// is the docker network of the instances.
	run(t *testing.T, network string, in cliInput, args ...string) dockerResult
	// command returns the command line that runs ff3 with nothing but env as its environment, for a script that adds the
	// arguments.
	command(t *testing.T, network string, env map[string]string) []string
}

// imageProgram runs the container image named by E2E_CLI_IMAGE, in a new container on the test network each time.
type imageProgram struct{}

// inputDir is the directory in the CLI container where the files of [cliInput] are mounted, read-only.
const inputDir = "/in"

func (imageProgram) requireThere(t *testing.T) {
	t.Helper()

	requireImage(t, envCLIImage)
}

func (imageProgram) url(f *firefly) string {
	return f.networkURL
}

func (imageProgram) inputPath(name string) string {
	return inputDir + "/" + name
}

func (imageProgram) run(t *testing.T, network string, in cliInput, args ...string) dockerResult {
	t.Helper()

	opts := containerOptions{network: network, env: in.env, stdin: in.stdin}
	if len(in.files) > 0 {
		opts.volumes = []string{writeInputs(t, in.files) + ":" + inputDir + ":ro"}
		// The directory is not readable by others; the CLI user reads it through the group of the test process.
		opts.groupAdd = strconv.Itoa(os.Getgid())
	}

	return runContainer(t, image(t, envCLIImage), opts, args...)
}

func (imageProgram) command(t *testing.T, network string, env map[string]string) []string {
	t.Helper()

	opts := containerOptions{network: network, env: env}

	return append([]string{"docker"}, containerArgs(image(t, envCLIImage), opts, nil)...)
}

// writeInputs writes files into a new directory of the test, readable by owner and group, and returns its path.
func writeInputs(t *testing.T, files map[string]string) string {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "in")
	require.NoError(t, os.Mkdir(dir, 0o750))
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	for name, content := range files {
		file, err := root.Create(name)
		require.NoError(t, err)
		_, err = file.WriteString(content)
		require.NoError(t, err)
		require.NoError(t, file.Close())
	}
	require.NoError(t, root.Close())

	return dir
}
