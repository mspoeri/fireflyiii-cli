// Command ff3 is the command-line interface; see internal/cli for the commands.
package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"

	"github.com/zalando/go-keyring"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/exitcode"
)

func main() {
	// net/http reports surplus data of a server through the standard logger and quotes it. If a server sends the request
	// back, that line shows the tokens, and nothing else can keep it off stderr. The messages of this program are not
	// affected: its slog handler, see internal/logging, writes to stderr itself and not through the standard logger.
	log.SetOutput(io.Discard)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// After the first signal, restore default handling so a second one terminates the process.
	context.AfterFunc(ctx, stop)
	err := compose.RunCLI(ctx, &compose.CLIProcess{
		Args:            os.Args[1:],
		LookupEnv:       os.LookupEnv,
		ReadFile:        os.ReadFile,
		Lstat:           os.Lstat,
		OpenFile:        openFile,
		StatFile:        statFile,
		Stdin:           os.Stdin,
		StdinIsTerminal: stdinIsTerminal(),
		GetSecret:       keyring.Get,
		SetSecret:       keyring.Set,
		RuntimeDir:      runtimeDir(),
		Stdout:          os.Stdout,
		Stderr:          os.Stderr,
	})
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(exitcode.Of(err))
	}
}

// stdinIsTerminal reports whether standard input is an interactive terminal: a character device other than
// /dev/null, which is what containers without -i and cron jobs provide.
func stdinIsTerminal() bool {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)

	return err != nil || !os.SameFile(info, null)
}

// runtimeDir returns the directory in which Linux has the session bus of the user. It is empty on macOS, whose keychain
// needs none.
func runtimeDir() string {
	if runtime.GOOS == "darwin" {
		return ""
	}

	return "/run/user/" + strconv.Itoa(os.Getuid())
}

func openFile(name string) (io.ReadCloser, error) {
	f, err := os.Open(filepath.Clean(name))
	if err != nil {
		return nil, fmt.Errorf("open input: %w", err)
	}

	return f, nil
}

func statFile(name string) (fs.FileInfo, error) {
	info, err := os.Stat(filepath.Clean(name))
	if err != nil {
		return nil, fmt.Errorf("find input: %w", err)
	}

	return info, nil
}
