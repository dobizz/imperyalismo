// Command replay plays a match from the database in DATABASE_URL again and compares it with the hashes that were recorded
// while it ran. It only reads. It ends with code 1 if there is a difference, and with 2 if it cannot tell.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/dobizz/imperyalismo/server/internal/config"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := run(ctx, os.Args[1:], config.Load(), os.Stdout, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, "replay:", err)
	if errors.Is(err, errDiffers) {
		os.Exit(1)
	}
	os.Exit(2)
}
