//go:build e2e

package e2e_test

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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

	return runContainer(t, setting(t, envCLIImage), opts, args...)
}

func (imageProgram) command(t *testing.T, network string, env map[string]string) []string {
	t.Helper()

	opts := containerOptions{network: network, env: env}

	return append([]string{"docker"}, containerArgs(setting(t, envCLIImage), opts, nil)...)
}

// envCLIBinary names the environment variable with the absolute path of the program that [binaryProgram] runs.
const envCLIBinary = "E2E_CLI_BINARY"

// binaryProgram runs the program named by E2E_CLI_BINARY as a process of the machine that runs the tests. It gets no
// variable of the test process, so that no FIREFLY_* setting of the developer has an effect, and it runs in a directory
// of its own.
type binaryProgram struct{}

func (binaryProgram) requireThere(t *testing.T) {
	t.Helper()

	path := setting(t, envCLIBinary)
	require.True(t, filepath.IsAbs(path), "%s must be an absolute path: %s", envCLIBinary, path)
	res := binaryProgram{}.run(t, "", cliInput{}, "version")
	require.Zero(t, res.exitCode, "%s version: %s", path, res.stderr)
	t.Logf("test %s: %s", path, strings.TrimSpace(res.stdout))
}

func (binaryProgram) url(f *firefly) string {
	return f.hostURL
}

// inputPath returns the name alone, because ff3 runs in the directory of the files.
func (binaryProgram) inputPath(name string) string {
	return name
}

func (binaryProgram) run(t *testing.T, _ string, in cliInput, args ...string) dockerResult {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), dockerTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, setting(t, envCLIBinary), args...)
	cmd.Env = environment(in.env)
	cmd.Dir = writeInputs(t, in.files)
	res, err := capture(cmd, in.stdin)
	require.NoError(t, err)

	return res
}

func (binaryProgram) command(t *testing.T, _ string, env map[string]string) []string {
	t.Helper()

	return slices.Concat([]string{"env", "-i"}, environment(env), []string{setting(t, envCLIBinary)})
}

// environment returns env as `name=value` entries, sorted. It is never nil, which would mean the environment of the
// test process to [exec.Cmd].
func environment(env map[string]string) []string {
	entries := make([]string, 0, len(env))
	for _, name := range slices.Sorted(maps.Keys(env)) {
		entries = append(entries, name+"="+env[name])
	}

	return entries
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
