// Command testrun runs a command that starts servers, containers and databases for a test, and removes all of them when the
// command ends, however it ends. It also removes what runs left behind that died together with their guard, and lists old test
// databases. It is not part of the game. See tests/README.md.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

const (
	// runPrefix starts the name of every run, and so of its directory and its databases.
	runPrefix = "imperyalismo_e2e_"
	// withoutFlag says what a run goes without.
	withoutFlag = "-without="
	// The servers of docker-compose.yaml: the one for tests alone, and the one with the developer's own data.
	//
	//nolint:gosec // Local container passwords.
	testServer, ownServer = "postgres://imperyalismo:imperyalismo@127.0.0.1:5433/postgres?sslmode=disable",
		"postgres://imperyalismo:imperyalismo@127.0.0.1:5432/imperyalismo?sslmode=disable"
)

var errUsage = errors.New("usage: testrun run [-without=databases|-without=databases,containers] COMMAND [ARGUMENT]..., or testrun leftovers [-drop]")

func main() {
	code, err := command(runPrefix, os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "testrun:", err)
	}
	os.Exit(code)
}

// command does what the arguments say, for runs whose names start with prefix, and returns the exit code.
func command(prefix string, args []string) (int, error) {
	if len(args) == 0 {
		return 2, errUsage
	}
	p, rest := place{prefix: prefix}, args[1:]
	if len(rest) > 0 && args[0] != "leftovers" {
		if without, ok := strings.CutPrefix(rest[0], withoutFlag); ok {
			if without != noDatabases && without != noContainers {
				return 2, errUsage
			}
			p.without, rest = without, rest[1:]
		}
	}
	var err error
	if p.without == "" {
		if p.server, err = maintenance(cmp.Or(os.Getenv("TEST_DATABASE_URL"), testServer)); err != nil {
			return 1, err
		}
	}
	switch {
	case args[0] == "run" && len(rest) > 0:
		return p.run(rest)
	case args[0] == "guard" && len(rest) == 0: // Only run starts this.
		// Nobody may read what it prints any more, which must not end it.
		signal.Ignore(syscall.SIGPIPE)
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		err = p.guard(ctx, os.Stdin, os.Stdout)
	case args[0] == "leftovers" && (len(rest) == 0 || len(rest) == 1 && rest[0] == "-drop"):
		own, badURL := maintenance(cmp.Or(os.Getenv("DATABASE_URL"), ownServer))
		if badURL != nil {
			return 1, badURL
		}
		err = leftovers(context.Background(), os.Stdout, len(rest) == 1, prefix, p.server, own)
	default:
		return 2, errUsage
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}

// maintenance returns the address of the maintenance database on the server of a database. Databases are created and dropped from
// there, and all runs meet there, because PostgreSQL keeps the advisory locks of each database apart.
func maintenance(databaseURL string) (*url.URL, error) {
	u, err := url.Parse(databaseURL)
	if err != nil || u.Host == "" {
		return nil, errors.New("DATABASE_URL and TEST_DATABASE_URL must be postgres:// URLs") // Without the URL, which has a password.
	}
	u.Path = "/postgres"
	return u, nil
}
