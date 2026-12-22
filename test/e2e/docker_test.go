//go:build e2e

// Package e2e_test drives the container images with the docker CLI. It needs a running Docker daemon and the
// images named by E2E_SERVER_IMAGE and E2E_CLI_IMAGE (build them with `make docker`).
package e2e_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	envServerImage = "E2E_SERVER_IMAGE"
	envCLIImage    = "E2E_CLI_IMAGE"

	// e2eLabel marks every container the tests start, so leftovers of a killed test binary can be removed with
	// `docker rm -f $(docker ps -aq --filter label=e2e=fireflyiii-cli)`.
	e2eLabel = "e2e=fireflyiii-cli"

	// nonRootUser is the numeric user ID of the distroless nonroot user the images run as.
	nonRootUser = "65532"

	dockerTimeout = 2 * time.Minute
	pollInterval  = 100 * time.Millisecond
	readyTimeout  = 30 * time.Second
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

// docker runs the docker CLI and returns its output. A non-zero exit code is part of the result, not an error;
// only a failure to run docker at all is returned as an error.
func docker(ctx context.Context, args ...string) (dockerResult, error) {
	return dockerStdin(ctx, nil, args...)
}

// dockerStdin is docker with stdin piped to the command; nil leaves stdin empty (/dev/null).
func dockerStdin(ctx context.Context, stdin io.Reader, args ...string) (dockerResult, error) {
	ctx, cancel := context.WithTimeout(ctx, dockerTimeout)
	defer cancel()

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, &stdout, &stderr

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

// container is a running server container with its published ports on 127.0.0.1.
type container struct {
	name        string
	apiURL      string
	internalURL string
}

// startServer starts the server image detached with both ports published on random loopback ports. The container
// is removed when the test ends and its logs are printed when the test failed.
func startServer(t *testing.T, env map[string]string) container {
	t.Helper()

	name := "e2e-server-" + rand.Text()
	args := make([]string, 0, 11+2*len(env))
	args = append(args, "run", "-d", "--label", e2eLabel, "--name", name,
		"-p", "127.0.0.1:0:8080", "-p", "127.0.0.1:0:9090")
	for k, v := range env {
		args = append(args, "-e", k+"="+v)
	}
	args = append(args, image(t, envServerImage))

	// Registered before the start so that a half-created container is removed as well.
	t.Cleanup(func() {
		// The test context is already canceled during cleanup.
		ctx := context.WithoutCancel(t.Context())
		if t.Failed() {
			if logs, err := docker(ctx, "logs", name); err == nil && logs.exitCode == 0 {
				t.Logf("container %s logs:\n%s%s", name, logs.stdout, logs.stderr)
			}
		}
		res, err := docker(ctx, "rm", "-f", "-v", name)
		require.NoError(t, err)
		require.Zero(t, res.exitCode, "docker rm: %s", res.stderr)
	})
	mustDocker(t, args...)

	return container{
		name:        name,
		apiURL:      "http://" + mappedAddr(t, name, "8080/tcp"),
		internalURL: "http://" + mappedAddr(t, name, "9090/tcp"),
	}
}

// mappedAddr returns the host address that docker published for a container port.
func mappedAddr(t *testing.T, name, port string) string {
	t.Helper()

	// One line per bound address; only 127.0.0.1 is requested, so there is exactly one.
	return mustDocker(t, "port", name, port)
}

// logs returns everything the container wrote to stdout and stderr.
func (c container) logs(t *testing.T) string {
	t.Helper()

	res, err := docker(t.Context(), "logs", c.name)
	require.NoError(t, err)
	require.Zero(t, res.exitCode, "docker logs: %s", res.stderr)

	return res.stdout + res.stderr
}

// exitCode waits for the container to stop and returns its exit code.
func (c container) exitCode(t *testing.T) string {
	t.Helper()

	return mustDocker(t, "wait", c.name)
}

type response struct {
	code        int
	contentType string
	body        string
}

// fetch performs a GET and returns the response.
func fetch(ctx context.Context, url string) (response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return response{}, fmt.Errorf("build request: %w", err)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return response{}, fmt.Errorf("get %s: %w", url, err)
	}
	body, readErr := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return response{}, fmt.Errorf("read response of %s: %w", url, err)
	}

	return response{code: resp.StatusCode, contentType: resp.Header.Get("Content-Type"), body: string(body)}, nil
}

// waitForStatus polls url until it answers with want, failing the test after timeout. Connection errors count as
// "not yet": the port is published by docker before the process listens.
func waitForStatus(t *testing.T, url string, want int, timeout time.Duration) {
	t.Helper()

	var last string
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("last result of %s: %s", url, last)
		}
	})
	require.Eventually(t, func() bool {
		res, err := fetch(t.Context(), url)
		last = fmt.Sprintf("status %d, error %v", res.code, err)

		return err == nil && res.code == want
	}, timeout, pollInterval, "%s did not answer %d within %s", url, want, timeout)
}

// getResponse requires that the GET succeeds at the transport level.
func getResponse(t *testing.T, url string) response {
	t.Helper()

	res, err := fetch(t.Context(), url)
	require.NoError(t, err)

	return res
}
