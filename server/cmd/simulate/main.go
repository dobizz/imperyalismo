// Command simulate plays matches of bots at full speed and prints their results as JSON. Run it with
// `make simulate ARGS="-matches 4 -nations 8 -levels medium,hard"`. The results go to standard output and are the same
// for the same flags. How long it took goes to standard error.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/dobizz/imperyalismo/server/internal/config"
)

func main() {
	if os.Getenv("GOGC") == "" { // A match keeps little, so collecting garbage less often costs little memory.
		debug.SetGCPercent(800)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop) // A second Ctrl-C ends the program at once.
	err := run(ctx, config.Load().ContentDir, os.Args[1:], os.Stdout, os.Stderr)
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return
	}
	fmt.Fprintln(os.Stderr, "simulate:", err)
	os.Exit(1)
}
