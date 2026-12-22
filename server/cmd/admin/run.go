package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/store"
)

var errUsage = errors.New(`usage: admin grant USER_ID KEY DAYS
  KEY   nation_pick, infinite_match or mcp_access
  DAYS  1 to 3650, or "forever"`)

const maxDays = 3650

func run(ctx context.Context, args []string, out io.Writer, databaseURL string) error {
	if len(args) != 4 || args[0] != "grant" {
		return errUsage
	}
	var lasting time.Duration
	if args[3] != "forever" {
		days, err := strconv.Atoi(args[3])
		if err != nil || days < 1 || days > maxDays {
			return errUsage
		}
		lasting = time.Duration(days) * 24 * time.Hour
	}
	pool, err := store.OpenPool(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	user, key, now := store.UserID(args[1]), billing.Key(args[2]), time.Now()
	source := "admin:" + now.UTC().Format(time.RFC3339Nano)
	if err := billing.NewEntitlements(store.New(pool)).Grant(ctx, user, key, source, now, lasting); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "granted %s to %s for %s\n", key, user, map[bool]string{true: "ever", false: args[3] + " days"}[lasting == 0])
	return err
}
