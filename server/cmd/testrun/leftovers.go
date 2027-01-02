package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"text/tabwriter"
	"time"

	"github.com/jackc/pgx/v5"
)

// oldAfter is when a test database without a lock counts as left behind, if nobody uses it. It is that of store/testdb.
const oldAfter = 6 * time.Hour

// testName is the only kind of name that is listed, so a mistake cannot touch the developer's data or that of Keycloak.
var testName = regexp.MustCompile(`^imperyalismo_(test|e2e|sweep)_[a-z0-9_]+$`)

// database is a row of the list.
type database struct {
	Name string
	// Made is unknown for a database of which only the entry is left, after somebody killed the server or the client
	// while it was dropped.
	Made   *time.Time
	Size   *string
	Users  int
	Broken bool
}

// oldDirectory matches the temporary directories of runs from before this program. Branches from that time still make them.
// For newer runs see leftRuns.
var oldDirectory = regexp.MustCompile(`^imperyalismo(_e2e_[0-9a-f]{16}|-agents-[a-z0-9_]+)$`)

// oldDirectories lists those, and removes them with drop if they are old. Their runs read or write them only at the start, or
// for a few minutes.
func oldDirectories(out io.Writer, drop bool, now time.Time) error {
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !oldDirectory.MatchString(entry.Name()) {
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			continue // It is gone.
		}
		path, state := filepath.Join(os.TempDir(), entry.Name()), "left over"
		if now.Sub(info.ModTime()) < oldAfter {
			state = "new, a run may need it"
		} else if drop {
			state = "removed"
			if removeErr := os.RemoveAll(path); removeErr != nil {
				state, err = "not removed", errors.Join(err, removeErr)
			}
		}
		_, _ = fmt.Fprintf(out, "%s  %s  %s\n", path, info.ModTime().Format(time.DateTime), state)
	}
	return err
}

// leftovers lists the runs that have a directory or a container, and the test databases on each server, and says which are left
// over. With drop it removes those.
func leftovers(ctx context.Context, out io.Writer, drop bool, prefix string, servers ...*url.URL) error {
	err := errors.Join(oldDirectories(out, drop, time.Now()), leftRuns(ctx, out, drop, prefix, servers))
	seen := map[string]bool{}
	for _, server := range servers {
		if !seen[server.Host] {
			seen[server.Host] = true
			if serverErr := (place{server: server, prefix: prefix}).leftovers(ctx, out, drop, testName, time.Now()); serverErr != nil {
				err = errors.Join(err, fmt.Errorf("%s: %w", server.Host, serverErr))
			}
		}
	}
	return err
}

func (p place) leftovers(ctx context.Context, out io.Writer, drop bool, names *regexp.Regexp, now time.Time) error {
	conn, err := pgx.Connect(ctx, p.server.String())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	// PostgreSQL does not say when a database was made, but it never writes this file again. A limit of -2 marks a
	// database that was only half dropped.
	rows, _ := conn.Query(ctx, `SELECT datname::text AS name, (pg_stat_file('base/' || oid || '/PG_VERSION', true)).modification AS made,
		pg_size_pretty(pg_database_size(oid)) AS size, datconnlimit = -2 AS broken,
		(SELECT count(*) FROM pg_stat_activity a WHERE a.datid = d.oid) AS users
		FROM pg_database d WHERE datname ~ $1 ORDER BY made NULLS FIRST, name`, names.String())
	found, err := pgx.CollectRows(rows, pgx.RowToStructByName[database])
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "%s has %d test databases.\n", p.server.Host, len(found))
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	left := 0
	for _, d := range found {
		kept, findErr := p.keep(ctx, conn, d, now)
		if findErr != nil {
			return errors.Join(err, findErr, table.Flush())
		}
		state := cmp.Or(kept, "left over")
		if kept == "" {
			left++
		}
		if kept == "" && drop {
			state = "dropped"
			// Without FORCE, so PostgreSQL refuses if somebody connects at this moment.
			if _, dropErr := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{d.Name}.Sanitize()); dropErr != nil {
				state, err = "not dropped", errors.Join(err, dropErr)
			}
		}
		made, size := "unknown age", ""
		if d.Made != nil {
			made = fmt.Sprintf("%s (%.0f hours)", d.Made.Local().Format(time.DateTime), now.Sub(*d.Made).Hours())
		}
		if d.Size != nil {
			size = *d.Size
		}
		_, _ = fmt.Fprintf(table, "  %s\t%s\t%s\t%s\n", d.Name, made, size, state)
	}
	if flushErr := table.Flush(); flushErr != nil {
		return errors.Join(err, flushErr)
	}
	if left > 0 && !drop {
		_, _ = fmt.Fprintf(out, "  Nothing was dropped. `make test-leftovers DROP=yes` drops the %d that are left over.\n", left)
	}
	return err
}

// keep says why a database must stay, or nothing if it is left over.
func (p place) keep(ctx context.Context, conn *pgx.Conn, d database, now time.Time) (string, error) {
	if d.Users > 0 {
		return "in use", nil
	}
	if run := runOf(d.Name, p.prefix); run != "" {
		dead, err := tryLock(ctx, conn, run)
		if err != nil || dead {
			return "", err
		}
		return "its run is alive", nil
	}
	switch {
	case d.Broken:
		return "", nil
	case d.Made == nil:
		return "unknown age", nil
	case now.Sub(*d.Made) < oldAfter:
		return "new, a run may need it", nil
	}
	return "", nil
}
