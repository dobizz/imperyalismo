// Command gameserver runs the Imperyalismo API and match host.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/dobizz/imperyalismo/server/internal/config"
	"github.com/dobizz/imperyalismo/server/internal/telemetry"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger := telemetry.NewLogger(os.Stdout)
	if err := run(ctx, config.Load(), logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}
