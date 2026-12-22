//go:build e2e

// Package e2e_test drives the container image with the docker CLI. It needs a running Docker daemon and the
// image named by E2E_CLI_IMAGE (build it with `make docker`).
package e2e_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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

// image returns the image reference from the environment and fails the test when it is not set, so that a
// misconfigured run cannot pass without testing anything.
func image(t *testing.T, envName string) string {
	t.Helper()

	ref, ok := os.LookupEnv(envName)
	require.True(t, ok && ref != "", "%s must name the image under test (run `make docker e2e-test`)", envName)

	return ref
}

// requireImage fails the suite once, with one clear message, when the image is not in the local daemon.
func requireImage(t *testing.T, envName string) {
	t.Helper()

	ref := image(t, envName)
	res, err := docker(t.Context(), "image", "inspect", "-f", "{{.Id}}", ref)
	require.NoError(t, err)
	require.Zero(t, res.exitCode, "image %s not found, run `make docker`: %s", ref, res.stderr)
}

type dockerResult struct {
	stdout   string
	stderr   string
	exitCode int
}

// docker runs the docker CLI with empty standard input and returns its output. A non-zero exit code is part of the
// result, not an error; only a failure to run docker at all is returned as an error.
func docker(ctx context.Context, args ...string) (dockerResult, error) {
	ctx, cancel := context.WithTimeout(ctx, dockerTimeout)
	defer cancel()

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	err := cmd.Run()
	res := dockerResult{stdout: stdout.String(), stderr: stderr.String()}
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		res.exitCode = exitErr.ExitCode()
	default:
		return res, fmt.Errorf("run docker %s: %w", strings.Join(args, " "), err)
	}

	return res, nil
}

// mustDocker runs docker and requires that the command succeeds.
func mustDocker(t *testing.T, args ...string) string {
	t.Helper()

	res, err := docker(t.Context(), args...)
	require.NoError(t, err)
	require.Zero(t, res.exitCode, "docker %s: %s", strings.Join(args, " "), res.stderr)

	return strings.TrimSpace(res.stdout)
}
