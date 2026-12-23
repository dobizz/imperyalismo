// Command loadbench measures how long the ticks of a full match take: 16 nations with 3,200 units on the
// real game data. Run it with `make bench`. The baseline is in tests/load/README.md.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/dobizz/imperyalismo/server/internal/config"
)

// snapshotEvery is the number of ticks between two snapshots of a running match.
const snapshotEvery = 1500

func main() {
	ticks := flag.Int("ticks", 18_000, "ticks to measure in each scenario; 18,000 are an hour of play")
	flag.Parse()
	if err := run(config.Load().ContentDir, *ticks, snapshotEvery, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "loadbench:", err)
		os.Exit(1)
	}
}
