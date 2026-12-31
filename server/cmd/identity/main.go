// Command identity sets up Google and Microsoft sign-in and the login of AI agents in Keycloak from environment variables.
// See docs/runbooks/identity.md and docs/runbooks/agents.md.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/dobizz/imperyalismo/server/internal/config"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Stdout, config.Load().OIDCIssuer, os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "identity:", err)
		os.Exit(1)
	}
}
