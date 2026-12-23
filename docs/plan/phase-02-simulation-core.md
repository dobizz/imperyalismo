# Phase 2: Simulation core

A deterministic world that ticks, saves and recovers. No graphics.

**Phase is done when:** A match runs, the process is killed, and it resumes with the same state hash as an uninterrupted run.

## P2-01: Fixed-point numbers

- [x] Done
- **Depends on:** nothing
- **Files:** `server/internal/sim/kernel`
- **Do:** Quantity type in thousandths with overflow-checked add, subtract, multiply and divide and one rounding rule.
- **Verify:** Fuzz tests against `math/big` find no difference; overflow returns an error.

## P2-02: Random number streams

- [x] Done
- **Depends on:** nothing
- **Files:** `server/internal/sim/kernel`
- **Do:** Implement a documented PRNG with named, saveable streams derived from the match seed.
- **Verify:** Matches published reference output; drawing from one stream does not change another.

## P2-03: Hex grid maths

- [x] Done
- **Depends on:** nothing
- **Files:** `server/internal/sim/world`
- **Do:** Coordinates, neighbours, distance, range and line on a 360 by 150 grid that wraps east to west.
- **Verify:** Property tests: distance is symmetric and correct across the wrap edge.

## P2-04: World state

- [x] Done
- **Depends on:** P2-01, P2-03, P0-05
- **Files:** `server/internal/sim/world`
- **Do:** Define tiles, provinces, nations, towns and units with ID-ordered storage and a constructor from content.
- **Verify:** A fixture world builds, and iterating twice gives the same order.

## P2-05: Tick loop

- [x] Done
- **Depends on:** P2-02, P2-04
- **Files:** `server/internal/sim/kernel`
- **Do:** Run registered systems in the fixed order at base, economy and governance cadence.
- **Verify:** A trace of 18,000 ticks shows each system ran the right number of times in order.

## P2-06: State hash and determinism test

- [x] Done
- **Depends on:** P2-05
- **Files:** `server/internal/sim/kernel`
- **Do:** Hash the whole state in a canonical order and compare two runs.
- **Verify:** Two runs of 20,000 ticks agree. A test-only system that iterates a map is caught.

## P2-07: Command queue

- [x] Done
- **Depends on:** P2-05, P0-04
- **Files:** `server/internal/sim/kernel`
- **Do:** Order by tick and sequence, check ownership from the seat, reject bad input, and return the first result for a repeated ID.
- **Verify:** Tests cover foreign unit, duplicate, out of range and correct order.

## P2-08: Snapshot format

- [x] Done
- **Depends on:** P2-06
- **Files:** `server/internal/sim/world`
- **Do:** Versioned, compressed encoding of the full state including random streams.
- **Verify:** Save, load and run 5,000 ticks gives the same hash as running straight through.

## P2-09: Match runner

- [x] Done
- **Depends on:** P2-07
- **Files:** `server/internal/match`
- **Do:** One goroutine per match at 5 ticks per second with an injected clock, pause, and catch-up capped at 5 ticks.
- **Verify:** Fake-clock tests cover steady, late and paused ticking.

## P2-10: Command log

- [ ] Done
- **Depends on:** P2-09, P1-09, P2-15
- **Files:** `server/internal/match`, `server/internal/store`
- **Do:** Store each command before it executes; move it to a later tick if the write is slow.
- **Verify:** With a store that delays and fails, no unsaved command is ever executed.

## P2-11: Snapshots and recovery

- [ ] Done
- **Depends on:** P2-08, P2-10
- **Files:** `server/internal/match`
- **Do:** Snapshot every 5 minutes and at shutdown. Recover from the newest one and replay.
- **Verify:** Kill the process at 10 random points; the final hash equals an uninterrupted run.

## P2-12: Leases and fencing

- [ ] Done
- **Depends on:** P2-11
- **Files:** `server/internal/match`, `server/internal/store`
- **Do:** Take, renew and lose ownership of a match; check the token on every write.
- **Verify:** A paused old owner cannot write after a new owner takes over.

## P2-13: Pathfinding

- [x] Done
- **Depends on:** P2-04
- **Files:** `server/internal/sim/world`
- **Do:** A* over terrain cost for land and sea, using a caller-supplied knowledge view and fixed tie-breaking.
- **Verify:** Known maps give expected paths; the longest path takes under 5 ms in a benchmark.

## P2-14: Load benchmark

- [ ] Done
- **Depends on:** P2-09, P2-13
- **Files:** `tests/load`, `Makefile`
- **Do:** Benchmark a synthetic 16-nation, 3,200-unit world and record tick times.
- **Verify:** `make bench` finishes within a minute and reports p50 and p99. Record the baseline.

## P2-15: Match state

- [x] Done
- **Depends on:** P2-08, P3-01, P4-02, P4-03, P5-01, P6-01
- **Files:** `server/internal/sim/state`, `content/balance`
- **Do:** Hold the world, ledger, relations and vision of a match in one type. Build it from content, seats and seed, with deposits placed and vision ranges from content; all systems, hashes and snapshots use it.
- **Verify:** A match of 16 nations on the real map has the same hash after a snapshot and 1,000 ticks as without one, and each seat sees only its own nation's view.
