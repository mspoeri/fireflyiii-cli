//go:build e2e

// Package e2e_test runs ff3 against a real Firefly III. It has two classes of tests (docs/development.md, "Tests"):
//   - The end-to-end tests, TestFirefly and TestCLISuite, run the container image named by E2E_CLI_IMAGE (build it with
//     `make docker`) with the docker CLI.
//   - The contract tests, TestContract, run the program named by E2E_CLI_BINARY as a process of this machine. The other
//     tests need neither ff3 nor a server and run with them.
//
// Both need a running Docker daemon and the images named by E2E_FIREFLY_IMAGE and E2E_POSTGRES_IMAGE. `make e2e-test`
// and `make contract-test` set all of these variables.
package e2e_test

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	envCLIImage = "E2E_CLI_IMAGE"

	// e2eLabel marks every container the tests start, so leftovers of a killed test binary can be removed with
	// `docker rm -f $(docker ps -aq --filter label=e2e=fireflyiii-cli)`.
	e2eLabel = "e2e=fireflyiii-cli"

	// nonRootUser is the numeric user ID of the distroless nonroot user the image runs as.
	nonRootUser = "65532"

	dockerTimeout = 2 * time.Minute
)

// setting returns the value of the environment variable name and fails the test when it is not set, so that a
// misconfigured run cannot pass without testing anything.
func setting(t *testing.T, name string) string {
	t.Helper()

	value, ok := os.LookupEnv(name)
	require.True(t, ok && value != "", "%s is not set (run `make docker e2e-test` or `make contract-test`)", name)

	return value
}

// requireImage fails the suite once, with one clear message, when the image is not in the local daemon.
func requireImage(t *testing.T, envName string) {
	t.Helper()

	ref := setting(t, envName)
	res, err := docker(t.Context(), "image", "inspect", "-f", "{{.Id}}", ref)
	require.NoError(t, err)
	require.Zero(t, res.exitCode, "image %s not found, run `make docker`: %s", ref, res.stderr)
}

type dockerResult struct {
	stdout   string
	stderr   string
	exitCode int
}

// execute runs the program name with args and stdin as standard input, stops it after timeout, and returns its
// output. A non-zero exit code is part of the result, not an error; only a failure to run the program at all is
// returned as an error.
func execute(ctx context.Context, timeout time.Duration, stdin, name string, args ...string) (dockerResult, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	return capture(exec.CommandContext(ctx, name, args...), stdin)
}

// capture runs cmd with stdin as standard input and returns its output, see [execute].
func capture(cmd *exec.Cmd, stdin string) (dockerResult, error) {
	var stdout, stderr bytes.Buffer
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	err := cmd.Run()
	res := dockerResult{stdout: stdout.String(), stderr: stderr.String()}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		res.exitCode = exitErr.ExitCode()
	default:
		return res, fmt.Errorf("run %s: %w", strings.Join(cmd.Args, " "), err)
	}

	return res, nil
}

// docker runs the docker CLI with empty standard input and returns its output, see [execute].
func docker(ctx context.Context, args ...string) (dockerResult, error) {
	return execute(ctx, dockerTimeout, "", "docker", args...)
}

// containerOptions configures a container started by [runContainer].
type containerOptions struct {
	// name is the name of the container, empty for one that docker chooses.
	name string
	// network is the docker network the container joins, empty for the default bridge network.
	network string
	// env holds the environment variables set in the container.
	env map[string]string
	// stdin is piped into the standard input of the container.
	stdin string
	// entrypoint replaces the entrypoint of the image when not empty.
	entrypoint string
	// volumes are the mounts of the container, each "host path or name of a volume:container path[:options]".
	volumes []string
	// groupAdd is a supplementary group ID of the container user when not empty, for reading mounted files.
	groupAdd string
	// terminal gives the container a terminal. The docker CLI then needs one too, see [startTerminal].
	terminal bool
}

// runContainer runs the image ref once with args, configured by opts, removes the container afterwards and returns
// its output.
func runContainer(t *testing.T, ref string, opts containerOptions, args ...string) dockerResult {
	t.Helper()

	res, err := execute(t.Context(), dockerTimeout, opts.stdin, "docker", containerArgs(ref, opts, args)...)
	require.NoError(t, err)

	return res
}

// interruptContainer runs the image ref once like [runContainer], but keeps the standard input open after opts.stdin,
// waits for the first line on stdout, sends SIGINT to the program in the container and only then ends the input. It
// returns the whole output.
func interruptContainer(t *testing.T, ref string, opts containerOptions, args ...string) dockerResult {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), dockerTimeout)
	defer cancel()
	opts.name = "fireflyiii-cli-e2e-interrupt-" + randomSuffix()
	// A test that fails half-way leaves the container waiting for input; after a complete run there is none to remove.
	t.Cleanup(func() {
		if _, err := docker(context.WithoutCancel(ctx), "rm", "--force", opts.name); err != nil {
			t.Errorf("remove container %s: %v", opts.name, err)
		}
	})

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", containerArgs(ref, opts, args)...)
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())

	_, err = io.WriteString(stdin, opts.stdin)
	require.NoError(t, err)
	out := bufio.NewReader(stdout)
	first, err := out.ReadString('\n')
	require.NoError(t, err, "first line of stdout")
	mustDocker(t, "kill", "--signal", "INT", opts.name)
	require.NoError(t, stdin.Close())
	rest, err := io.ReadAll(out)
	require.NoError(t, err)

	err = cmd.Wait()
	var exitErr *exec.ExitError
	if err != nil {
		require.ErrorAs(t, err, &exitErr, stderr.String())
	}

	return dockerResult{stdout: first + string(rest), stderr: stderr.String(), exitCode: cmd.ProcessState.ExitCode()}
}

// containerArgs returns the arguments of the docker command that runs the image ref once with args, configured by
// opts, and removes the container afterwards.
func containerArgs(ref string, opts containerOptions, args []string) []string {
	runArgs := []string{"run", "--rm", "--interactive", "--label", e2eLabel}
	if opts.name != "" {
		runArgs = append(runArgs, "--name", opts.name)
	}
	if opts.network != "" {
		runArgs = append(runArgs, "--network", opts.network)
	}
	if opts.entrypoint != "" {
		runArgs = append(runArgs, "--entrypoint", opts.entrypoint)
	}
	for _, v := range opts.volumes {
		runArgs = append(runArgs, "--volume", v)
	}
	if opts.groupAdd != "" {
		runArgs = append(runArgs, "--group-add", opts.groupAdd)
	}
	if opts.terminal {
		runArgs = append(runArgs, "--tty")
	}
	for _, k := range slices.Sorted(maps.Keys(opts.env)) {
		runArgs = append(runArgs, "--env", k+"="+opts.env[k])
	}
	runArgs = append(runArgs, ref)

	return append(runArgs, args...)
}

// mustDocker runs docker and requires that the command succeeds.
func mustDocker(t *testing.T, args ...string) string {
	t.Helper()

	res, err := docker(t.Context(), args...)
	require.NoError(t, err)
	require.Zero(t, res.exitCode, "docker %s: %s", strings.Join(args, " "), res.stderr)

	return strings.TrimSpace(res.stdout)
}
