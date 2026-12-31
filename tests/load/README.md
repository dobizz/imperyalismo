# Load benchmark

`make bench` measures how long whole ticks of a full match take: 16 nations with 200 land units each on the real game data. It takes about three minutes and needs no database. The code is in `server/cmd/loadbench`, because only code below `server/` can import the simulation.

The [hostile client](#hostile-client) is at the end of this page.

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

## Hostile client

A player with a modified client, who sends everything that a client can send and must not. The server must not crash, no ledger may be wrong, and the player must learn nothing about hidden units. The code is below `server/`, like that of the benchmark: `internal/hostile` makes the messages, and the attacks are tests beside what they attack.

```sh
make hostile                                        # everything, about 15 minutes
make hostile HOSTILE_SEED=1000 HOSTILE_ROUNDS=5     # other seeds, and fewer
cd server
HOSTILE_SEED=7 go test -count=1 -v -run '^TestHostileClient$/^replay$/^7$' ./cmd/gameserver     # one attack with one seed
```

`make check` runs the same attacks with few fixed seeds, which takes a little over a minute with the race detector for the server and half a minute for the rules, and several times as long on a small CI runner. They need the PostgreSQL for tests. A failure names its attack and seed.

**It attacks only itself.** Each test starts its own server with its own database. There is no address to set, and the client refuses to dial anything but a loopback address (`hostile.CheckTarget`).

### Attacks on a whole server

`TestHostileClient` in `server/cmd/gameserver` runs the real server with two matches. Mallory attacks from a seat of the first, beside Alice and a bot. Bob and Carol play the second.

| Attack | What Mallory does |
| --- | --- |
| `every_field` | Sends every kind of message with every hostile value in every field: nothing, the least and the greatest number, unknown and overlong names, broken text, IDs of others, too many entries. The kinds come from the protocol itself, so a new one is attacked without a change here |
| `noise` | Sends messages with several things wrong at once, bytes that are no message, text frames, command IDs that are none, and messages of 4 KiB and one byte, and of 16 MiB. Comes back each time |
| `forged_identity` | Asks for tickets of other matches and with other sessions, uses tickets for the wrong match, page or session, and gives orders to a unit, an offer and a province of Alice |
| `replay` | Repeats a command at once, on a new connection and after 256 others, with the same and another content. Sends the command ID of Alice. Uses a ticket 20 times at once, and one that has expired |
| `message_flood` | Sends up to 2,000 messages without a pause: pings, commands, chat and previews |
| `socket_flood` | Asks for 400 tickets, opens a socket with each that it gets, and leaves in four ways |
| `slow_client` | Says no hello, begins a message and does not end it, and reads nothing, silent or not |
| `agent_endpoint` | Calls [`/mcp`](../../docs/design/mcp-server.md#the-endpoint) with 300 invented tokens, which may reach the login service only once in 10 seconds. With a good one sends broken calls, bodies of up to 16 MiB, and 20 at once that never end |

`TestHostileClientWhoResigned` goes on sending after the end of the game.

After each attack this must hold:

- **No crash:** the server runs, and its log has no error, warning or panic. The goroutines are back to what they were, with 6 to spare, where one socket has 9. At most 6 connections of the database are in use.
- **Others play on:** Alice and Bob each got a view in every tick, without a gap and on one socket. Every ping was answered within a second, and every command was accepted within 3 ticks.
- **No ledger mismatch:** the match has gone through another [audit](../../docs/design/architecture.md#ledger-audit), and `match_ledger_mismatches_total` is 0. A replay of both logs gives the recorded states.
- **The limits hold:** Mallory got no more commands into the match than 100 and one for each 50 ms. Each message got an answer or closed the socket with 4000. Each attack also checks its own limits and close codes, see [rate limits](../../docs/design/architecture.md#rate-limits).
- **Nothing hidden shows:** an order to something of Alice's gets the same answer as one to something that does not exist or, for a province, to one that is nobody's. Which provinces there are is public.

Time in these tests is not real: it passes only when nobody has anything to do, so 20 minutes of a match take seconds and a slow computer changes nothing. Connections are in memory. The game data differs in one thing: archers cost grain and take a minute, so that there are units. The last part of `make hostile` runs six of the attacks and the one after resigning with a real clock and TCP, where a view may skip up to 5 ticks, and answers may take 30 seconds. `every_field` and `noise` are not among them, because the limits make them last 10 minutes and more. `HOSTILE_CLOCK=real` runs them that way too.

### Attacks on the rules

| Test | What it does |
| --- | --- |
| `TestHostileCommandsHarmNothing` in `sim/state` | Three seats with money, goods and units send some 6,000 forged commands for each seed. The ledger must add up after every tick, and a snapshot must give the same match |
| `TestHostilePlayerLearnsNothing` in `sim/state` | Pairs of matches that differ only in what the player cannot know, as in the [key test](../../docs/design/anti-cheat.md#the-key-test-non-interference). The player sends the same forged commands to both, with the IDs of hidden units, and must get the same bytes. A planted leak must be found |
| `TestHostileSeatLearnsNothingOverTheSocket` in `cmd/gameserver` | The same over a socket, with chat, previews and the limits. In one of two matches a rival has a unit, trains, posts a private offer, writes to a third nation, mutes Mallory and goes offline |
| `FuzzClientMessage` in `gateway`, `FuzzCommand` in `sim/state` | Go's fuzzing makes up the bytes of messages and commands. `make check` runs only the examples that they start from |

### What it does not cover

- **How long an answer takes.** Time stands still in these tests, and a real clock is too noisy to compare. The [side channels](../../docs/design/anti-cheat.md) of size and pace have their own tests.
- **Declaring war, and proposing and breaking treaties**, in the paired matches. A player is meant to learn something from each. `tellsOnPurpose` says what.
- **The exact time of a chat message**, in the paired matches. The clock of the database sets it, and that one is real, so the two times only have to be close.
- **Many attackers at once**, and floods below the WebSocket protocol, which a proxy in front of the server has to stop.
- **Signing in** and the endpoints of the lobby.
