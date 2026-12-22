// Command server runs the API and internal HTTP servers.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/exitcode"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	// After the first signal, restore default handling so a second one terminates the process.
	context.AfterFunc(ctx, stop)
	err := compose.RunServer(ctx, compose.ServerProcess{
		Args:      os.Args[1:],
		LookupEnv: os.LookupEnv,
		ReadFile:  os.ReadFile,
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
	})
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(exitcode.Of(err))
	}
}
