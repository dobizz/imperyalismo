# Load benchmark

`make bench` measures how long whole ticks of a full match take: 16 nations with 200 land units each on the real game data. It takes about 20 seconds and needs no database. The code is in `server/cmd/loadbench`, because only code below `server/` can import the simulation.

| Scenario | What happens |
| --- | --- |
| Every unit at rest is sent nearby | Each nation orders its resting units to places nearby, every 100 ticks, one command for each unit |
| Every nation sends all its units far away | All 16 nations order all 200 units to a random place on the map in the same tick, every 600 ticks |
| Every unit enters a hex each second | 640 units move in every tick, far more than in a real match. The benchmark moves them itself |

The first two send real `MoveUnits` commands, so ways are planned and walked by the rules, within their budget of searches. Making the commands is not timed; carrying them out is. Every 1,500 ticks it also copies the state for a snapshot, which holds up a match in the same way. Each scenario runs 18,000 ticks, so economy and governance ticks are included.

## Baseline

Recorded on 23 December 2026 for task P2-14: Apple M1 Pro, macOS, Go 1.26.2. The target in [architecture.md](../../docs/design/architecture.md#performance-targets) is a p99 under 20 ms.

| Scenario | p50 | p99 | Longest copy for a snapshot |
| --- | --- | --- | --- |
| Every unit marches at its speed | 0.13 ms | 0.26 to 0.46 ms | 5.4 to 5.8 ms |
| Every unit enters a hex each second | 0.87 to 0.89 ms | 1.6 to 2.8 ms | 10 to 45 ms |

The ranges are from three runs while other programs kept the computer busy. The single slowest tick took between 6 and 74 ms. Slow ticks came at other times in every run, and sometimes in the planning, sometimes in the rules, so do not read a change of the maximum as a change of the code.

Since P3-14 units move by the rules. Recorded on 24 December 2026 on the same computer, while other programs kept it busy:

| Scenario | p50 | p99 | Slowest tick | Longest copy for a snapshot |
| --- | --- | --- | --- | --- |
| Every unit at rest is sent nearby | 0.57 ms | 1.2 ms | 9.6 ms | 7.9 ms |
| Every nation sends all its units far away | 1.7 ms | 5.7 ms | 18 ms | 9.9 ms |
| Every unit enters a hex each second | 1.1 ms | 1.5 ms | 13 ms | 11 ms |

The first table's scenarios moved the units without commands, so its first row has no successor. Combat does not exist yet. Record a new row when a rule adds to the tick.
