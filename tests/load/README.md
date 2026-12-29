# Load benchmark

`make bench` measures how long whole ticks of a full match take: 16 nations with 200 land units each on the real game data. It takes about three minutes and needs no database. The code is in `server/cmd/loadbench`, because only code below `server/` can import the simulation.

| Scenario | What happens |
| --- | --- |
| Every unit at rest is sent nearby | Each nation orders its resting units to places nearby, every 100 ticks, one command for each unit |
| Every nation sends all its units far away | All 16 nations order all 200 units to a random place on the map in the same tick, every 600 ticks |
| Every nation fights every other in one place | All 16 nations are at war with each other and keep sending their units to places within 10 hexes of one capital. Those that fall are replaced. No real match has a battle like that |
| Every unit enters a hex each second | 640 units move in every tick, far more than in a real match. The benchmark moves them itself |

The first three send real `MoveUnits` commands, so ways are planned and walked by the rules, within their budget of searches. Making the commands is not timed; carrying them out is. Every 300 ticks it also audits the ledger and works out the hash of the state, and every 1,500 ticks it copies the state for a snapshot, which hold up a match in the same way. Each scenario runs 18,000 ticks, so economy and governance ticks are included.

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

The first table's scenarios moved the units without commands, so its first row has no successor.

Since P5-10 nations can be at war, so units fight, besiege towns and look for enemies. Recorded on 25 December 2026 on the same computer:

| Scenario | p50 | p99 | Slowest tick | Longest copy for a snapshot |
| --- | --- | --- | --- | --- |
| Every unit at rest is sent nearby | 0.87 ms | 4.9 ms | 16 ms | 9.5 ms |
| Every nation sends all its units far away | 2.0 ms | 6.2 ms | 25 ms | 12 ms |
| Every nation fights every other in one place | 3.5 ms | 12 ms | 48 ms | 10 ms |
| Every unit enters a hex each second | 1.3 ms | 1.8 ms | 17 ms | 11 ms |

Since P7-05 a player can ask what the standing orders would do. The match waits only for the copy, and the rest runs beside it. Recorded on 25 December 2026 on the same computer with `-ticks 1500`, the slowest of 16 nations:

| Scenario | Copy for a preview | Whole preview |
| --- | --- | --- |
| Every unit at rest is sent nearby | 2.0 ms | 24 ms |
| Every nation sends all its units far away | 3.4 ms | 29 ms |
| Every nation fights every other in one place | 2.3 ms | 36 ms |
| Every unit enters a hex each second | 1.1 ms | 24 ms |

Since P7-06 every nation has a journal of what happened to it. That costs about 0.03 ms a tick. Recorded on 26 December 2026 on the same computer:

| Scenario | p50 | p99 | Slowest tick | Longest copy for a snapshot |
| --- | --- | --- | --- | --- |
| Every unit at rest is sent nearby | 0.90 ms | 4.9 ms | 17 ms | 9.3 ms |
| Every nation sends all its units far away | 2.0 ms | 6.3 ms | 25 ms | 12 ms |
| Every nation fights every other in one place | 3.6 ms | 12 ms | 29 ms | 11 ms |
| Every unit enters a hex each second | 1.4 ms | 1.8 ms | 18 ms | 12 ms |

The first 3,000 ticks of the battle are the hardest: their p99 is close to 20 ms. Record a new row when a rule adds to the tick.

Since P5-09 fleets can blockade harbours and raid cargo, which is worked out once a second. The scenarios have no ships, so this only shows that it costs nothing without them. Recorded on 26 December 2026 on the same computer:

| Scenario | p50 | p99 | Slowest tick | Longest copy for a snapshot |
| --- | --- | --- | --- | --- |
| Every unit at rest is sent nearby | 0.93 ms | 4.9 ms | 45 ms | 11 ms |
| Every nation sends all its units far away | 2.0 ms | 6.3 ms | 26 ms | 12 ms |
| Every nation fights every other in one place | 3.6 ms | 12 ms | 31 ms | 12 ms |
| Every unit enters a hex each second | 1.4 ms | 1.9 ms | 18 ms | 11 ms |

With 1,600 warships at sea, far more than in a real match, adding up the fleets and asking about 640 hexes takes 0.4 to 0.9 ms, once a second.

Since issue #69 a match records a hash of its state every 300 ticks. Recorded on 29 December 2026 on the same computer, while other programs kept it busy, without and with the hash:

| Scenario | p99 without | p99 with | Hash, p50 | Hash, longest |
| --- | --- | --- | --- | --- |
| Every unit at rest is sent nearby | 3.4 ms | 3.4 ms | 8.2 ms | 9.2 ms |
| Every nation sends all its units far away | 5.8 ms | 5.9 ms | 9.2 ms | 10 ms |
| Every nation fights every other in one place | 11 ms | 11 to 12 ms | 8.9 ms | 10 ms |
| Every unit enters a hex each second | 2.0 ms | 2.0 ms | 9.5 ms | 11 ms |

The slowest ticks took 23 to 33 ms without and 23 to 35 ms with it. They are those with a snapshot, which needed a hash before too and now shares it with the log. The copy for a snapshot is shorter than in the tables above, because the hash is no longer a part of it.

A played match has fewer units. In one of 16 hard and medium bots, measured up to tick 2,808,000 of a match of 7 days, the hash took 6.2 ms at the start and 6.7 ms at most at p50 later, with 122 to 462 units. All but 0.2 ms of it is writing the state down, and the rest is SHA-256.

Since P10-03 a match audits its ledger every 300 ticks. Recorded on 29 December 2026 on the same computer, while other programs kept it busy:

| Scenario | p99 | Slowest tick | Audit, p50 | Audit, longest |
| --- | --- | --- | --- | --- |
| Every unit at rest is sent nearby | 3.5 ms | 24 ms | 0.02 ms | 0.07 ms |
| Every nation sends all its units far away | 6.2 ms | 30 ms | 0.02 ms | 0.03 ms |
| Every nation fights every other in one place | 12 ms | 34 ms | 0.02 ms | 0.03 ms |
| Every unit enters a hex each second | 2.0 ms | 25 ms | 0.02 ms | 0.13 ms |

The nations of these scenarios trade and build nothing. In a match of 16 bots over 7 days, with 340 to 400 accounts, the audit took 0.03 to 0.04 ms at p50 and 0.2 ms at most. `BenchmarkAudit` in `sim/economy` has 4,000 accounts more, and takes 0.34 ms.
