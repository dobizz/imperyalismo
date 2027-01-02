# Architecture

## Stack

| Concern | Choice | Reason |
| --- | --- | --- |
| UI | React 19, Vite, TypeScript | Menus, trade desks and treaty screens are ordinary UI work |
| Map rendering | Phaser 4 | A full engine (camera, input, audio, loader, animation), MIT licensed |
| Server | Go, one binary | One goroutine per match suits a tick loop; one binary is simple to run |
| Database | PostgreSQL 18 | Accounts, lobby, command log, snapshots, billing |
| Identity | Keycloak | Brokers Google, Microsoft and Apple behind one OIDC issuer |
| Wire format | Protobuf over WebSocket in a match, JSON over REST elsewhere | Compact, versioned, and generated for both Go and TypeScript |

There is no cache or message broker. Add one only when a measurement shows PostgreSQL is not enough.

```mermaid
flowchart LR
  B["Browser: React + Phaser"] -->|REST| API[httpapi]
  B <-->|WebSocket| GW[gateway]
  A["Player's AI agent"] -->|MCP| MCP[mcpserver]
  API --> LOBBY[lobby]
  GW -->|commands| M["match (one goroutine)"]
  MCP -->|commands| M
  BOTS[bots] -->|commands| M
  M --> SIM["sim (pure, deterministic)"]
  SIM --> V["vision filter"]
  V -->|per-nation views| GW
  V -->|per-nation views| MCP
  V -->|per-nation views| BOTS
  M --> DB[(PostgreSQL)]
  LOBBY --> DB
  API --> KC[Keycloak]
```

Humans, bots and MCP agents use the same two interfaces: **commands in** and **vision-filtered views out**. Nothing else reaches or leaves a match.

## Repository boundaries

| Path | Owns | Must not |
| --- | --- | --- |
| `server/internal/sim/**` | Game rules | Do I/O, read the clock, use floats, start goroutines |
| `server/internal/sim/state` | Putting world, ledger, relations, vision and all systems together as one match | Hold rules of its own |
| `server/internal/sim/military` | Recruiting, disbanding, movement, combat and the morale of units, sieges and blockades | Pay upkeep, which `sim/economy` does with that of buildings |
| `server/internal/sim/orders` | Reserves and standing orders, and when they run | Import `sim/state`, do more than a command, or ask who is connected |
| `server/internal/sim/trade` | The world market: offers, matching, tariffs, embargoes and cargo under way | Move goods or money except through the ledger of `sim/economy` |
| `server/internal/sim/tech` | What nations know, research and diffusion | Teach anything before its year |
| `server/internal/sim/espionage` | Spies, their missions, capture and counter-spying | Refuse a mission because of something hidden |
| `server/internal/sim/effects` | What the technologies of a nation change, for the other systems to read | Change after it is made |
| `server/internal/sim/events` | Historical events, from the data in `content/events` | Hold the story of any event |
| `server/internal/sim/vision` | Everything a player may see | Be bypassed |
| `server/internal/match` | Ticking, persistence, recovery, verification | Contain game rules |
| `server/internal/match/ruleset` | Which rules a program has, the same for `cmd/gameserver` and `cmd/replay` | Contain game rules, only name them |
| `server/internal/gateway` | Sockets, rate limits and the [chat](#chat) | Read world state directly |
| `server/internal/chat` | What the text of a chat message, a report or an appeal may be | Know who writes it |
| `server/internal/bots` | The brains of computer players, see [Bots](#bots) | See a type of the simulation: only messages of the protocol |
| `server/internal/bots/planner` | The brain of all levels: the economy and the army | The same as `bots` |
| `server/internal/bots/driver` | Running a brain for each bot seat of a match | Use the world, the state or the rules |
| `server/internal/bots/trial` | Matches with bots in step with the ticks, for tests and tools | Have a clock, goroutines or I/O, or show a bot more than its view |
| `server/internal/simulate` | Many trials side by side, for `cmd/simulate` and for tests that need numbers from many matches | Change what happens in a match |
| `server/internal/hostile` | The messages of the [hostile client](../../tests/load/README.md#hostile-client), for tests | Be used by the server, or talk to anything but this computer |
| `server/internal/store` | All SQL | Contain game rules |
| `server/internal/billing` | Purchases to entitlements | Touch `sim`, or be imported by anything but `lobby` and programs, see [the guard](monetization.md#fairness-guard) |
| `server/internal/anticheat` | [Signals](anti-cheat.md#detection) that a player may be cheating | Change a match or an account, be imported by anything but `cmd/gameserver`, or know `billing` |
| `server/internal/mcpserver` | [`/mcp`](mcp-server.md#the-endpoint) for the agents of players: tokens, scopes and tools | See anything of a match but views and reports from `sim/vision`, know `billing`, or pass a token on |
| `server/internal/notify` | [Alerts](#alerts-by-email) by email, and the choices of a player | Read anything of a match but `match.News`, or hold a tick up |
| `web/src/game` | Phaser scenes | Decide rule outcomes |
| `web/src/features` | React screens | Talk to the socket except through `web/src/net` |
| `content/` | Data: nations, goods, units, techs, events | Contain logic |

## Time

The simulation runs at **5 ticks per second** (one tick is 200 ms). The client interpolates between ticks, so movement looks smooth. A match that falls behind runs at most 5 ticks in one go and skips the rest of the lost time. Time spent paused is not caught up.

| Cadence | Ticks | Runs |
| --- | --- | --- |
| Base | 1 | Commands, movement, combat, vision |
| Economy | 300 (1 minute) | Production, transport, consumption, markets, construction, upkeep, recruitment, morale |
| Governance | 18,000 (1 hour) | Unrest, relations drift, credit rating, scores |

Tick 0 is the initial state; the first step runs tick 1, and each cadence runs on the ticks it divides.

A game year is a fixed number of ticks, so every timed match spans 1500 to 1800:

| Match | Total ticks | Ticks per year | Real time per year |
| --- | --- | --- | --- |
| 7 days | 3,024,000 | 10,080 | 33.6 minutes |
| 14 days | 6,048,000 | 20,160 | 67.2 minutes |
| 30 days | 12,960,000 | 43,200 | 2.4 hours |
| Infinite | None | 43,200 | 2.4 hours |

Only `sim/calendar` turns ticks into years. A match length outside the table follows the same rule: 300 years in all.

Two scales apply:

- **Wall-clock pace** (same in every match): movement, combat, sieges, production, construction.
- **Calendar pace** (scales with match length): historical events, research cost, population growth.

## Determinism

The same ruleset, content, seed and ordered command log must give the same state on every run. This makes crash recovery, replays, cheat investigation and bug reports possible.

- All quantities are `int64` in thousandths of a unit. Arithmetic is overflow-checked. Results between two thousandths are always rounded down, towards negative infinity.
- Random numbers come from a small PRNG we own in `sim/kernel`, with one stream per system. It is xoshiro256\*\*, seeded from the match seed with HMAC-SHA256. It is not cryptographic, so raw draws never leave the server; the IDs that players see are encrypted with AES. Go's standard library generators are not used, so a Go upgrade cannot change a match.
- Go map iteration order is random. Systems iterate over ID-sorted slices.
- Systems run in one fixed order: commands, orders, movement, combat, economy, diplomacy, tech, events, victory, vision.
- What a Congress adopted takes effect at the start of the next tick, before its commands. The vote itself is counted in the victory slot, after the eliminations.
- Notices of war and calls to arms run in the diplomacy slot of every tick, before the treaties, and need no random numbers.
- Standing orders run in the orders slot, which is checked in every tick and does nothing on a tick on which no kind of rule is due. They need no random numbers.
- Within an economy tick, the market comes after production, food, upkeep and building: cargo arrives, then offers are matched. So what an economy tick trades shows in the flows of the next minute.
- The armies come after that: recruits get what buildings, upkeep and trade have left, and morale follows from whether the nation could pay just now.
- Research comes after the economy, the armies and the treaties, so it gets what they have left. It counts the contacts of all nations before it does the work of any, so the order of the nations does not matter.
- Movement runs in every tick, before vision, and needs no random numbers. A system says so with `NoRandom`, so it has no stream whose position would be saved.
- Combat runs every fifth tick. Its luck does not come from a stream of its system either, because the draws of hidden fights would shift those that a player can notice. Each match has a secret, drawn from its seed. The strikes from one hex and nation to another in a tick get a new stream, seeded with that secret, the tick, the hexes and the nations.
- A [state hash](#match-lifecycle-and-persistence) is recorded every 300 ticks, by the host of the match and not by the simulation. It covers everything except commands that still wait for their tick, because when those arrived depends on the clock. A replay therefore gives the same hashes.

## Hex grid

The map has 360 columns and 150 rows and wraps east to west. Hexes have a point at the top, row 0 is the northern edge, and odd rows sit half a hex further east ("odd-r" layout). `sim/world` and the Phaser map must use the same layout.

### Drawing the map

- **Chunks:** tiles and borders are in chunks of 15 by 15 hexes, kept on the graphics card (`SpriteGPULayer`). Only chunks on the screen are drawn, and only changed ones are built again. Phaser's tilemaps are not used, because they process every visible tile in every frame.
- **Far zoom:** when a hex is narrower than 9 pixels, one image of the whole known map replaces the tiles.
- **Wrap:** every object has one position in the world. Near the seam a second camera draws the world again, one map width away.
- **Limits:** the screen never shows a place twice, nor anything beyond the northern and southern edges.
- **Source:** the scene draws what a `MapSource` gives it, and an unknown hex is a terrain of its own. In a match the source is `MatchMap`, which follows the client store and shows only what the player's view says. Before the first view there is no map, and then the camera starts at the player's towns. Without a match the source is `web/public/assets/map/world.json`: terrain, provinces and towns from `content/map`, which are public. A match takes only the names of towns from that file. Deposits, owners and units must never be in it.
- **Fog:** an unexplored hex is plain and dark. An explored one that is not visible is darker and striped, so nobody has to tell the levels apart by colour. The minimap does the same. The client never works out what is visible.
- **Owners:** a line in the colour of the nation runs inside the edge of its land, and its towns have that colour. The far zoom and the minimap colour the land itself. The colour is that of the seat, from `heraldry.colours`. Beside it stands the [letter of the seat](#nations-without-colour).
- **Changes:** two maps are compared hex by hex, which takes about 0.3 ms. Only chunks on the screen are built again, and the overview at most once a second.

### Drawing units

- **Figures:** a unit is a shield in the colour of its owner, with the letter of its seat and the shape of its class. The player's own have a light rim. Units of one owner and class on one hex are one figure with their number. A hex has room for four figures; what is beyond that shares the last one. When a hex is narrower than about 20 pixels, figures become dots.
- **Class:** the server sends only the type of a unit. `web/src/game/unitClasses.json` says which class it has. `make units` makes that file from `content/units`, and a test fails if it is out of date.
- **Last seen:** these units are faint, stand still and have no link to a unit in view.
- **Interpolation:** `Motion` in `web/src/game` draws units 400 ms in the past. A unit on a step glides along it, from the tick when it left to the tick when it arrives, as the view says. Other units glide between their hexes in two views that have both arrived. One tick of the delay is needed for that; the other 200 ms are for views that come late. The view with the least delay in the last five seconds sets the clock. If the delay is wrong, units go up to 10% faster or slower until it is right again. A step that was stopped or changed ends where the unit is drawn, and the unit glides back.
- **No guessing:** units are never drawn further than the server has said for the time of the newest view, and stand still if none comes or the view is stale. A new unit appears and a removed one disappears with the newest view, without a glide. A unit also does not glide after a new connection, a gap of more than a second between two views, or a way of more than three hexes.
- **Cost:** with 3,000 units that all move in every tick, the scripts of a frame take 1.7 ms at p50 and 4.4 ms at p95, and the map keeps 60 fps at 1440 by 900 pixels. Taking in such a view takes about 3 ms more, five times a second. Measured in Chrome on an Apple M1 Pro. `tests/e2e/fog.spec.ts` [checks the scripts](#scripts-of-a-frame).

### Marking fights

The map marks attacks, damage, routs and losses, with a sound for each but the last. The marks are decoration: units are drawn as the newest view says, whether a mark plays or not.

- **From the view alone:** `web/src/game/fights.ts` compares two views that follow each other. After a new connection there is nothing to compare.
- **What the server tells:** whom the player's own units struck, and how those went that are gone, see [who strikes whom](anti-cheat.md#who-strikes-whom). It is in the delta of the round, in `View.strikes` and `View.lostUnits` of the client, and in no later view.

| Mark | When | Shape |
| --- | --- | --- |
| Damage | A unit in both views has less strength. Of a foreign unit the view tells only quarters | Rays around the unit |
| Rout | A unit of the player is routed and was not before | Two wide angles that point down |
| Loss | A unit of the player has fallen, starved or gone down. Not one that was disbanded, and not one that was aboard, because its ship has the mark | Two crossed strokes where it was |
| Attack of an own unit | The server says whom it struck | An arrow from one to the other |
| Attack of a foreign unit | A guess: a unit was damaged, and just one unit in view could have done it, which is foreign. It is at war with the other, in reach, and able to strike as far as the view says | The same |

- **What is not known is not marked:** a unit that loses strength without an enemy in view has only the mark of damage. If several enemies are in reach, or the unit is short of supply, no attacker is shown. An arrow from a foreign unit can still be wrong, because a hidden unit or a fort may have struck. It names only units that the player sees. An own unit is never guessed to have struck: the server leaves some strikes out, and then there is no arrow. A foreign rout, and a foreign unit that is gone, have no mark, because the view does not tell the one and not the reason of the other. Certain arrows of foreign units would need [more in the view](https://github.com/dobizz/imperyalismo/issues/138).
- **Under the figures:** marks never cover the class of a unit or the colour of its nation. So arrows between crowded hexes are partly hidden, and those that would be shorter than 6 pixels are left out. Marks differ in shape, not only in colour.
- **Nothing flashes fast:** a mark is not started again while it is there, which is at least 0.7 seconds. With `prefers-reduced-motion` marks neither move nor fade, and stay for as long as the fight goes on.
- **Sound:** a mark that is on the screen has a sound, always equally loud and from the middle. At most four sounds of fights play at once, and those of one kind start at least 0.7 to 1.5 seconds apart. Volume, mute and the wait for the first click are those of all sounds.
- **Tone:** marks are abstract. A siege, a raid and the fall of a town have none.
- **Cost:** all 480 marks (200 attacks, 200 of damage, 40 routs, 40 losses) are made with the map, share one texture and are used again. What is beyond that is left out. With 200 units that fight, the scripts of a frame take 0.4 ms at p50 and 0.6 ms at p95, 0.1 to 0.2 ms more than when they stand still, and the map keeps 60 fps at 1440 by 900 pixels. Measured in Chrome on an Apple M1 Pro. `tests/e2e/fight.spec.ts` [checks the scripts](#scripts-of-a-frame), and that nothing new is made on the graphics card.

## Match lifecycle and persistence

States: `lobby` → `starting` → `running` ⇄ `paused` → `finished`, or `cancelled` from `lobby`. A match that is `starting` or `running` can also be [suspended](#matches-of-other-rules), which is no state of its own.

1. The gateway checks a command's shape, session and rate limit.
2. The match assigns it a sequence number and an execution tick at least 2 ticks ahead.
3. The command is written to `match_commands`. **It must be stored before it is executed.** If the write is late, the command moves to a later tick, and that tick is stored first too.
4. The kernel executes it and the player receives `accepted` or `rejected`.

A command of an [agent](mcp-server.md#how-an-order-reaches-the-match) takes the same way. The gateway gives it to the match without a socket and waits for the result, and `source` in the log says `mcp`. The simulation never learns that.

The match never waits for the database. One write runs at a time and holds every command that waits to be stored, in order of their sequence. A failed write is repeated until it succeeds or the match stops, because nobody can know whether the database has stored it after all. So a sender gets no answer during an outage, and learns what became of a command by sending the same `client_command_id` again. After a restart, stored commands that had no turn yet run.

A command is at most 4 KiB, and at most 64 of a seat's commands wait at a time; more are refused at once. The state keeps the last 256 results of each seat, so a repeated `client_command_id` returns the first result after a restart too. The log refuses an ID that is older than that. Only in a match without an end does it forget IDs, after 90 days at the earliest; see [old commands](database.md#old-commands-of-an-infinite-match).

A snapshot is written every 5 minutes of play and on graceful shutdown. It holds the whole state and the commands that still wait, up to `last_seq`. Its format has a version and a checksum, and the server refuses a version it does not know. A new field in the state raises the version. `Coder.Since` then lets the field start empty when an older snapshot is read, so version 1 still loads. What cannot be empty is worked out: version 4 added technology, and nations of an older match know what they started with. Version 5 added strength, and older units have all of it; the secret for the luck of combat then comes from the hash of the state. It also added spies and sabotage, and in an older match nobody has spies. Version 6 added routs, and units of an older match that have no morale left rout when it is read. It also added unrest and new provinces, and an older match has neither. Version 7 added embassies, trade agreements and embargoes in treaties, and the figures that embassies show; an older match has none. It also added supply, and units of an older match are all supplied. Version 8 added how far subsidies and loans are, who is aboard a ship, occupations and sieges; an older match has none. Version 9 added wars, truces and what gives a nation a cause for war, reserves and standing orders, and which of the workers in training a rule asked for; an older match has none. Version 10 added the open offers of standing orders, and which buildings in the queues a rule asked for; the rules of an older match have no offer. Version 11 added notices of war, calls to arms, who broke a pact a short while ago, and which recruits in the queues a rule asked for; an older match has none. Version 12 added war points and peace conferences; the wars of an older match start with no points. Version 13 added vassalages, the taxes of the hour that tribute is taken from, and the nations that were annexed; an older match has none. Version 14 added who has lost the game, who has won it, and what became of the economy and the land of those who lost; in an older match nobody has lost, and a nation that is bankrupt or without land in it is judged when it goes on. Version 15 added the Congress; an older match has no proposals and no result, and goes on with the next vote of its calendar. Version 16 added blockades and the reports of raids; an older match has none, and its fleets begin to hold harbours when it goes on. Version 17 added the war points of wars that are over and the bands of the last scores; an older match starts with none of either. Version 18 added what the timeline of the results needs, daily totals and adopted resolutions; that of an older match starts when it goes on. Version 19 added the places of the last seasons; an older match without an end gets its first ones when the next season ends. Version 20 added the moves of capitals; an older match has none under way. The last tick of a match is not in the snapshot: like the seed, it comes from `matches` whenever a match starts or is recovered. Only copying the state holds up the tick loop; compressing and storing happen beside it.

Every second the server looks for matches in `starting` or `running` that nobody runs, so the lobby does not have to tell it about a new one. A starting match is built from its seats, seed and game data, and becomes `running` together with its first snapshot, at tick 0.

Recovery loads the newest snapshot, checks its state hash, and tries the one before it if it is damaged. It then runs the later commands at full speed, up to the last tick that the database knows of, and resumes. A stored command that never had its turn, because it was too late for its tick, moves to a later tick first. Match length is counted in ticks, so downtime pauses a match and does not consume it.

**State hashes:** after every 300th tick `match` works out the hash of the state and stores it in `match_state_hashes`, beside the tick loop. They outlive the snapshots, see [how long they are kept](database.md#retention).

- **A failed write** is logged and goes together with the next one, a minute later. Only a lost lease stops the match. What is not stored when the server stops is lost, unless a recovery comes through the same ticks again. Then the verification is less exact there, and nothing else changes.
- **A recovery** works out the hashes of the ticks that it runs again and stores those that are missing. A hash that is there already stays. If the new one differs, the server logs an error with the ticks, and the match goes on: to stop it would take the game from all players, and it would fail in the same way at every start. The first hash is the evidence, so the verification finds the difference later.
- **What players saw is kept.** Storing a hash also records its tick as reached, so a recovery never stops before it. And `last_seq` says which commands the match knew: one that is in the log for an earlier tick, but that the match did not know, was stored too late, and moves to a tick after the hash.
- **They are secret.** A hash comes from the whole hidden state. Only recovery and verification read them, and no message or view has them. `cmd/replay` shows the two that differ to the operator who runs it.
- **Cost:** 9 ms in the goroutine of the match with 3,200 units, and 6.5 ms late in a match of 16 bots, once a minute. Nearly all of it is writing the state down, which only that goroutine can do. That leaves the p99 of the [tick time](#performance-targets) as it was. A snapshot at the same tick uses the same hash. See the [load benchmark](../../tests/load/README.md). A match of 30 days stores 43,200 hashes, which take 6 MB.

**Verification:** `cd server && go run ./cmd/replay MATCH_ID` plays a stored match again from its seed and command log, and compares it with every recorded state hash and with the `state_hash` of every snapshot that is left. It uses `match.Verify`, which only reads and shares its code with recovery, so the match may still be running.

- **The report** names the last equal hash, the first one that differs, and the commands that had their turn in between, but not what they say. The program ends with code 0 if all hashes are equal, 1 if there is a difference, and 2 if it cannot tell.
- **How close it gets:** 300 ticks, which is 1 minute. A match, or a part of one, from before the hashes were recorded has only those of the snapshots: 5 minutes for the newest 12, and up to a day before that. If the replay cannot go on, it names the tick. If a command stands in the log for a tick before the match knew it, it names the command.
- **What it cannot see:** a change that no longer shows in the state at the next hash, such as another payload in a command that is refused in the same way, or in one whose effect a later command replaced before then. It also cannot see anything after the newest hash, and says how many commands came after it. A finished match has a snapshot of its last tick.
- **A match without an end** whose oldest commands are gone is checked from its oldest snapshot on.
- **A match that ended more than 90 days ago** has lost its log, see [what goes then](database.md#what-goes-90-days-after-the-end). The program says so and ends with code 2.
- **A difference is not yet proof of tampering.** It can also be a bug, or a program whose rules are not those that ran the match. Use the same release.

A match without an end would fill the log for ever, so its server removes [old commands](database.md#old-commands-of-an-infinite-match) every hour, beside the tick loop. A failure is logged and does not stop the match. What is left is always enough to recover from any snapshot that is left. Every server also removes the log and the chat of matches that [ended more than 90 days ago](database.md#what-goes-90-days-after-the-end), one after the other in a goroutine of its own.

**Eliminations and the end:** `sim/victory` decides at the end of each tick who has [lost](gameplay.md#elimination) and whether somebody has won. `match` sends each loser a last message, takes no more commands from the seat, and stops the loop once the match is over.

- The state is the source of truth. `eliminated_tick` and `elimination` of the seat, and `status`, `finished_at` and `winner_seat` of the match, are written from it at once, under the same fencing token as every other write. If that fails, it is tried again with each renewal of the lease, and once more after a recovery, so a crash in between loses nothing. Writing twice changes nothing.
- The lobby, the tickets and the bots read the database. Until it knows of a loss, the match itself refuses the seat.
- **The time** is up at the end of the tick `end_tick`, after everything else in that tick. `sim/state` decides this from the number that it got with the match, so a replay ends at the same tick. A match that is past it ends with its next tick.
- **The order at the end:** the loop stops, the last snapshot is saved, then the players get `GameOver`, and then the results are written. If the snapshot cannot be saved, nobody is told that the match is over, because after a recovery its last ticks run again. The sockets close with 4007 then.
- **The results are written exactly once.** `store.FinishMatch` is one SQL statement. It makes a `running` match `finished`, and the winner, the losers, `match_results`, `match_events` and `match_daily_scores` all hang on that change. So there is all of it or nothing, and a second attempt finds a finished match and changes nothing. The fencing token keeps out a server that has lost the match.
- **After a crash** another server finds the match still `running` and recovers it. From the last snapshot, or from an older one and the command log, it comes to the same end, since the results depend on nothing but the state. `TestResultsAreWrittenExactlyOnce` lets a server die at each of these moments.

A match that fails for any other reason than the database is left alone until the server restarts, because it would fail again in the same way. One with [other rules](#matches-of-other-rules) is not even claimed.

The simulation does not know who controls a seat: a seat keeps its nation for the whole match. Who does is in `match_seats` and nowhere else, so a recovered match goes by the database too. If a player deletes the account or leaves, `DeleteUser` or the lobby turns the seat into a bot, and joining late turns a bot into a person. `Running.Seats` in `match` tells the gateway and the bots who may send commands for which seat.

**A seat that passes on** does so in this order:

1. One transaction changes the seat. It locks the player first and then the match, like all others in the lobby, so two who join at once get two seats, or one of them `match_full`.
2. The lobby calls `Host.SeatsChanged`, and the server reads the seats of that match at once. If another server runs the match, or the read fails, the seats are read with the next renewal of the lease, at most 5 seconds later. A deleted account always takes this way.
3. From that moment the gateway and the bots refuse whoever had the seat. A bot that is thinking has its commands thrown away. The driver looks at the seats every second: it stops a bot whose seat a person has, and starts a new one, without a memory, for a seat that has none.

So the old owner, a bot or a person, can give commands beside the new one for at most 5 seconds, and in the usual case for the moment that the read takes. After that a nation can have nobody for about a second, until its bot starts. Commands that were accepted before still run.

One process owns a match through a row in `match_leases`. A lease lasts 15 seconds and is renewed every 5, which also records the tick that the match has reached. Each takeover increases a fencing token, and every command, snapshot and renewal checks it in its own SQL statement, while a lock on the row holds back a takeover. A process that lost its lease therefore cannot write. It stops the match without a snapshot as soon as a write is refused, or when it could not renew the lease in time. A server that shuts down gives its leases back at once; those of a server that died run out.

### Ledger audit

After every economy tick the host proves that goods and money are conserved. The check is `Economy.Audit` in `sim/economy`. It only reads, so it changes neither the state nor the ruleset version.

**What must hold**, for money and for each good, since the match began: everything created for a source, less everything destroyed for a sink, is the sum of all accounts. The accounts are the nations, escrow, cargo under way, buildings under construction and units in training. The ledger adds up each source and sink by itself, so this is the same as total before + sources - sinks = total after, but a mismatch can never be forgotten. In addition no account and no source or sink may be below zero, a transfer may create or destroy nothing, and all debts together must be what was lent and neither paid back nor written off.

**When:** `match` does it within the step, after all systems have run, also for the ticks that a recovery runs again. So nothing of a tick that does not add up is shown, hashed or saved. The rules have checks of their own in the middle of some ticks. If one of those fails, the same happens at once.

**On a mismatch:**

- **The match stops**, and its status becomes `paused`, together with a row in `match_pauses`. Other matches on the server go on. If the database fails, the server keeps the lease and tries every second. If the server stops before that has worked, the next one runs the ticks since the last snapshot again and judges anew.
- **Nobody claims a paused match**, so it stays paused after a restart. Its snapshots and log stay as they are, and it keeps the last tick that players saw.
- **The record** has the tick, the last tick that was good, and for each thing that does not add up the asset, the expected and the actual amount, and the account or reason if it is a single one. It comes from the whole state, so it is secret: only the log and `cmd/admin` show it.
- **The alert** is an error in the log, `the ledger does not add up, so the match is paused`, with `match`, `tick` and `details`, and two [metrics](#health-and-metrics).
- **Players** are disconnected with 4007, and the next ticket is refused with 409 `match_paused`. They learn that the match is paused, and not why.
- **An operator resumes it** with `cmd/admin resume MATCH_ID`, see the [runbook](../runbooks/paused-match.md). A server takes it within a second or so and recovers it from a snapshot of before the mismatch. If the rules or the log are the cause, the same tick fails again and the match is paused again.

**What it cannot see:** goods that a rule moves to the wrong account, an amount that is wrong but was booked properly, and everything that is not in the ledger, such as people, buildings and units. The state hashes and the [verification](#match-lifecycle-and-persistence) are for that.

**Cost:** 0.03 to 0.04 ms at p50 and at most 0.2 ms, once a minute, in a match of 16 bots with 340 to 400 accounts over 7 days. With 4,000 accounts more it is 0.34 ms. So the p99 of the [tick time](#performance-targets) stays as it was. See the [load benchmark](../../tests/load/README.md).

### Ruleset version

A server refuses a match that was started with another `content_hash` or `ruleset_version`, because it would go on differently. Each command, snapshot and state hash records the `ruleset_version` that ran it, and a replay never crosses versions.

**When to raise it:** `ruleset.Version` in `server/internal/match/ruleset` gets the next number in the same change as anything after which the same seed, content and command log could give another state or another state hash. When in doubt, raise it: a version too many only refuses matches, while one too few changes them and makes honest ones look altered.

| Change | Raise it? |
| --- | --- |
| A rule in `server/internal/sim`: a formula, an order of steps, a draw of the PRNG, what a command does or when it is refused | Yes |
| What the state holds or how it is written, so with every `SnapshotVersion` | Yes |
| A bug fix or a faster way in `sim` that gives another state in at least one case | Yes |
| The same that always gives the same state | No |
| Only `content/` | No, the content hash refuses these matches already. But if the test below fails, follow it: the raise refuses no match that would have gone on |
| Bots, the gateway, the client, the lobby | No. The commands of bots are in the log like those of players |

**Beside the other two marks:**

- `SnapshotVersion` says how to read the bytes of a snapshot, and most changes of rules leave it as it is. When it does change, the state hash of every match changes with it, so the ruleset version must too. That an older snapshot can still be read is not enough to go on from it: today only a server with the same ruleset version does. It is there for carrying matches over, below.
- `content_hash` covers the game data by itself. It cannot see code.

**What notices a forgotten raise:** `TestVersionIsRaisedWithTheRules` plays a match of six nations with a fixed script on the real map, with the real rules and numbers, and compares its state hashes with recorded ones. The version ends in the fingerprint of these hashes, as in `2-0123456789ab`, so neither can change without the other. If the test fails, it prints the new version and the new hashes. The hash of the game data is left out of that state, so that a corrected source or name changes nothing.

**What it does not notice** is a rule that its match does not touch: peace conferences, annexation, the end of a move of the capital and the change of owner after an occupation, which take 12 hours or more, all but a few of the historical events, rebellion, seasons, most technologies, buildings and units, and rare cases of any rule. After such a change, raise the number by hand and leave the fingerprint. Every kind of command must be in the script or have a reason why not, or another test fails.

**Matches that run when the version is raised** do not go on, and neither do they after a change of `content/`. They are [suspended](#matches-of-other-rules). A match that is still in the lobby gets the version of the server that starts it.

### Matches of other rules

A release with another `ruleset_version` or `content_hash` cannot run the matches that began before it. They are **suspended**: they stand still at the tick that they had reached, with everything that they had, until a server with their rules takes them or an operator ends them.

- **A server claims only matches with its own rules and game data.** `store.ClaimMatches` compares both, so a new server never holds the lease of a match that it would refuse, not even for a moment. The check when a match is loaded stays as a second one, and gives the lease back at once.
- **The mark** is `suspended_since` in `matches`. Once a second each server marks the matches that have no valid lease and need other rules than its own. It changes nothing else. `ruleset_version` and `content_hash` of the same row say which server the match needs.
- **A match counts as suspended** 15 seconds after the mark, and only as long as nobody has a valid lease. So nobody is told anything when a server of the old release restarts, or while it runs its matches beside a new one. Every reader uses the same condition, `isSuspended` in `store/suspended.go`.
- **It ends by itself** when a server that fits claims the match, which takes about a second. The claim removes the mark in the same statement and looks at no mark before. An old server that does not know the mark ends it too, because its lease counts.
- **Why it is no pause:** nobody claims a match whose status is `paused` until an operator resumes it, which is right for a [ledger](#ledger-audit) that does not add up. Here a server that fits must be able to go on without being asked. A row in `match_pauses` also needs the tick that went wrong, and its details are secret.

**Who is told:**

- **Players:** the lists and details of the [lobby API](#lobby-api) have `suspended`, and a ticket is refused with 409 `match_suspended`, whichever seat asks. A player who has lost gets `eliminated` and a stranger `not_found`, as always. The pages say that the game was updated and that the match waits for the operator. Agents find `suspended` in `list_matches`. Nobody can join a suspended match, as with a paused one.
- **No email and no notification.** There is none for a paused match either, and the alerts come from a server that runs the match.
- **Operators:** one warning in the log, `matches are suspended, because they began with other rules or game data than this program has`, with the matches, what they need and what the program has. It comes when a server finds new ones, so also once after each start, and not every second. Besides that there are the [metric](#health-and-metrics) `matches_suspended`, `cmd/admin suspended`, and the [runbook](../runbooks/suspended-match.md).

**What time does meanwhile.** Whatever counts in ticks stands still, and is not caught up. What counts on the clock goes on:

| Stands still | Goes on |
| --- | --- |
| The length of the match, its calendar and the time for late joins | The 24 hours in which a player can confirm a [request of an agent](mcp-server.md#how-it-goes). It then lapses, and the agent has to ask again |
| The terms of treaties, loans, proposals, notices of war, calls to arms, congresses and conferences | The end of a grant to an agent, if the player chose one |
| Work, research, marches, sieges and standing orders | What is paid for: a subscription, its 7 days of grace, and agent access |
| The 24 hours to bankruptcy and the 72 hours until a [caretaker](gameplay.md#the-caretaker) comes | Mutes and other sanctions |
| The days that a [tutorial](gameplay.md#tutorial) lasts | The 90 days after which an infinite match may drop old commands. Nothing is dropped while it is suspended, and the newest 12 snapshots keep what they need |

- **No nation loses anything in the game by a suspension.** When the match goes on, everything in it has the time left that it had. There are no turns, so there is no time for one to run out.
- **A suspended match still counts** towards the [active matches](monetization.md#what-is-sold) of a player, like a paused one. Leaving it is possible and final, as always, except for one that was `starting`.
- **Nobody is told when it goes on.** The caretaker then comes 72 hours of the match after the last visit, as usual.

**What does not exist yet:** a deployment that keeps a server of the old release for its matches, and carrying a match over to new rules, for which it would have to be drained, saved, and started again from that snapshot, by a [verifier](#match-lifecycle-and-persistence) that knows where the rules changed. See [#77](https://github.com/dobizz/imperyalismo/issues/77).

## Bots

A bot plays through the same two interfaces as a person. It has two halves.

- A **brain** in `internal/bots` decides. It gets the game data that the public catalogue is made from, its own nation, the current view and the results of its earlier commands, the last two as the protobuf messages that a client gets, and returns commands as messages. It never sees a type of the simulation: a lint rule allows it only a short list of imports, and a test in the package checks the same list. It is repeatable: its answer depends only on its seed, its memory and what it is given. It reads no clock and no other source of chance.
- The **driver** in `internal/bots/driver` connects brains to matches. It may use the match, the store, the rate limits and the feed of `sim/vision`, but not the world, the state or the rules.

For each seat of a running match that a bot controls, and for each whose player has been [away](#the-caretaker) for long, one bot runs, from when the match starts or is recovered, or the seat passes to a bot, until the seat passes to a person, the nation loses, the match ends or the server shuts down. Its memory and seed are lost in a restart. The seed is its own and never that of the match, which would tell where the deposits are.

A bot decides every 300 (easy), 100 (medium), 25 (hard) or 5 (insane) ticks of the match, by the [level](#levels), so a paused match has no decisions. The bots of a match are spread over the interval.

A bot never holds up a tick. In the goroutine of the match it only keeps the results of its commands and, when a decision is due and the last one is done, takes from its feed the view with only the changed hexes. The bot's own goroutine folds those into its map. So a slow bot piles up nothing: what it has not taken stays in the feed, which falls back to the whole map if it is too far behind.

- The brain gets a copy of the view, so it cannot change the match. A part that is the same as the last time is copied only once, so a brain must not change its view either: a later one shares those parts.
- A decision has 1 second, or the interval if that is shorter. An answer that comes later is thrown away. A bot has one decision at a time.
- At most half as many brains as there are processors think at once on a server, at least one. A brain that never returns keeps its place.
- A brain that panics starts afresh at its next turn. The log says which match and seat and where, but nothing of what the brain saw.
- At most 50 commands of one decision are taken. Each gets a new ID, is checked and encoded like a player's, costs a token of the seat, and goes into the command log with source `bot`. Nothing is sent for a seat that has just passed to a person.

**Cost:** for 16 insane bots and 3,200 units spread over the map, the goroutine of the match spends on them per tick, at p99, about 4 ms if units see 3 hexes and one in ten moves in each tick, 7 ms if they see 6, and 15 ms if they see 6 and all move. Measured once on an Apple M1 Pro. Most of it is the list of all units in sight, which is built whole for each decision.

### The planner

All levels play with the brain in `internal/bots/planner`. Where this text gives a number that depends on the [level](#levels), it is that of medium. Since the economy moves once a minute, it decides about that, recruits included, once for each economy tick. Units get orders at every turn, but only if something has to change, so a nation at peace is silent in between.

- **One summary, many parts.** A decision starts with one summary of the view: what is in stock, what each good gains in a minute once everything ordered is built, the labour and slots that are left, and the administrative load once the people have grown until they eat all the food. The parts of the planner go through it in turn and add what they order. Each is in a file of its own, so other planners can join the list.
- **One budget.** The order of the parts is the order of spending: food, solvency, [diplomacy](#diplomacy), recruits if an enemy is near, materials, administrative capacity, connections, growth, research, recruits otherwise, spies, trade. A part that cannot pay yet takes its price out of the budget all the same, so that no later part spends what it is saving for. Money for an hour of upkeep, for two hours of subsidies and instalments, and some timber stay as a reserve, which only food may touch.
- **Nothing important is remembered.** Queues, training, surveys, research and offers are read from the view. The memory holds only the minute of the last decision, when offers were posted, which orders were refused, and for the army the last order of each unit, its targets and when a town was last threatened. What diplomacy remembers is listed [there](#diplomacy). A refused order waits 10 minutes, and twice as long after each further refusal, up to a day. A refused offer to buy stops all of them, because a debt or a loan in default stops them all.
- **Food:** if less is made than eaten, it builds farms wherever there are hands, before everything else, and buys food if any is for sale. Otherwise it makes 12% more than is eaten, so that births are never held back, but only as far as it can govern the people whom that feeds.
- **Solvency:** in debt, or with a loss and nothing beyond the reserve, it takes back what is not paid and orders nothing but food. If insolvent, it also takes back what is paid.
- **Materials:** it looks for the fewest buildings that lead to a good, such as a sheep farm, a weaving shop and a paper mill, and builds no workshop whose inputs would run out. A nation that has lost every place for a logging camp uses its last timber for farms, then for one sawmill and seats, and buys more if it can.
- **Administration:** a governor's seat comes before the people need it, and as soon as there is no room for those whom the next farm feeds. A quarter as many slots as there are provinces, at least one, are kept for seats.
- **Growth:** mines for gold and silver, farms, surveys of one province at a time, some luxuries, and artisans where hands are short and luxuries are there. **Research** takes one technology at a time, the one that earns most for its price, if it pays within 72 hours. The [leaning](#leanings) to learning lets it study others too. Once nearly all slots of the land are used, insane also buys luxuries and trains up to a fifth of the people as artisans.
- **Trade:** it buys what it lacks for up to 1.3 times its worth, food for up to 3 times, and sells what is beyond its own stock, 60 units of most goods, for what it is worth. The [leaning](#leanings) to trade keeps less and asks for less. The worth of a good comes from the labour and goods in it, or from the prices of the last 48 hours within limits. It never counts on an answer.
- **Spies:** only insane has any, and only with ten times their price to spare. They steal a technology if the money and time that this saves on average are worth more than the mission: first from nations that have it by their history, then from those that it likes least, never from partners, and not twice where there was nothing. The others watch for spies at home. One of them scouts a town that nobody sees before the nation declares war for it, and the declaration waits for that.
- **Historical events:** a question is answered at the next decision. Easy and medium take the default. Hard and insane (`weighs_events`) add up what each choice brings their own nation: goods and money at their worth, units at their price, and a point of relation as a ducat. The default wins a tie. What it costs others does not count.
- **Not yet:** it does not use where deposits can be. The regions are public in the [encyclopedia](#encyclopedia), but not their weights.

#### Units

The army has files of its own in the same package and a second summary: the own units, the hostile ones, and all known towns with their holders. It knows only what the view says. Terrain that has been seen is kept, with the ways over it, but would come back with the next view.

- **Unseen enemies:** a unit that went out of sight counts in full for 10 minutes where it was last seen, then less and less, and is forgotten after an hour. A unit of the same kind in sight again stands for it. An unseen garrison is taken for 2 units of the simplest infantry, or 4 in a capital. A siege by nobody in sight counts too.
- **Odds:** one function compares two groups by strength, morale, supply and the matchups of their classes, with the cover of the terrain, forts and town walls. It returns the power of the attackers in percent of that of the defenders. All limits below are such odds. It simulates no battle.
- **Threats:** an enemy counts for the town that it can reach first, if within 15 minutes, and for others that it can reach within 5. Sieges come first, and those with the least time left before others. Nations at peace are only a reason for a garrison.
- **Garrison:** one unit at the capital, then one at each town within 6 hexes of the land of a nation without a pact. People and upkeep of the army are limited to a share of the population and the income: 4% and 10% at peace, 8% and 20% with a cause for war against a neighbour, 15% and 35% with an enemy within 15 hexes, 25% and 50% when a town is threatened or lost. It recruits the best kind that it can pay and supply, at most 3 orders a minute, and nobody while there is hunger or debt. At peace 25 lumber stay for a governor's seat. Only when a town is threatened or lost may recruits use half of the money reserve, because a young nation has little else. If insolvent, it takes back recruits and dismisses units, unless an enemy is near.
- **Defence:** the nearest units come until the odds of the enemy are down to 67. They meet at a town nearby and go on together. If the odds stay above 100 with all who can come, nobody else comes, and above 130 those who are there leave for the nearest safe town. A fort or the capital holds out up to 160, since that slows the siege. The defenders stay for 5 minutes after the last threat.
- **Attack:** one target at a time, or three for insane if there are units left over for each, within supply: the near ones first, and the nation's own lost towns and capitals before others. An army goes with odds of 150, or 200 against a fort, and leaves one unit in five, at least one, at home. It keeps its target until the odds fall below 90 or the siege stands still for 15 minutes. If it knows no town of the enemy, one unit looks for it at the edge of the known land.
- **War of its own choice:** only with a cause, or for hard and insane also without one while its reputation is at least 65 or 50, against a nation whose land it can reach by land within supply, without any pact, notice or truce, at peace with all others, with 300 ducats, and with odds of 200 over all that the other is known or assumed to have, and its overlord. The view does not show the pacts of others, so it cannot count those. It attacks no vassal of its own, and starts no war as a vassal. The [leanings](#leanings) to expansion and caution change some of this: with the first, bots of all levels go to war without a cause and with somewhat lower odds, with the second they need higher odds and a better reputation.
- **Retreat and supply:** units that lose, have nothing to do or are short of supply go back to the nearest safe town of the nation or an ally. It sets no standing orders.
- **Ships:** those that the nation has drive off warships within 6 hexes of its harbours with odds of 130, and flee from stronger ones. If no hostile warship is near its harbours, they go to the nearest harbour of an enemy within 30 hexes, with odds of 130 over what is known to be there, and so [blockade](gameplay.md#blockade) it and raid on the way. It builds none and lands nobody; that would belong in `navy.go`.
- **Few orders:** a group gets one command. The same order is repeated to a unit after 2 minutes at the soonest, and another one follows after 10 seconds. Orders to units use what the economy leaves of the 50 commands.

#### Diplomacy

Diplomacy has files of its own in the same package and a third summary, the powers: how strong, how near and how reliable each nation is, and what binds it to this one. It comes only from the view, which does not say who is a person, and is repeatable like the rest: a seed only spreads the bots over the minute and varies how long they take.

- **Pace:** one round a minute, with at most 3 commands. An answer takes 1 to 3 minutes. At most 2 proposals of its own are open. The same nation gets no other one for 30 minutes, or for 6 hours after one that was declined or got no answer in 6 hours, which is then withdrawn.
- **One number:** each treaty is worth a number of ducats. Goods count at their trade worth: 130% if they are lacking, 100% if they are useful, 50% beyond that and nothing beyond three times the stock that it keeps. What it gives counts at 90% from its surplus and at 150% otherwise. All of a good counts together, so it does not matter how a deal is split.
- **Later payments** lose a quarter of a percent an hour, and what the reputation of the payer takes off: a tenth at the reputation of the start, everything for who broke a treaty or a loan not long ago. What the nation itself owes counts in full.
- **Limits:** it signs nothing that it cannot pay from what is beyond its reserve, nor instalments that take more than half of what it earns or has left. All that another nation owes it, as loans or as subsidies for which it gives something, stays below its income of an hour. Who has not paid once gets no credit for the rest of the match. It takes at most 2 loans.
- **Agreements:** an embassy or a trade agreement is worth a little. A pact is worth more with a near and strong neighbour, with an enemy of an enemy, and for longer, up to 72 hours. It costs more for each partner that it already has to help and for each war of the other side. An embargo costs the trade. Peace depends on what is occupied, the points, the odds, the debt and the number of wars.
- **No favours for sale:** for agreements that cost the other side nothing it pays at most 25 ducats, once a day for each nation. The end of a war and a rescue have no such limit.
- **Answers:** it signs above a margin of 2% and a ducat, which grows with bad reputation and relation and halves for friends. If up to a quarter is missing, it answers once with other terms. Otherwise it declines. A kind of term that it does not know is always declined.
- **Proposals:** peace in a war that it loses, that has lasted 3 hours or that is one of several, with money if it is losing; embassies with neighbours; pacts with stronger neighbours and with enemies of its enemies; trade agreements after 5 recent trades; and goods that were lacking for an hour, from a friend.
- **Vassals:** it becomes one only if it is insolvent and gets the debt paid, or if half of its land is lost and the overlord is stronger than the enemy. It never agrees to its own annexation. It takes a vassal unless an enemy of that one is too strong, and annexes only what leaves its load below 125% of the capacity.
- **Calls:** it follows one that binds it, also as an overlord, unless it is in debt, beaten, or the enemy is twice as strong as the two together. Others it follows only against the leader or somebody it dislikes, with odds and without another war.
- **Conferences:** a winner opens one or joins when it has no more target, at a balance of 60, or after a day. It demands what it occupies, then what is near, then money, within its balance and the 125%. A loser waits 15 minutes, accepts what is less than it expects to lose, refuses while the war goes well, and is silent otherwise.
- **Congress:** it votes for the side that it likes better: the relation, 100 more for a friend, 200 less for an enemy and 50 less for the leader. It says nothing if its silence means the same. It proposes one resolution, against the nation that it likes least, if that is at -50 or less: its claim to land of it if it has one, else an embargo on an enemy or a condemnation of anybody else. It takes it back if the two become friends. A recognised claim makes it demand more in a conference.
- **Leader:** might is 10 for each province, 5 for each soldier and half of that of the vassals. A nation 1.5 times as strong as the second is the leader. Then its neighbours and enemies are worth more as partners and get proposals first, while pacts with the leader are worth less and every trade with it costs 10% more. Bots agree on nothing in secret.
- **Nations without a player:** one that has lost with land left is a minor nation to the brain, by what the view says. If the bot is at war with it, it proposes peace, unless it occupies a town there.
- **Minor nations:** it courts at most 2, each within 15 hexes (from a town to the other town, or to the land if it has not seen that town), at peace, if it can pay the whole way from its surplus and half of its earnings, can govern the land, and nobody is ahead. It looks every hour whether it can pay more. It stops when it is short of money, or behind or blocked for 8 hours, and a little longer for some bots, so that two do not block each other forever. It never attacks them.
- **Memory:** when it last talked, what it has seen and proposed, whom it leaves alone until when, the favours of the last day, who has not paid, and since when a good is lacking or a rival ahead. If that is lost, it trusts a cheat again as soon as the world does.
- **The mandate:** `mandate` in `powers.go` says whether a brain may go to war or give up land and independence. A [caretaker](#the-caretaker) has neither, and `keep`, which leaves out all parts that are for growth and makes the others change as little as they can. The brain of the [balance suite](../../tests/balance/README.md) that expands without control has one that lets it take more land than it can govern. No level has that.

The thresholds are constants of the planner and not balance numbers, because they are how it plays and not a rule of the game.

**Cost:** for 16 insane bots, 8 of them at war with some 16 units each, a decision takes 9 to 29 µs on average at war and 1 to 3 µs at peace, and 0.6 ms at the longest. Measured once.

### The caretaker

What it does is in [gameplay.md](gameplay.md#the-caretaker). It is a bot like the others, with four differences.

- **Who is away** is worked out by the match, from two things: the last visit that the database knows (`last_seen_tick`, or `joined_tick` after a late join, or the start), and who has been attached to the match since it runs here. The host reads the visits with the seats, when the match starts and with each renewal of the lease, so it holds after a restart and when another server takes the match over. If they cannot be read, what is known stays. The seat in the database never changes.
- **One decision point:** `Match.Attach`, `Match.Caretake` and `Care.Submit` all run in the goroutine of the match, one after another. `Attach` notes that the player is here, takes the view away from the caretaker and cancels its context, all before the player gets the first view. `Care.Submit` asks in the same step in which the command gets its tick whether the player is still away. So no command of a caretaker is accepted after the player has come back, without any waiting or polling. One that was accepted before runs in its tick, which is at most 32 ticks later. The driver only looks once a second for seats that need a caretaker.
- **Two fences:** the planner gets the mandate `keep`, and `caretakerMay` in the driver checks each command after the brain, by a list of what is allowed. All else is refused, so a mistake in the brain cannot break the promise, and neither can a new kind of command: a test fails until somebody decides about it. A treaty may be signed only if the view shows it with no terms but peace, non-aggression and gifts to the nation.
- **Silence:** its logs name neither match nor seat, also when it crashes, and the metrics count it among the other bots.

Its commands go through the limits of the seat into the log with source `bot`, so a replay needs to know nothing of it. The report of the time away works out from the last visit when it came, and nothing about it is stored. `caretaker_since_tick` tells the player.

`make bot-caretaker` runs 50 matches in which a player leaves on the first day and stays away for 5 days: at peace, at war, with demands in conferences, with offers of vassalage and alliances, called to arms, with an army that the nation cannot pay, both at once, and with a player who never came. Each runs once with a caretaker and once with nobody. It fails if a caretaker declares a war, cedes land or becomes a vassal, or if the nations with one lose more land or go hungry for longer than those with nobody. The normal tests play each situation for one to three hours, which is too short for a conference.

Measured on 28 December 2026, the sums of all 50 matches:

| | With a caretaker | With nobody |
| --- | --- | --- |
| Wars it declared, times it became a vassal | 0 | 0 |
| Provinces it ceded, by silence in a conference too | 0 | 39 |
| Provinces it lost in all | 12 | 47 |
| Minutes with hungry people | 2,704 | 25,988 |
| Minutes insolvent | 1,440 | 3,608 |
| Matches in which the nation lost the game | 1 | 2 |

The hunger is that of one nation, Muscovy, whose player never came: after 72 hours with nobody it was too late. The insolvency is that of the nation that lost the game, Ming in a conference against a stronger army.

A caretaker is not always the better choice for a nation that is losing a war. It refuses the demands in every conference, as it must, so the war goes on. With nobody there, silence may give away two provinces and bring peace. In an earlier run Poland-Lithuania survived that way, and lost the game with a caretaker.

### Levels

What tells the levels apart is in `content/balance/bots.yaml`, and `bots.LevelOf` reads it. Four numbers of a level are the same for all of them, what it keeps, asks for, studies and wants a pact for: only the [leanings](#leanings) change those. No part of the brain asks for the name of a level, only for its numbers: the interval, the planning depth of research, surveys, stores of food and luxuries, the size of the army and its garrisons, embassies, open proposals, courted minor nations, resolutions, when, on how many fronts and with how many spies it goes against others, whether it weighs the choices of historical events, and those four. None is a bonus. The driver knows no other difference than the interval, and view, commands and limits are the same for all. The server does not start if a number is missing or outside its limits.

A level **beats** another one in a match if its nations have the better place in the final ranking on average; the same average is half a win for both. Each match has 8 nations of each level in turn, drawn from its seed, and lasts 7 days. Each seed is played twice, the second time with the levels swapped, so both levels play each nation in the same neighbourhood. The average place counts all nations and not only the winner, who is often the largest one, and does not depend on how the scores are scaled. A level must beat the next lower one in at least 65% of 100 matches.

- `make simulate ARGS="-compare easy,medium -matches 100"` plays such matches and adds the comparison to the results: wins, with the 95% interval of Wilson, how often each level had the winner, and for each level the average place and scores, the nations that lost and the orders. `simulate.Compare` does the same in code. The two matches of a seed are not quite independent, so the interval is only a guide.
- `make bot-levels` compares each level with the next with few matches, to notice when a change turns the order around. It takes some minutes. `make bot-levels BOT_LEVELS_MATCHES=100 BOT_LEVELS_LEAST=65` is the whole check, for which a computer with 8 cores needs about 4 hours.

| 100 matches, seeds 1001 to 1050 | Wins | 95% interval | Had the winner | Average place | Average score |
| --- | --- | --- | --- | --- | --- |
| Medium against easy | 93 | 86 to 97 | 93 | 6.9 and 10.1 | 1201 and 964 |
| Hard against medium | 100 | 96 to 100 | 94 | 6.3 and 10.7 | 1404 and 1117 |
| Insane against hard | 80 | 71 to 87 | 87 | 7.5 and 9.5 | 1430 and 1302 |

Played on 27 December 2026, 4 hours and a quarter in all. The numbers were chosen with the seeds 90001 to 90008 and 90101 to 90105. No nation lost and no order was refused.

That was before the [leanings](#leanings), which both sides now have. With them, medium beat easy in 20 of 20 matches (84% to 100%, seeds 83201 to 83210), hard beat medium in 19 of 20 (76% to 99%, seeds 83101 to 83110) and insane beat hard in 31 of 40 (62% to 88%, seeds 83001 to 83020). The order holds, but for insane against hard the interval goes below 65%. Both are from before minor nations that joined counted for the score.

### Leanings

Each playable nation has one [leaning](world-and-history.md#leanings-of-the-bots) in `content/nations`: trade, expansion, caution, diplomacy or learning. It is a taste and not a strength. What a leaning does is in `content/balance/leanings.yaml`: small shifts of numbers that each level has already. The bot's brain adds them to those of its level, in `bots.LevelFor`, and knows no other difference.

- **Limits:** a shifted number stays within the limits that hold for every level. What a level does not do at all, such as an easy bot that courts nobody, it does not learn from a leaning. The interval cannot be shifted. The server does not start if a leaning has no number, or a number shifts nothing.
- **Whose:** only a bot plays by a leaning, also one that goes on for a person who has left the match. It changes nothing for a person who plays the nation. `planner.New` makes a brain with the leaning and `planner.Neutral` one without. A caretaker, `planner.Caretaker`, has none either, since it stands in for a person.
- **Who knows:** the leaning is public content, like the history of the nation. The page of the nation in the [encyclopedia](#encyclopedia) shows it with its reason and sources. A view says nothing about it, nor about who is a bot.

**The same strength** means: a nation that a bot plays with its leaning wins neither clearly more nor clearly less than the same nation without it. It is measured in matches of 7 days with 16 nations, drawn from the seed, where each two seats in a row have the same level, all four levels in turn, and every other seat plays without its leaning. Each seed is played twice, the second time the other way round, so each nation plays both ways on the same seat among the same nations.

1. **Places:** the side with the leanings has the better average place in 50% of the matches, within 3 points. The same average is half a win.
2. **Victories:** the best nation of a match has its leaning in 50% of the matches, within 3 points. Where the matches are too few for that, 50% must at least lie inside the 95% interval.
3. **Scores:** the average total score with the leanings is within 3% of that without, for each level over all leanings and for each leaning over all levels. So neither levels nor leanings can cancel each other out.
4. **Cells:** the scores for each leaning at each level are reported. None may differ by more than 5% and at the same time by more than twice its standard error.

An estimate has to be within its limit. It is only proven if the whole 95% interval is. With n matches the first two have an interval of about ±98/√n points at most, so a few hundred matches cannot prove 3 points for them: that would need about 1000. The scores are sharper, because the same nation in the same neighbourhood is compared with itself. All intervals and standard errors take the seeds as independent and not the nations of a match.

`make bot-leanings` plays such matches and says for each leaning how strong it is and which choices it changes beyond chance. Its last table has the cells: the change of the score with its standard error, and the first places. `make simulate ARGS="-leanings -matches 20"` does the same with other flags, and `simulate.CompareLeanings` in code. The results of every match have the `choices` of each seat: what it offered, sold, proposed, studied, recruited and declared, and what it had at the end. A test in the package of the planner checks for each leaning one order that the same nation does not give without it.

180 matches, seeds 82001 to 82090, played on 27 December 2026 in 2 hours and a quarter. The numbers were chosen before, with other seeds. The brackets have the 95% intervals.

**The tables below are from before two later changes** and were not measured again: the planner now keeps room for its next farm, which mostly matters for nations with much land, and minor nations that joined count for the diplomacy score. Run `make bot-leanings` for numbers of today.

| What | Result | Limit |
| --- | --- | --- |
| 1. Matches in which the leanings had the better average place | 51.4% (47.7 to 55.1) | Kept by the estimate, not proven |
| 2. Matches in which the best nation had its leaning | 49.4% (44.9 to 54.0) | Kept by the estimate, not proven |
| 3. Average score, for each level and each leaning | Between -0.2% and +1.0%, see below | Proven |
| 4. Cells | The largest is -3.2% | Kept |

The change of the average score with the leaning, with its standard error. In brackets, how often such a nation was the best without the leaning and with it.

| Leaning | Easy | Medium | Hard | Insane | All levels |
| --- | --- | --- | --- | --- | --- |
| Trade | +3 ± 16 (0, 0) | -16 ± 15 (0, 0) | +13 ± 9 (0, 0) | +24 ± 15 (1, 1) | +6 ± 7 (1, 1) |
| Expansion | -5 ± 16 (2, 3) | +20 ± 21 (1, 5) | +39 ± 20 (11, 13) | -6 ± 23 (23, 17) | +12 ± 10 (37, 38) |
| Caution | +4 ± 9 (0, 0) | -13 ± 12 (0, 0) | +4 ± 17 (7, 8) | -9 ± 22 (23, 20) | -3 ± 8 (30, 28) |
| Diplomacy | +20 ± 13 (0, 0) | -4 ± 16 (1, 0) | -23 ± 24 (7, 5) | +14 ± 23 (15, 16) | +3 ± 11 (23, 21) |
| Learning | -29 ± 21 (0, 0) | +17 ± 16 (0, 0) | -16 ± 13 (0, 0) | +35 ± 15 (0, 1) | +3 ± 8 (0, 1) |
| All | +2 ± 7 (2, 3) | 0 ± 8 (2, 5) | +8 ± 8 (25, 26) | +11 ± 9 (62, 55) | +5 ± 4 (91, 89) |
| Score without | 949 | 1107 | 1354 | 1483 | 1223 |

Of 20 cells one is beyond twice its standard error, which is what chance gives: insane with learning, at +2.7%. What the leanings change beyond chance:

| Leaning | Pairs | Better place with it | Without it and with it |
| --- | --- | --- | --- |
| Trade | 369 | 52% (48 to 55) | Sales 872 and 1811 ducats |
| Expansion | 372 | 52% (48 to 56) | Wars declared 0.13 and 0.29, army 10.0 and 10.7 units, provinces 9.0 and 9.3, pacts 0.38 and 0.26 |
| Caution | 235 | 53% (49 to 57) | Wars declared 0.17 and 0.03, recruits 44 and 39 |
| Diplomacy | 295 | 51% (46 to 55) | Proposals 8.4 and 10.6 |
| Learning | 169 | 51% (46 to 57) | Technologies 30 and 52, research 3045 and 4895 ducats |

- Diplomacy proposes more, but does not get clearly more treaties. At easy and medium, where nobody starts a war without the leaning to expansion, caution shows only in who gets an offer of a pact.
- **An earlier try failed.** With larger shifts for caution and expansion, among them a larger army at peace, the averages over all levels were the same too (200 matches, seeds 80001 to 80100). But nations with their leaning won 80 matches and those without it 120: easy bots gained and insane ones lost. That is why victories, levels and cells are in the definition, which was changed before the measurement above.
- **Growth could stop for good.** A nation builds no farm if the people whom it feeds are more than it can govern, and built no governor's seat as long as there was room for 5 points of load. When a better farm needed more than that, it waited forever. One match of Ming China with caution was looked at in detail and stood still like that, with a third of its usual army. In the earlier try, hard and insane bots ended so in 22 of 28 matches as Ming China with caution, and in none without. With the present numbers it is none of 38 both ways. Since task P8-08 the planner keeps room for its next farm, so this is over.
- Victories are very uneven between nations: Ming China 47, Poland-Lithuania 32, Castile and Aragon 30, France 24, the Inca Empire 19, Austria 11, and all 18 others together 17. The [balance suite](#balance) is about that.

### Balance

`make balance` measures how often each nation and each path wins, and whether expansion without control pays. It fails if a limit is broken. `make balance-short` does the same with few matches. The definitions, the limits and the latest results are in [tests/balance](../../tests/balance/README.md). `simulate.MeasureBalance` and `simulate.CompareExpansion` do the same in code.

The nations are not balanced yet, so `make balance` fails, and task P8-08 is open. In the latest measurement of 30 December 2026, with 112 and 24 matches on seeds that nothing was fitted to:

- The paths are even: economy has 32% of the victories (24 to 41), diplomacy 31% (23 to 40) and military 37% (28 to 46). Before the [score](gameplay.md#score) counted size for each province of the start, military had 82%.
- The Delhi Sultanate won 54% of its matches (42 to 65), Austria 40% (29 to 52) and Vijayanagara 30% (21 to 41), where 6.25% ± 3 points is allowed. 16 nations won nothing. The nations that win are those with several minor nations next to them.
- Expansion without control costs 298 points (235 to 362), so the rule against it works.

### Trials

`internal/bots/trial` runs a match and its bots without a server: after each tick the bots whose turn it is decide at once, and their commands run two ticks later. So the same seeds give the same match. `make bot-trial` lets each nation play alone for 7 days, at most 4 matches side by side, and stops at the first one with hunger, insolvency or no growth. Then it lets 16 bots play together for a day, and measures the decisions of 16 bots of which 8 are at war, both for information, with the treaties, wars and refusals. For `make bot-caretaker` see [the caretaker](#the-caretaker), and for `make bot-signals` see [Detection](anti-cheat.md#detection).

`cmd/simulate` plays whole matches of bots to the end and prints their results as JSON: `make simulate ARGS="-matches 4 -nations 8 -levels medium,hard"`. The flag `-h` lists the others, such as named seats, the length and an earlier end at the same pace. For each match it gives the seed, the seats with their orders, choices and growth by day, how it ended, the ranking with the exact scores, how nations lost, and the hash. Matches run side by side, half as many as there are processors unless `-parallel` says otherwise, and do not depend on each other. So the output is the same for the same flags and code. Times go to standard error. If a match fails or somebody presses Ctrl-C, it prints the matches that are over and ends with an error. With `-results file` each match is also written to a file of JSON lines as soon as it is over, and the same command goes on from there. The first line has the options, the hash of the content and the hash of the program, and any difference is refused, because then the missing matches would not fit to the others. The output is that of a run without a stop. Tests get the same from `internal/simulate`.

| Seats, for a match of 7 days | Days a minute, one match | Four side by side |
| --- | --- | --- |
| 16 medium | 4.1 | 14 |
| 16 insane | 3.3 | 12 |
| 8 medium | 6.5 | 24 |
| 4 medium | 8.9 | 32 |
| 16 of all levels, played to the end | 1.9 | 7.1 |

Measured on 28 December 2026 on an Apple M1 Pro, on the first day of a match, except in the last row. Later days are slower. Most of the time goes to the views, which the bots need, and no hash is worked out before the end. To keep that cheap, vision looks again only at units that moved and hexes that changed, and `Feed.Catch` gives a bot the same message again for a unit that looks the same.

The normal tests play short wars with real content: a scripted attack that takes the town of a nation without a brain and is beaten by the planner, attackers and targets that are too strong, a war that it wins, two bots at war for hours, twice with the same seed, and seven bots that sign treaties, end a war and win a minor nation. In the package of the planner, a table has deals with the expected answer, and a greedy player that keeps no promise proposes treaties for two weeks and must gain almost nothing.

## Lobby API

JSON over REST, for signed-in players only. The rules are in `lobby` and the endpoints in `httpapi`. Changes need the right `Origin`, and a body of at most 4 KiB without unknown fields.

| Request | Body | Success |
| --- | --- | --- |
| `GET /api/matches` | None | 200 `{"open": [summary], "mine": [summary], "finished": [summary]}` |
| `POST /api/matches` | `name`, `duration_days`, `max_seats`, `private`, `bots` | 201 details |
| `GET /api/matches/{id}` | None | 200 details |
| `GET /api/matches/{id}/results` | None | 200 [results](#results-of-a-match). 409 `no_results` before the end, and 403 `premium_required` for a free player once the match has been over for 30 days |
| `POST /api/matches/{id}/join` | `{}`, or `{"invite_code": "..."}` for a private match | 200 details |
| `POST /api/matches/join` | `{"invite_code": "..."}` | 200 details. For a player who has only the code of a private match |
| `DELETE /api/matches/{id}/seat` | None | 204. The player [leaves](gameplay.md#joining-late-and-leaving). In the lobby the seat is free, and if it is the host, the match is cancelled. In a match that runs or is paused a bot takes over, for good. A tutorial is over |
| `GET /api/nations` | None | 200 `{"nations": [{"key", "name"}], "minor": [{"key", "name"}]}`. Nobody can choose a nation in `minor`. |
| `GET /api/catalogue` | None | 200 [game data to display](#game-data-to-display) |
| `GET /api/encyclopedia` | None | 200 what only the pages of the [encyclopedia](#encyclopedia) show |
| `PUT /api/matches/{id}/nation` | `{"nation": "<key>"}` | 200 details |
| `POST /api/matches/{id}/start` | None | 200 details, with `status` `starting` and a nation in every taken seat. An infinite match needs the `infinite_match` entitlement again |
| `POST /api/matches/tutorial` | None | 200 details of the player's [tutorial](gameplay.md#tutorial), which starts now or goes on already. 409 `too_few_nations` if the game data lacks its nations |
| `POST /api/matches/{id}/ticket` | None | 201 `{"ticket": "..."}`, which opens a [game socket](#game-socket) |

- `name` has 3 to 60 printable characters. `duration_days` is 7, 14 or 30, or null for an infinite match. `max_seats` is 2 to 16 and counts everyone. `bots` lists one level per bot: `easy`, `medium`, `hard` or `insane`.
- `open` holds the newest 100 public matches that the player can join, also those that run and take [late joins](gameplay.md#joining-late-and-leaving), as long as a server runs them. `mine` holds the player's active matches, and `finished` the last 20 that are over, for a free player only those of the last [30 days](monetization.md#what-is-sold).
- A **summary** has `id`, `name`, `host` (a display name or null), `is_host`, `status`, `duration_days`, `max_seats`, `seats_taken`, `bots`, `private`, `created_at`, `late_join`: the match runs, is young enough and has a bot whose nation is in the game, and `suspended`: it stands still because the [game was updated](#matches-of-other-rules), whatever its `status`.
- **Details** add `seats`, and `invite_code` for the host of a private match. A seat has `seat_no`, `player` (a display name or null), `you`, `controller` (`human` or `bot`), `bot_level`, `nation`, `picked`, `agent` (its player [lets an agent play](mcp-server.md#what-others-see)) and `eliminated`. For the player's own seat it also has `elimination` (`military`, `economic`, `diplomatic` or `resigned`) and `eliminated_tick`, which are null for others and as long as the nation is in the game. Details also have `winner`: the `seat_no` that has won, or null, and `ended_by`: `time`, `last_nation`, `nobody`, or null while the match goes on.
- **A tutorial** has `tutorial` true. It is in `mine` while it goes on, and never in `open` or `finished`. It has no `invite_code` and no `late_join`, joining it is refused with 404, and its results with 409 `no_results`. When its player ends it, the row is `finished` at once, and the server that runs it stops it: it is told, and it also finds out with the next renewal of the lease.
- The host takes seat 1. Joining twice changes nothing and succeeds.
- A player who has [lost](gameplay.md#elimination) keeps the seat and can still see the details. Joining again is refused with 409 `eliminated`, by ID and by code. The match is no longer in `mine` and does not count as active.
- **Joining late** uses the same requests as joining in the lobby. The server judges by `current_tick` in the database, which a renewal of the lease writes, so it can be up to 5 seconds behind. The rules are checked in this order: lost, already in, private without the code, left, closed, full, too many matches.
- **Leaving** in the lobby frees the seat and a reserved nation. A match that has started keeps who left in `match_departures`, and refuses them with 409 `left_match`, or 404 if it is private and they do not send the code. Leaving again gives 404, and while the match starts 409 `match_closed`.
- Only players in a match can see it once it leaves the lobby, or if it is private. The exception is a public match with `late_join`, but not for those who have left it. Others get its details with no `seats`. The seed is never sent.
- Reserving again replaces the earlier reservation. Only the host may start, with at least 2 seats taken. Seats that nobody took stay empty.
- Starting pins the match to the current rules and game data. Nations are drawn from the stream `lobby/nations` of the match seed.
- An invite link is `/lobby/{id}#<code>`. Browsers do not send the part after `#`, so the code stays out of access logs. The client keeps it in the tab's session storage during a sign-in, which would lose it.
- `/lobby/{id}` shows a match before it starts and `/match/{id}` its map. There is no push to the lobby: its pages ask again every 3 seconds (one match) or 10 seconds (the list), and not while the tab is hidden.

### Store API

JSON over REST, in `billing`. The rules are in [monetization.md](monetization.md#the-store). The routes exist also while payments are off. "Barred" means that a [suspended or banned](anti-cheat.md#sanctions) player may use it too.

| Request | Barred | Success |
| --- | --- | --- |
| `GET /api/billing/store` | Yes | 200 `{"open", "products", "has", "sales"}` |
| `POST /api/billing/checkouts` with `product` and `provider` | No | 201 `{"url"}`, the payment page. 409 `already_owned`, `payment_pending` or `already_covered`, 404 `not_for_sale`, 503 `payments_off`, 502 `unavailable` |
| `POST /api/billing/checkouts/{id}/cancel` | Yes | 200, the same as the store. 404 `not_found` also for a subscription of somebody else, 503 `payments_off`, 502 `unavailable` if the provider did not confirm it |
| `POST /api/billing/webhooks/{provider}` | | 204. For providers, without a session and with a signature |

- `products` come from the catalogue in its order: title, price, period, what they give, who sells them, and `obstacle` if this player cannot buy one now. `has` is what the player may use now, whoever gave it. `sales` are the player's checkouts, subscriptions and purchases. Attempts to pay that came to nothing are left out after 7 days. `duplicate` marks a sale of [what the player had already](monetization.md#paying-twice).
- A price has `minor`, `currency` and `places`. The client must not take the places from the browser, which gives some currencies other ones.
- `state` of a right is `now`, `later` or `over`, so that the client needs no clock.
- The store reads only our own records. Only starting and cancelling ask the provider.

### Agents API

JSON over REST, in `httpapi/agents.go`, for the page `/agents`. The rules are in [mcp-server.md](mcp-server.md#grants). The routes exist also while agent access is off. Every success but the last two answers 200 with the same overview, and doing something again changes nothing.

| Request | Does |
| --- | --- |
| `GET /api/agents` | Nothing |
| `PUT /api/agents/matches/{id}` with `client_id`, `scopes` and `days` (1, 7 or null) | Allows an agent in a match, or changes what it may do. A pause stays |
| `POST /api/agents/{grant}/pause` | Pauses it |
| `POST /api/agents/{grant}/resume` | Ends the pause |
| `DELETE /api/agents/{grant}` | Revokes it for good |
| `POST /api/agents/requests/{id}/confirm` | Runs what an agent asked for and only the player can allow. The overview then has `result`, the name of what the match answered |
| `POST /api/agents/requests/{id}/decline` | Refuses it |
| `GET /api/agents/matches/{id}/calls` with `agent`, `only` (`orders` or `refused`) and `before`, all optional | Nothing. Answers what the agents did there, see below |
| `GET /api/agents/matches/{id}/requests` | Nothing. Answers only `waiting`, how many requests wait in the match |

- **The overview** has `address` (null while agent access is off), `client` (the name of the agent that all players can use), `access` (the player has `mcp_access`), `max_agents` and `matches`. A match has `id`, `name`, `status`, `tutorial`, `open` (the player still plays in it), `agents`, `history`, the newest first, and `requests`, the oldest first. It lists the matches in which the player can allow an agent, and those in which one was allowed.
- An agent has `id`, `client_id`, `scopes`, `state` (`active`, `paused` or `over`), `granted_at` and `ends_at`. An entry of the history has `action` (`granted`, `changed`, `paused`, `resumed` or `revoked`), `client_id`, `scopes`, `ends_at` and `at`. The newest 200 entries of a player are sent.
- A request has `id`, `client_id`, `created_at`, `expires_at`, `confirmed` (the player has confirmed it, and the match has not answered) and `shown`: `kind` (`propose`, `counter`, `accept` or `conference`), `nation`, `terms` as messages `TreatyTerm`, and `conference` as a message `PeaceConference`, both in the JSON form of Protobuf. See [ceding land](mcp-server.md#ceding-land).
- **The calls** have `calls`, the newest 50, `next`, which is `before` for the page after it or null, and `budgets`. A call has `id`, `client_id`, `tool`, `outcome`, `arguments`, `calls` (how many the entry counts), `first_at` and `last_at`. A budget has `budget` (`reads`, `actions` or `chat`), `left`, `most` and `full_in_seconds`. `budgets` is null if this server does not run the match. A match of others looks like one in which no agent ever was. What it means is in [mcp-server.md](mcp-server.md#call-log).
- **Errors:** 400 `bad_request`, `invalid_client`, `invalid_scopes` or `invalid_end`, 403 `agent_access_required`, 404 `not_found` (no such match or grant, one of somebody else, or the match is over for the player), 409 `too_many_agents`, `request_answered` or `match_not_running`, 429 `too_many_changes` or, for the calls, `rate_limited` with `Retry-After`, 503 `agents_off`. Pausing and revoking need no access and have no limit.

### Selecting and ordering units

Phaser owns the map and reports what was clicked. The React bar in `web/src/features/units` holds the selection and sends the orders through `MatchStore`; the two talk over the event bridge. Only the player's own units can be selected, and a unit that leaves the view leaves the selection.

| Action | Mouse and keyboard | Touch and buttons |
| --- | --- | --- |
| Select | Click a unit; Shift adds | Tap a unit |
| Box select | Shift and drag; Shift adds to the selection | "Select area", then drag |
| Store and recall a group | Ctrl or Cmd with 1 to 9, then 1 to 9 | |
| Next army | N | "Next army" |
| Move | Right click the goal, or M | "Move", tap the goal, then tap it again or "Go" |
| Attack | Right click an enemy, or T | "Attack", the same way |
| Attack-move, patrol, guard, embark, disembark | F, P, G, E, L | Their buttons, the same way. A patrol takes several hexes before "Go" |
| Stop | X | "Stop" |
| Stance: hold, defensive, aggressive | H, J, K | Their buttons |
| Disband | B, then confirm | "Disband", then confirm |
| Ask about a hex of others | Click it, or I for the middle of the screen | Tap it, or "Look" |
| Leave an order, then clear | Escape | "Clear" |
| Zoom | The wheel, or + and - while the map has the focus | Pinch |
| Move the map by one hex | Shift with an arrow key, while the map has the focus | |
| Click the middle of the map | Space while the map has the focus; Shift adds to the selection | |
| Move the map by a tenth of the world | The arrow keys while the small map has the focus | Drag on the small map |

The camera keeps its controls: dragging, the arrow keys and WASD, the wheel and pinching. That is why a box needs Shift or its button, and why stop is X and not S, which pans. Each button shows its key.

- **Only what applies** to the selection is offered: `orders.ts` decides that from the view and the catalogue, only to keep the bar short. The server has the last word.
- **Without a pointer:** every order that needs a place also has a list of what is near, such as towns, enemies or ships, and the middle of the screen. Enter gives the order.
- **What the bar says:** of one unit all that its owner knows, and of several a summary by type. Of foreign units only the type and the quarters of strength, and who owns or occupies the hex.
- **War:** a right click attacks only who is at war with the player, and is a move otherwise. The order to attack a unit of a nation at peace, and "Declare war" beside a hex of that nation, open a dialog with the cause, the cost or the end of the truce. Nothing else declares war. An attack that asked for it is sent once the war is in the view. If a pact requires a [notice](gameplay.md#pacts-and-alliances), the dialog says so beforehand, with the time until the war, and the attack does not follow. Peace and the rest are in the [diplomacy panel](#panels-over-the-map).

**Path preview:** while a goal is pointed at, the client plans the way itself in `web/src/game/path.ts`, a copy of the pathfinder of the server, over the hexes of its own view and with the costs from the catalogue. So it shows nothing that the player does not know. It does so for at most 12 starting places. Both pathfinders are tested on `web/src/game/pathCases.json`; `go test ./internal/sim/military -run PathCases -update-paths` writes that file. Once ordered, the map draws the route that the server reports.

### Sieges, alerts and supply on the map

`web/src/features/military` shows what happens to the armies of the player, in a column beside the map.

- **Sieges, occupations and blockades** that the view has are listed there, at the town on the map (`SiegeLayer`) and in the page of the province. A siege has its progress and whether it rises, stands still or fades. The time left comes from the progress and pace in the view, at the pace of now, and that of an occupation from its transfer tick. The view does not say that a siege fades: the client sees it from progress that falls. A blockade has no time, and on the map it gives way to a siege or an occupation of the same town.
- **Alerts** come from comparing each view with the one before (`alerts.ts`), so they tell nothing beyond the view, and nothing about the time without a connection except what the next view shows. There is one for units under attack, for units that have fallen, starved or gone down with a ship, each told apart, for units lost without a known reason, for a town besieged, fallen, taken or free again, for a port that is blockaded, for cargo that was captured, for a province that changes hands, for a war declared on the player, for a call to arms, for a peace conference that opens, changes or ends, and for what others do with a [proposal or treaty](#panels-over-the-map). A chat message to the player alone makes one too, but not one from before the page was open, and further ones of the same nation join it. More of the same within 3 hexes, or in the same province, joins an alert. At most 5 are kept: skirmishes and messages go first, then the oldest. They end after 2 minutes, those of a fight 30 seconds after the last hit, or when dismissed. Each is read out politely once. A click takes the map there. They are not saved, and there is no e-mail or browser notification (P7-07). Two views with 10 minutes of the match or more between them are not compared, because the [report](#the-time-away) tells what happened.
- **Hits:** a unit that lost strength was hit, unless it starves and no enemy is next to it. The loss of a unit that the player disbanded is no alert.
- **Supply:** a switch colours where land units and ships draw supply, as the view says it. The client does not work out the rule. What the nation has not explored stays blank, although it may be within reach. The two differ in lightness and pattern.
- **One overlay at a time:** turning this one on turns off that of governance, and the other way round (`useMapOverlay`).

### Panels over the map

`web/src/features/panel` has the frame that the economy, the market, diplomacy and knowledge share. One panel is open at a time. It takes the focus and the input of the map, Escape closes it, and the button that opened it gets the focus back.

**A panel begins below the match bar** at every width, so that its buttons stay in reach. The height of the bar is measured (`measureBar.ts`) and never assumed, because it depends on names, counts, the screen and the size of the text. A long name takes more lines and is never cut. The bar takes at most 40% of the height of the screen, and scrolls if it needs more. The map fills the whole screen behind both.

**The page of a province** in the economy panel has the queue for units below that for buildings: what a unit costs, how many people and how long it takes, its strength and upkeep, and which technology a locked one needs. Orders in the queue can be moved and cancelled, and say why they wait. These numbers are in the view, because technologies change them for each nation.

Its capital section offers to [move the capital](gameplay.md#moving-the-capital) there, with the cost and time of the catalogue, or shows how far the move is and cancels it. An order shows as sent until the view has what it did, as in all panels, see [client store](#client-store).

**The market panel** in `web/src/features/market` shows offers, prices, cargo, raids and partners from the store and sends `PostOffer`, `CancelOffer`, `SetTariff` and `SetEmbargo`. It explains the rules but decides nothing.

- **Amounts** that a player types are read as whole thousandths, never as floats. A comma or a fourth decimal is refused.
- **Price of an offer of another nation:** the panel shows the limit, the tariff, and the limit with the tariff worked in, by the formula of `sim/trade`. It sorts by the last. "Buy" and "Sell" fill the form with the price that is just enough.
- **Changing an offer** has no command of its own. The panel cancels the offer and posts the new one once the server has accepted that, also if the panel has closed meanwhile. If part of the offer was traded after the player opened it, the panel asks them to check the quantity first, or that part would be offered again.
- **Tariffs and embargoes:** the Partners page has one entry for every other nation, with both tariffs and who has closed trade. The view shows the tariff that counts, not whether it was set, so the page does not say. Closing trade asks first. Until `embargo_change_tick` the button is off and counts down in minutes. The limits of a tariff, the usual one and the 12 hours of an embargo are not sent by the server: `RULES` in `offers.ts` repeats them, only to explain.
- **Price chart:** drawn as SVG without a library. An hour without trades is a gap. A table beside it has the same numbers.

**The diplomacy panel** in `web/src/features/diplomacy` has the pages Nations, Proposals, Write a treaty, Calls, Congress, Standings and Messages. It explains the rules from the catalogue and the view but decides nothing, and puts the refusals of the server into words.

- **Nations:** each with relation and reputation, as a word and a number, war, truce, notice or pact, and what is open. The page of one nation adds the causes with their points, calls, proposals, treaties and the figures of an embassy. Breaking a treaty asks first and says the cost.
- **Vassals:** the list marks vassals, overlords and annexed nations. The page of the own overlord or vassal shows since when, the tribute, the time until an annexation is possible, and the buttons to release or to break away. Becoming a vassal and giving up the own nation ask first in plain words, both before a signature and before a proposal is sent, and the safe answer has the focus. The alerts tell of a new vassal or overlord, how a vassalage ended as far as the view shows it, and of every annexation. A player who was annexed sees how the [match ended](#game-socket) instead.
- **Nations that have lost** are marked in the list and get no buttons. Those that are minor nations now are among these, with a note. An alert tells of each, and another one when goods of the player were sold to avert a bankruptcy. "Resign" is in the match bar and asks first, with the focus on the safe answer.
- **War and peace conferences:** the page of a nation at war shows the points of both sides and what they mean. It opens a conference, lists all demands, and has the form for the player's own, with the cost of each province and what is left. The cost of a demand that was made comes from the view, that of others from the catalogue. The form offers the provinces that the player knows as that nation's. A conference on the player's nation stands above the list of nations. It says what accepting, refusing and doing nothing would each mean, and asks before it answers.
- **Congress:** the dates, what is in force, the vote with two buttons, the proposals with a form, the last result and the votes of each nation. It says what each kind of resolution does, what silence would mean for this player, and that a claim tells everybody who holds the province. The alerts tell when a vote begins, how it ended and when an embargo on the player is over.
- **Standings:** the bands of the [scores](#scores) as words, by nation, with their age and what each category is made of. It says that nobody sees more, not even of the own nation. Below them are the places of the [seasons](gameplay.md#seasons), the newest first, if there are any.
- **Write a treaty:** the terms stand in the columns "You give", "You get" and "Both of you". Below them it says in words what the proposal means and what is set aside at once. An answer to a proposal starts with the terms of that one, seen from the player's side. The draft stays when the panel closes.
- **Proposals:** what one gives and gets, the time left, and a question before the signature.
- **Messages:** the [chat](#chat) with everyone or with one nation. Texts are shown as text by React, without links or markup. Nothing says whether anybody has read them or is there.
- **What became of a proposal** is not in the view: it is only gone. So the client concludes it, for the alerts, from what changed at the same moment: a treaty with its number, goods or money that came, a technology or peace. If nothing tells, the alert says only that the proposal is closed. What the player did makes no alert. How a peace conference ended is concluded in the same way, from the wars that are over and from the time at which another can be opened.

**The standing orders panel** in `web/src/features/orders` has the pages Rules, Write a rule and Reserves. All its words are in `words.ts`.

- **Sentences:** each rule is one plain sentence made from its parameters. The builder shows the same sentence while the player fills in its parts, with gaps for what is missing.
- **Preview:** the client never works out what a rule would do. It asks the server when a page opens, after a pause of 0.6 s in typing, after a change of the rules, and by a button. Once the rules have run again, it says that the preview is old. It always says that the server cannot know what others do in between.
- **Risks** stand at each rule that has them, as in the [rules of the game](gameplay.md#offline-play-standing-orders). Rules that accept pacts and others that join calls get a warning together.
- **Order:** buttons move a rule up and down, and the focus stays on the button. Nothing needs dragging.
- **Until it shows:** the answer to a command comes before the view with its effect. What the player did with a rule or a reserve stays "Sent…" until the view has reached the tick at which the command ran. Only then does the builder go back to the list. Meanwhile the list says that a new rule was sent, and never shows the examples for a nation without rules.
- **Lost provinces:** the rule stays in the list and in the form, where the province is marked as gone.
- **Limits:** the most workers, units, buildings and percent of a rule are not sent by the server. `LIMITS` in `rules.ts` has them to explain what is wrong at the field. The server alone decides.

**The knowledge panel** in `web/src/features/technology` has the pages Technologies and Spies, whose parts for spies are in `web/src/features/espionage`. It sends the orders for research and spies.

- **Tree:** one list for each branch, with every technology after its prerequisites. Each entry names what it needs and what it leads to, so the order does not have to be seen.
- **Year:** the view has no year. The client works it out from the tick, the length of the match and the calendar in the catalogue, only to say what cannot be had yet. The server decides.
- **Price:** the view has the price with the discount. So the full price is shown only without one, because it cannot be worked out exactly from a price that was rounded down. What is left to pay is shown for technologies in the queue, for which the server sends it.
- **Stolen work:** shown from the reports of the spies, which keep the latest 20.
- **Missions:** the form offers provinces of others with their owner as last seen, and technologies whose year has come and whose prerequisites the nation knows. The server may still refuse.

**The history panel** in `web/src/features/history` has the pages Decisions and Past events. Its button says how many events wait.

- **Texts** come from the catalogue as they are written, with the sources and what each choice does. The view has only the keys, ticks and the answer.
- **Deciding** is a form of radio buttons. None is chosen at first, the default is marked in words, and the time that is left is shown.
- **An alert** beside the map says that an event waits, and for the browser it counts as a proposal.

**The guide of the tutorial** in `web/src/features/tutorial` lies beside the panels, or below them on a narrow screen, where the panels end above it. It shows only in a [tutorial](gameplay.md#tutorial).

- **What is done** is worked out in `steps.ts` from the view, and kept in the storage of the browser for one match. The first step that is not done is the current one.
- **What is next** within a step is the first control that is not yet as it should be: a closed panel, another page, an empty field. The controls have a `data-guide` attribute, and the next one also gets `data-guide-target`, around which the style sheet puts a frame. A new control that the guide speaks of needs such a name, which is a key and no text, such as `panel market`.
- **For the keyboard and screen readers:** a button opens the panel and puts the focus on the control. The focus moves only when the player asks, or clicks a button that goes away. Two status regions say the step and the next thing to do, and nothing when only numbers change. Nothing moves by itself.
- **All its words** are in `words.ts`.

**Governance** is a page of the economy panel, in `web/src/features/governance`. It shows the load and capacity that the view has, the load of each province by its parts, unrest with the hours to a rebellion, and what another province would add.

- **Estimate:** the player chooses a province of others whose town they know, from a list or by clicking the map. `rules.ts` works out its load from the view and the catalogue only, in whole numbers and rounded down as the server does. It cannot know the people there, so it starts with what every province starts with, and the player can change that. It takes the distance in a straight line, as for a province that is not connected, and counts no governor's seat. A nation without its capital measures from the first of its provinces in the order of their keys, which may be the new one.
- **Same numbers:** `rules.ts` and the rules are tested on `governanceCases.json`: what the server told before a province was ceded, and after. `go test ./internal/sim/state -run GovernanceCases -update-governance` writes that file.
- **Overlay:** a switch colours the player's own provinces by load or by unrest in three steps, and the province chosen for adding. The steps differ in lightness and in pattern. It stays until switched off, also with the panel closed. React sends the hexes over the event bridge when they change, and `OverlayLayer` draws them as one layer between the tiles and the borders, so it costs nothing in other frames, is the same at every zoom and shows across the seam.
- **Choosing on the map** closes the panel. The next left click chooses, and the unit panel gives no order for it.

### Game data to display

`GET /api/catalogue` gives a signed-in player the names, costs, build times, upkeep, recipes and technologies from `content`, so that no number is written into the client. It is the same for everybody, says nothing about any match, and takes 96 KB, a third of it the texts of the historical events. The client shows it and decides nothing with it.

The server writes the answer once, when it starts, and keeps it compressed too (`static.go`). A browser may keep it but asks each time whether it still holds (`ETag`, `no-cache`), and usually gets an empty 304.

- It holds `goods` (their names, and as `reference_price` what the rules [value a unit at](gameplay.md#market)), `buildings`, `units` (their names, class, upkeep, what they eat and use, and the technologies they need), `provinces` (those on land, with their culture), `nations` (their culture), the numbers of `governance`, `artisan_cost`, `master_cost` and `movement`: the terrain costs of land units and of ships, which unit types are ships, how many units one order takes and how many waypoints a patrol has. `war` has the points that a declaration of war changes, with and without a cause and for broken treaties. `diplomacy` has the limits of treaties and relations, what refusing or joining a call changes, and the longest chat message. `congress` has the years from one [Congress](gameplay.md#congress) to the next and of the vote, the fewest nations and votes, and what a recognised claim and a condemnation change. `carries` says how many land units each type of ship takes aboard, for those that take any.
- `techs` has every technology with its name, branch, year, prerequisites, effects and points. What a nation knows of them is only in its view.
- `events` has every historical event with its name, text, sources, effects and choices, and where the game differs from history. All players can read all of them, as in the public repository. It leaves out the conditions, and says nothing about what has happened in a match.
- `calendar` has the first year and the ticks of a year for each length of a match, so that the client can show which year it is.
- Amounts are whole thousandths. In a list of costs, money has an empty `good`.

### Encyclopedia

What its pages say, and why they say nothing about a match, is in [world and history](world-and-history.md#encyclopedia). The code is in `web/src/features/encyclopedia`.

**`GET /api/encyclopedia`** has what only its pages show: the texts about goods, nations and technologies, the topics, the sources, the differences from history, rulers, lands, head starts and leanings of the nations, the regions of the deposits, the years of the events and the goods that recruiting costs. It is served like the catalogue, takes 205 KB, or 57 KB compressed, and is asked for only when a page opens. So the catalogue, which every match loads, does not grow.

**Addresses:** `/encyclopedia` is the index with the search, and `/encyclopedia/<good|nation|technology|event|topic>/<key>` a page. The search runs in the client over names, texts, rulers and provinces. It ignores capitals, accents and apostrophes, and lists matches in the name first.

**Every name opens its page** through one mechanism, so that a new panel needs no code for it:

1. `useCatalogue` and `useNations`, the only two places that ask the server for names, put an invisible mark around each name of a good, nation, technology or event. The records of the encyclopedia do it for the names of topics. The mark is made of Unicode tag characters and holds the kind and the key. It goes through sentences, lists and small letters unharmed.
2. The client's own JSX runtime (`jsx/`, set as `jsxImportSource`) turns each marked name in the text of an element into a link. Attributes, buttons, choices of a list, SVG and text for screen readers only cannot hold a link, so there it takes the mark off.
3. Beside a button or a list with a name stands `AboutNames`, a small link "About" to the page. In a list it is that of the chosen entry.

A text with names that goes anywhere else, such as to the map or a notification, must go through `plain` first.

**Over a match** a page opens in a dialog and not at its address, because leaving the address of the match would close its socket and its map. The match goes on behind it, and the panel and what is typed there stay. Links in the dialog have their addresses, so a new tab works. Escape or "Close" ends it, and the focus goes back to the name.

**The check** in `testNames.ts` runs in every web test and looks at the document after each change. It fails a test that shows a mark without its link, a link where none may be, or a button or chosen entry with a name and no link near it. It sees only what a test renders. `names.test.tsx` checks that nobody else asks the server for names, and `names.spec.ts` opens a page of each kind in a running match.

**Without a link:** names drawn on the map, names within the texts of the content, chat, titles of charts, notifications and emails. Buildings, units and provinces have no pages.

An error is `{"error": "<code>"}`:

| Status | Codes |
| --- | --- |
| 400 | `bad_request`, `invalid_name`, `invalid_duration`, `invalid_seats`, `invalid_bots`, `unknown_nation` |
| 401 | `not_signed_in` |
| 403 | `foreign_origin`, `premium_required`, `not_host` |
| 404 | `not_found`: no such match, or the player may not know about it. A private match without its code gives the same answer. So does asking for a ticket without controlling a seat. |
| 409 | `match_closed` (it started too long ago, is starting, is over or was cancelled), `match_full` (no free seat, or no bot to take over from), `left_match` (this player has left it), `inspected_match` (this moderator has [opened the case](anti-cheat.md#the-seat-check) of somebody in it), `eliminated`, `too_many_matches`, `nation_taken`, `too_few_players`, `match_not_running` (a ticket is only for a running match), `no_results` (the match is not over, or it ended before there were results) |
| 413 | `too_large` |
| 429 | `rate_limited`: only for a ticket and for the [log of agents](#agents-api), see [rate limits](#rate-limits). The header `Retry-After` says in whole seconds, at least 1, when to ask again |
| 503 | `too_few_nations`: the game data has fewer nations than the match has seats |

### Moderation API

In `httpapi/moderation.go`. The rules are in [anti-cheat](anti-cheat.md#moderation). A body has at most 16 KiB where it has a text.

| Request | Body | Success |
| --- | --- | --- |
| `POST /api/matches/{id}/reports` | `seat_no`, `player` (the name that the reporter saw), `reason`, `details` | 204 |
| `GET /api/account/sanctions` | None | 200 `{"sanctions": [...]}`, the newest first: `id`, `kind`, `reason`, `starts_at`, `ends_at`, `lifted_at`, `in_force` and `appeal` (`open`, `granted`, `rejected` or null) |
| `POST /api/account/sanctions/{id}/appeal` | `{"text": "..."}` | 204 |

The rest is for moderators. Everybody else who is signed in gets 404 for all of `/api/admin/`.

| Request | Body | Success |
| --- | --- | --- |
| `GET /api/admin/cases` | None | 200, up to 100 accounts with open reports, new signals or open appeals. Appeals come first, then reports, then the highest weight of signals |
| `POST /api/admin/accounts/find` | `{"name": "..."}` | 200 `{"account": "<id>"}`. A `POST`, so that the name is in no log of addresses |
| `GET /api/admin/cases/{account}` | None | 200, the case with up to 100 each of reports, signals and audit events, and all sanctions |
| `GET /api/admin/cases/{account}/matches/{id}` | None | 200, the evidence from a match that a report or signal names, with the last 200 chat messages |
| `POST /api/admin/cases/{account}/sanctions` | `kind`, `reason`, `days` or null | 204 |
| `POST /api/admin/cases/{account}/sanctions/{id}/lift` | None | 204 |
| `POST /api/admin/cases/{account}/reports/{id}/decision` | `{"actioned": true}` | 204 |
| `POST /api/admin/cases/{account}/signals/review` | `{"signals": ["<id>"]}`, up to 100 | 204 |
| `POST /api/admin/cases/{account}/appeals/{id}/decision` | `{"granted": true}` | 204 |

| Status | Codes, beside those of the lobby |
| --- | --- |
| 404 | `not_found`: also for everything that this moderator may not see |
| 409 | `already_reported`, `seat_changed`, `not_in_force`, `already_appealed`, `own_report`, `own_sanction`, `already_decided` |
| 422 | `invalid_reason`, `invalid_text`, `invalid_sanction` |
| 429 | `too_many_reports` |

`web/src/features/admin` has the pages of moderators at `/admin` and `/admin/cases/{account}`, the form for a report and the decisions that a player sees. These pages load again only when somebody asks, because every look is in the audit trail.

### Results of a match

Everybody with a seat in a match gets its [results](gameplay.md#results) once it is `finished`. What they may contain is in [anti-cheat](anti-cheat.md#what-the-results-show).

- **The match:** `id`, `name`, `duration_days`, `ended_by`, `end_tick` (the tick in which it ended) and `winner`, a `seat_no` or null.
- **`ranking`**, the best first: `rank` (null for a player whom a [sanction](anti-cheat.md#sanctions) took out of the ranking; they come last), `seat_no`, `player`, `you`, `controller`, `bot_level`, `nation`, `economy`, `diplomacy`, `military`, `total`, `elimination` and `eliminated_tick`. A bot and a deleted account have no `player`, as in the details.
- **`events`**, the oldest first: `tick`, `kind` (`annexation`, `embargo`, `claim` or `condemnation`), `seat_no` (was annexed, or brought the resolution), `other_seat` and `province`, which is null except for a claim. How nations lost is only in the ranking.
- **`days`**, the oldest first: `tick` and `totals`, with `seat_no` and `total` of each nation that was in the game.

`web/src/features/results` shows them at `/results/{id}`, from the screen at the end of a match and from the list of finished matches. The results are written a moment after `GameOver`, so the page asks again every second, 30 times at most, and then offers to try again.

## Language and text

Every text of the client is in `web/src/i18n/en`, one file for each area, and is used by its key: `t("market.buy")`. There is only English yet.

**To add a text:** put it into the file of its area and use its key. A key says what the text is for and stays when the words change. `make lint` fails for a key that does not exist and for a value that is missing or has the wrong name, because TypeScript reads the names from the message.

- A message is a **whole sentence**, never a part of one. Values stand in it as `{name}`, plurals as `{count, plural, one {# unit} other {# units}}`, and choices as `{side, select, buy {Buy it.} other {Sell it.}}`. This is the part of the ICU format that translators know. A branch must not be a single word in braces.
- A sentence with a link or a strong word in it is one message as well, shown by `Rich`.
- Numbers, money, shares, dates and lists go through the `format…` functions, which use `Intl` in the language of the client. A year and other numbers without a separator are passed as text.
- Plurals follow `Intl.PluralRules`, so the message of another language may have other branches than English.
- Texts on the map, in notifications, in the title of the page and in labels are no exception. Errors for developers are: they stay in the source, in English.

**Strings that are no texts** stay in the source: names of headers, addresses, keys of storage, names of events, selectors and errors for developers. They never go into `en/`, because a translation would break them, and nothing may depend on what a text says. The check of the source knows most places where such a string stands, such as `headers.get(…)`, `fetch(…)` or `new Error(…)`, from the list `CODE` in `web/src/i18n/check/literals.ts`. It accepts any string there and fails for a `t(…)` there. If it takes another such string for a text, add the string to `ALLOWED` in `literals.test.ts` with its reason, or the place to `CODE` if more strings will stand there.

**Code never knows a thing by its text.** Two texts that are equal in English may be two words in another language, and two that differ may be one. So state, comparisons, keys of React, `data-` attributes and the style sheet use a fixed key, and the text is taken only when it is shown. The panels and their pages have theirs in `web/src/features/panel/panels.ts`. The check of the source fails for a `t(…)` that is compared, looked up or put into a `data-` attribute, and `testLanguages.ts` has languages for tests in which the words are equal in other places than in English. A function that makes a list of sentences returns a key that no translation changes with each of them, as a `Line` or as the key of the text, and the list uses it as the key of React. `testKeys.ts` fails every component test in which a text is such a key.

**To add a language:** copy `en/` to a directory for it, translate the messages, and add a line to `LANGUAGES` in `languages.ts` with its own name, its direction and how to load it. No component changes. TypeScript names every message that is missing. The client takes the stored language, or else the first one of the browser that it has, sets `lang` and `dir` on the page before it draws anything, and offers the choice on the account page as soon as there are two. A change loads the page again.

**Right to left** is prepared and not done: `dir` is set, and the style sheet names sides of text by direction (`text-align: start`, `margin-inline-start`). The places of panels over the map are still left and right.

**What the server sends** is not in these files. For refusals it sends a code, and the client has the message. Names and texts of goods, nations, technologies, events and topics are game data, with their sources, and appear as they are in `content/`. To translate them, `content/` would get a directory for each language with the same keys, and the catalogue and the encyclopedia would be served by language, with English for what is missing. Such a translation of historical text needs the same review as the original. The store shows titles and prices from the catalogue of the operator. Emails have their texts in the server.

**How it is checked.** None of these checks alone would prove that no text is left out:

| Check | Where | What it sees | What it cannot see |
| --- | --- | --- | --- |
| Source | `web/src/i18n/check`, in `make test-web` | Every string in the source that looks like a text or stands where a text belongs, and every text that is given directly to code, such as the name of a header, or compared, such as `page === t(…)`. Exceptions are listed in `literals.test.ts` with their reason | A single small word used as a value and shown elsewhere, and a text that reaches code through a variable |
| Screens in tests | `testTexts.ts`, in every component test | Every text and label on the screen after each change that is in the source but did not come from a message | Screens that no test shows |
| Keys in tests | `testKeys.ts`, in every component test | Every key of React that is a text or has one of several words in it, however it came there, and every warning of React about keys | Lists that no test shows, and a single word that is small or only a part of the key |
| Pseudo-language | `everywhere.spec.ts`, in `make test-e2e` | On all pages, panels and dialogs, 320 and 1280 pixels wide, every text whose letters have no accents and which is not game data | States that the tour does not open, and text on the canvas |

The **pseudo-language** `en-XA` is made from English: `⟦Ţŕáđé ··⟧` for "Trade", with accents, brackets and about 40% more length. The development build offers it on the account page, and the files for players do not contain it. A text with plain letters is not translated, one without its brackets is cut off, and brackets in the middle of a sentence that are not around a value show that the sentence is put together from parts. The unit tests of the calls to the API run in English and in the pseudo-language, so a header or an address that is translated fails there too.

## Accessibility

The goal is WCAG 2.1 AA. The automated checks find about half of what can be wrong, and nobody has tried the game with a real screen reader yet.

- **On all screens:** `everywhere.spec.ts` opens every page, panel and dialog, full of data, and runs axe in light and dark. It also checks that nothing is cut off or beside the screen at 320 pixels, which is a page of 1280 pixels at 400%, and with a root font of 200%.
- **Keyboard:** `keyboard.spec.ts` plays with the keyboard alone: it goes through every page and panel with Tab, and creates, plays and leaves a match. Every stop shows an outline. Dialogs keep the focus and Escape closes them. The first link of a page skips to its content.
- **Text** has its size in rem, and the names on the map follow the root font too.
- **Changes** are read out only from status regions, never with every tick.
- **Settings of the system:** marks of fights stand still with `prefers-reduced-motion`, soft greys go with `prefers-contrast`, and focus and pressed buttons stay visible in forced colours.

### The map without a mouse

The canvas is one stop of the Tab key, with a name and a description of its keys. While it has the focus by keyboard, a ring marks the middle of the screen: that is where the keyboard points. The keys are in [the table of controls](#selecting-and-ordering-units).

A screen reader cannot read a canvas, so whatever can be done on the map can also be done in the panels: "Next army" goes through the armies, "Look" says what is in the middle, orders take their place from a list of what is near, provinces are chosen from lists, and alerts move the map to their place.

**Only with a mouse or finger:** drawing a box around units, for which groups of units on Ctrl and a digit stand in. The way of an order is shown for the middle of the screen while the keyboard moves the map, as it is under a mouse.

### Nations without colour

The 16 colours in `heraldry.colours` are as near to those of heraldry as they can be while any two stay apart for everybody. `nationColours.test.ts` simulates protanopia, deuteranopia and tritanopia with the matrices of Machado, Oliveira and Fernandes (2009) and measures the distance in Oklab, where black and white are 100 apart. It fails below 9.

| Least distance between two seats | Full sight | Protanopia | Deuteranopia | Tritanopia |
| --- | --- | --- | --- | --- |
| First colours | 9.8 | 2.4 | 1.6 | 3.6 |
| Now | 10.4 | 9.3 | 9.2 | 9.3 |

16 colours cannot be told apart in grey, so **colour is never the only sign**: each seat has a letter, from A to P. It stands on every figure of a unit, beside every town, on the land of each nation when the towns are too small, on the small map, and beside the name of the nation in lists (`SeatLetter`). Where letters would cover each other, the earlier seat keeps its own. The dots that replace figures and the lines of frontiers have no letter of their own, but the towns and the land beside them do. Nations without a seat share one colour and have no letter. "Look" names the owner of any place.

The rule for whatever is added later, [cosmetics](monetization.md) included: it must not change the colour or the letter of a seat, nor cover them.

## Network protocol

- Client to server: `Hello`, `Command`, `SetViewport`, `Ping`, `SendChat`, `MuteNation`, `PreviewOrders`.
- Server to client: `Welcome`, `ViewSnapshot`, `ViewDelta`, `CommandResult`, `Notice`, `Pong`, `ChatHistory`, `ChatMessage`, `ChatResult`, `OrdersPreview`, `AwayReport`. Those of the [chat](#chat) are no part of the simulation. `OrdersPreview` answers a `PreviewOrders`, see [standing orders](#standing-orders), and `AwayReport` comes by itself, see [the time away](#the-time-away).
- `SetViewport` only reduces what is sent. It can never widen vision.
- Each delta builds on the last view sent. The socket keeps messages in order, so views need no acknowledgement.
- Each delta has a sequence number. After a gap or reconnect the server sends a fresh `ViewSnapshot`. It also does so when a delta would be larger, or when the client is so far behind that the server no longer knows what it has.
- Each connection has its own last view and its own numbers, which start at 1. They are not part of the match state, so they are not hashed or saved.
- A message is sent after every tick, five times a second. If nothing changed for the player, it is an empty delta. A slower pace could not show the result of a command within 600 ms. Ticks that a late match catches up in one go are shown together.
- `CommandResult` goes only to the connection that sent the command, and says at which tick it ran. It comes before the view of that tick. The tick is 0 if the command was refused before it could run, or if it is a repeat of one that had already run.
- `RATE_LIMITED` means that the command was not taken. The client may send it again with the same ID, after a pause.
- **What happened** is in a delta only, and not in a snapshot: `strikes` and `lost_units`. Neither is part of the state, so they are not hashed or saved. A match that recovers works its ticks out again, and with them what happened. Its clients start with a snapshot, as after any new connection, and miss what happened before it.
- `SetViewport` is checked, but does not reduce anything yet.

### Orders to units

Every order names units by their IDs in the view. `MoveUnits` adds a hex, whether to attack on the way, and a formation. `StopUnits` adds nothing, `AttackUnit` the ID of a foreign unit, `PatrolUnits` 1 to 8 waypoints, `GuardUnits` an own unit or a hex, and `SetStance` a stance. All take 1 to 400 IDs, which fits well within the 4 KiB of a command; repeated IDs count once. The nation comes from the seat. A unit that is missing, out of sight or foreign gives `INVALID_TARGET` for the whole order, and an order that changes nothing for that reason changes nothing at all. A target of `AttackUnit` that is missing, out of sight or the player's own gives `INVALID_TARGET` too. Orders to move, stop, attack, patrol and guard leave [routed](gameplay.md#rout-and-rally) units out, and give `NOT_ABLE` if they name no others. The view says of a player's own unit that it is routed, in `Unit.routed` and `UnitMove.routed`. See [Movement](gameplay.md#movement) and [Orders and stances](gameplay.md#orders-and-stances) for the rules.

A view says where a unit is, as a whole hex. A unit on the way also has its `step`: the next hex, and the ticks when it left and when it arrives. A player's own unit also has its `route`, the hexes still to enter. Both are sent when they change, not every tick: a delta replaces the step of a unit that moved or got a new order, and drops the first hex of a route by itself.

A player's own unit also has its `order`, with the kind and the goal, waypoints or target, and its `stance`. They are sent when they change, and never for a foreign unit.

In the state, a unit goes after another by the number that vision gave it for this nation (`world.Contact`), never by the server's ID. That number ends when the unit goes out of sight, so an order cannot find it again by mistake. `sim/military` gets what a nation knows, whom it sees and who is hostile to it as functions (`military.Sight`), and decides by nothing else.

A player's own unit also has its `full_strength`, what it had when it was new, and `lacks_goods` while it goes without something besides food, such as gunpowder. `supply_reach` is a part of the view: the hexes on which the nation's land units and its ships draw supply, as stretches. It is worked out when the economy of the nation, the owners of provinces or what it has explored has changed, and sent whole when it differs.

### A nation's own economy

A view has an `Economy` part with only the nation's own data. Amounts are `int64` thousandths.

- **Finances:** money, debt, credit limit, average income and the stage of solvency.
- **Stock and flows:** what is in stock, and what came and went in the last minute, for each good and reason. The ledger adds these up and the match saves them. A reason that the client does not know is shown as "Other".
- **Each own province:** how its goods reach the capital or why they do not, buildings with their output and what limits them, people, hunger, labour, training, free slots, the queue, what can be built, the survey, the move of the capital to it, and the deposits that the nation knows with their hexes.
- **Transport:** the land and sea capacity, and how much of each the last economy tick used. The [connections](gameplay.md#transport) are worked out again only when an owner, road, port, blockade or capital changes.
- **Reasons:** the server says why something is blocked, as an enum. The client only puts it into words.

A deposit that the nation has not found is missing from what can be built and from the known deposits, as if it did not exist. A province that is lost disappears from the part.

A delta names only the goods, flows and provinces that changed and those that are gone. The economy and the ledger count their changes, so a tick without one costs a single comparison. The part has 1.5 to 8 KB in the first snapshot of a nation. A quiet delta has at most 10 bytes in all, and the delta of a minute about 70 bytes for a small nation.

### The world market

A view has a `Market` part, made by `sim/vision` from a report of `sim/trade`. [Market](gameplay.md#market) says what is in it.

- `PostOffer`, `CancelOffer`, `SetTariff` and `SetEmbargo` take the nation from the seat. Another nation is given by its key, and one that is not in the match gives `INVALID_TARGET`. So does any offer that is not the player's own open one.
- `PostOffer` takes whole units, in thousandths like all amounts. `SetTariff` without a percentage goes back to the default. An embargo that is already as asked is accepted and changes nothing.
- The escrow accounts of offers have numbers below 2^31, and those of treaties from there on.
- A saved match loads only if every offer and shipment is covered exactly by its account, and no such account belongs to nothing.
- A delta names what changed. Offers that are gone are listed by ID. Cargo without an amount and prices without a quantity are gone.
- Treaties have their say through two hooks of `sim/trade`: `Agreement` limits tariffs, and `Closed` says that something binds a nation to close its trade with a partner. The treaties count a revision of their own, which the view adds to that of the market.
- A war closes trade through `Closed` too.
- **Raids:** `sim/military` says who has command of the water around a hex, `sim/trade` where each shipment is, and `sim/state` brings the two together once a second, in the slot of combat. `Market.Capture` moves the goods through the ledger from the account of the shipment to the stock of the raider. The part has the latest raids of the nation by number, and a delta names the new ones and those that are no longer kept.

### Blockades

`sim/military` keeps who holds which harbour and for how long, and works it out once a second after the round of combat and the sieges. `sim/state` tells `sim/economy` which ports are closed, which works out the connections again only if one changed. See [Blockade](gameplay.md#blockade) for the rules. Without a war it costs nothing.

A view has the blockades of the nation's own ports, and those that it lays, in `blockades`. A delta replaces the whole part when anything in it changed, with an empty one when the last is over.

### Standing orders

`SetReserve`, `PutRule`, `MoveRule` and `RemoveRule` take the nation from the seat. A rule is named by its number in the nation's own list, and its kind is a `oneof`. A good, building or unit that does not exist, a kind of term that is unknown or named twice, and a number beyond the limits, such as those of the market for an offer, is `MALFORMED`, a full list `NOT_ABLE`, and a rule or province that is missing or foreign, a nation that is not in the match, and oneself `INVALID_TARGET`.

`sim/orders` holds the book of reserves and rules. A kind of rule implements one interface: it checks its parameters, says in which ticks it runs, and answers that there is nothing to do, why it cannot act, or one action with everything that it costs. It reaches the match only through `orders.World`, which `sim/state` fills in with the same functions that commands use. The engine compares the cost with the stock above the reserves before it acts. `sim/economy` asks for the reserves again when it pays for what a rule ordered. A rule that trades has the number of its open offer in the book, and the engine takes that offer back in the first run after the rule was changed or turned off.

Rules about units keep nothing between runs. `sim/military` answers what they ask in `standing.go`, and plans the way back in `fallback.go` with the search of routed units and within the planning budget of the nation. A rule to fall back is looked at in every round of combat and ends at once if no unit was hit.

Rules that answer proposals and calls to arms keep nothing between runs either. `sim/state` tells them which kinds of terms a proposal has and whether it asks the nation for anything. It counts every term that it does not know as asking, so that no new kind of term is accepted by an old rule. The engine remembers within a run which proposals and calls a rule has decided about. After each answer it reads anew what is open, and it forgets who was a neighbour, an ally or hostile.

A view has the nation's own reserves and rules in `standing_orders`. A delta replaces the whole part when anything in it changed.

**Preview.** `PreviewOrders` asks what the rules would do now, with a rule of the player on top of the list (new or in place of another one, at a place of the player's choice) and with other reserves. It is a message and not a command: it is not logged, not replayed and not saved, and the match does not change. `OrdersPreview` answers with the outcome, the effects and the cost of each rule. `state.Match.PreviewOrders` and `standing_preview.go` do it:

- **On a copy, with the real engine.** The goroutine of the match only encodes the state and what the one nation remembers of the map. That takes about 1 to 3.5 ms in a full match. Another goroutine decodes it, gives the draft to the same functions as the commands, and runs all rules of that nation once with `orders.Book.RunNow`. That takes 20 to 35 ms. Nothing is ever tried on the real state and undone.
- **What it says** is noted where the rules act on the match, so it is what they did on the copy and not a description that could differ. The tests compare the whole state after a preview with that after the next run, for each kind of rule and for random lists with reserves.
- **The way back of the answer:** the numbers of the draft and refusals are those of the command `PutRule`. A preview that fails is logged and answered with `FAILED`, and never harms the match. That of a player who has left is dropped.
- **The client** sends no place, because a new rule has no number until it is saved. It goes to the end of the list and is moved from there.

### Embassies

`sim/diplomacy` takes the figures of all embassies at the governance tick, after the treaties of that tick have ended, rounds them and keeps only the rounded ones, until the embassy ends. A view has them in `embassies`, one entry for each host, and a delta names the entries that changed and the hosts whose entry is gone.

### Pacts, notices and calls

`sim/diplomacy` keeps the pacts as terms of treaties, who broke one in the last 12 hours, the notices of war and the open calls. `sim/state` ties them to wars: a system in the diplomacy slot of every tick starts the wars whose notice is over, and then takes silence for a refusal. Both lists are in the order of nation IDs, and whatever ends a pact or changes a war drops the notices and calls that have lost their ground. The allies of all nations are worked out once, when a treaty changes, and kept as a bit for each nation.

A view has the pacts, notices and calls of its nation in `obligations`, and a delta replaces the whole part when anything in it changed. `AnswerCall` names the caller and the enemy.

### Vassals

A vassalage and an annexation are terms of treaties in `sim/diplomacy`. It works out who is whose vassal together with the allies, and passes the tribute through the ledger at the governance tick, from the taxes that `sim/economy` counted in the hour. `sim/state` carries out an annexation in the command that accepts it. An error there stops the match, so nothing is ever half done. `diplomacy.Annals` keeps each annexed nation with its heir, the tick, and the tick from which it was a vassal.

A view has the vassals and the annexed nations in `vassalages`. They are public, so all views share one message, and a delta replaces it. `ReleaseVassal` names the vassal, and a vassal breaks away with `BreakTreaty`.

The points of the wars of a nation, and the peace conferences on it and on its enemies, are in `peace_talks`, which a delta replaces in the same way. `OpenConference` and `SetDemands` name the nation that the conference is on, and `SetDemands` replaces all demands of the sender. `AnswerConference` accepts with the revision of the conference that the player saw.

**Shared vision:** `sim/vision` counts for each nation and hex how many of its own units, provinces and towns see the hex, its eyes. A second count says who shows the hex to the nation: its own eyes, those of each ally, and each spy, each counted once. The hex is visible while that is not 0. Only a hex that an ally begins or ceases to see changes the second count, so a step within a crowd costs the allies nothing. A new alliance adds all hexes that the other sees once, and the end of one takes them away. IDs, memory and deltas follow from the visible hexes and know nothing of allies. The alliances come from the treaties, so a snapshot has nothing more to save. With 16 nations in two allied teams that fight in one place, with 3,200 units, the tick takes 3.4 ms at p50 and 13.7 ms at p99, 0.1 and 0.6 ms more than without shared vision. Measured once over 5,000 ticks on an Apple M1 Pro.

Units ask often who holds a province as far as their nation knows. `sim/vision` keeps the answer until the nation sees another hex of the province, or the province changes hands. The count of answers that changed also says when the reach of supply of a nation with allies must be worked out again.

### Congress

`diplomacy.Congress` holds the proposals, the vote, the last result, what is in force, and how many resolutions each nation has brought and won, which the score reads with `Wins`. The dates are not saved, because they follow from the calendar. `sim/state` checks who may take part, counts the vote after the eliminations, and carries out what was adopted before the commands of the next tick. The market asks for an embargo in the same function that knows wars and treaties, and a peace conference asks for a recognised claim when it works out a cost.

A view has all of it in `congress`, and a delta replaces it. `ProposeResolution` has a kind and names a nation, or for a claim a province; the server works out who holds that. It takes the place of the last proposal, and `WithdrawResolution` takes it back. `CastVote` names the session that the player saw, so a vote that comes too late cannot count for the next one.

### Scores

`sim/victory` turns measures into [scores](gameplay.md#score). `Rules.Score` is a pure function: it takes plain integers for each nation and returns the points of each category, the best nation first. It adds exact fractions and rounds once, so no value is too large for it. The provinces of the start come from `content/nations` and not from the state, so older snapshots have them too. `sim/state` measures the nations in `scores.go`. `State.Scores` can be called at the end of any tick and changes nothing. That a minor nation joined comes from `diplomacy.Courts`, which has kept its heir since there are minor nations, so older snapshots count it too.

In the victory slot of each governance tick, after the eliminations and the Congress, the state gives the scores to `victory.Board`. That keeps only the bands: those that players see now, and those of the six hours since. A view has the visible ones in `scoreboard`, which all nations share, and a delta replaces it. In a match without an end the board also keeps the order of the nations when a [season](gameplay.md#seasons) ended, the newest 12 and at most one that waits. Its `Seasons` leaves out the one that waits, and `sim/vision` has no other way to it. Bots and MCP agents get the same view. What it tells is in [anti-cheat.md](anti-cheat.md#what-the-scores-show).

### Relations and treaties

A view has `relations`, with one entry for every nation in the match: its reputation with the causes, and its relation with the nation that gets the view, with the causes. The entry of that nation itself has only the reputation. A delta names the entries that changed.

`treaties` has the treaties in force and the open proposals of the nation, by the other nation and the number between the two. Each has its terms as the messages of the commands say them, with the nation that gets the view as the sender, so that a `CounterTreaty` can send them back. It says what is done, when the rest is due and when a proposal lapses. Instalments are in `contracts`. A delta replaces the whole part when anything in it changed. What the server knows besides, such as that the other side could not pay, is [never in it](anti-cheat.md#what-relations-and-treaties-show).

### Loans and subsidies

`sim/diplomacy` keeps for each such term of a signed treaty how much is paid, whether it is late and whether all is due, and pays what is due at the governance tick, before the treaties that are done end. It asks the economy for the treasury less the debt, and moves goods and money through the ledger for the reason `Agreement`. A view has the contracts of its nation in `contracts`, named by the other nation, the treaty number and the term, and a delta names those that changed and those that are gone.

### A nation's own technology

A view has a `Technology` part with only the nation's own data, made by `sim/vision` like the economy: what the nation knows, its research queue, and the present price and discount of each technology that it does not know. A queue entry has its progress, what the rest costs, and the reason why it waits. A delta names the technologies that were learned and the prices that changed, and replaces the queue if it changed.

`QueueResearch`, `MoveResearch` and `CancelResearch` name a technology by its key. All technologies are public, so an unknown key is `MALFORMED`. One that the nation knows or has in its queue is `NOT_ABLE`, and one to move or cancel that is not in the queue `INVALID_TARGET`.

### A nation's own spies

A view has an `Espionage` part with only the nation's own data: its spies with skill, mission and chances, what each mission takes, and the latest reports. A delta has the spies and reports that are new or changed, and the numbers of those that are gone. The store of the client in `web/src/net` keeps this part.

`RecruitSpy`, `SendSpy`, `RecallSpy` and `DismissSpy` name a spy by its number within the nation. `SendSpy` names the province to scout or sabotage, or the nation and technology to steal from. The server takes the owner of the province from what the player knows, never from the world.

`sim/espionage` runs in the diplomacy slot of each economy tick, after the treaties and before research. In every tick it takes the same amount from its random stream, whether or not a mission ends, and derives a separate stream from it for each draw, named by nation, spy and purpose. A stolen part of a technology goes through `sim/tech`, like research. Scouted provinces go to `sim/vision` as places that a nation sees, and a sabotaged building rests in `sim/economy`.

### Technology and the other systems

`sim/tech` holds what every nation knows. One function there teaches a nation something, whatever the route, and it refuses a technology before its year. When a nation learns something, `sim/effects` works out all its effects once. `sim/economy` and `sim/military` get them and keep a copy of their rules for each nation, so a tick costs no more than before. They import `sim/effects` and not `sim/tech`. The administrative capacity is one of the numbers that they change. [Governance](gameplay.md#governance-the-brake-on-fast-expansion) is in `sim/economy`, which finds the distances to the capital again only when the connections change. A province changes owner through one function, `State.Cede`, which ends what the old owner ordered there.

### Game socket

The socket is `GET /ws/matches/{id}`. Each message is one binary Protobuf message, without compression.

1. The client asks for a ticket over the REST API. The ticket is random, works once and lasts 30 seconds. The database holds only its hash, the session and the match.
2. It opens the socket with two subprotocols: `imperyalismo.v1`, which the server chooses, and `ticket.<ticket>`. A page can set no other header for a WebSocket, and an address ends up in access logs. The ticket never goes in the address, and our log has no headers. A proxy in front must not log `Sec-WebSocket-Protocol`.
3. The server checks `Origin`, the ticket, the session, the account, the seat and how often the seat opens sockets before the upgrade. The player and the seat come from the ticket and are never in a message.
4. The client sends `Hello` within 5 seconds. The server answers `Welcome` and a `ViewSnapshot`, then a view after every tick.

The server refuses a handshake with a status that a page cannot read: 401 `invalid_ticket` (whatever is wrong with it), 403 `foreign_origin`, 429 `rate_limited`, 500 `internal`, or 503 `match_not_here` or `shutting_down`. The client then asks for another ticket, which names the reason if it is a lasting one. It waits longer after each attempt.

| Limit | Value |
| --- | --- |
| Message from a client | 4 KiB |
| Rest of a message that has begun | 5 seconds |
| Commands of a socket without a result | 32; more get `RATE_LIMITED` |
| Views that wait to be sent | 5, which is one second |
| Views missed in a row before the client is dropped | 50, which is 10 seconds |
| Other messages that wait to be sent | 444: an answer to all that the limits let through at once, and what 15 others can say in that time |
| Sending one message | 15 seconds |
| Ping of the WebSocket protocol, which browsers answer by themselves | Every 15 seconds, answered within 10 |
| Agreeing to the end | 2 seconds |

`Ping` in our protocol is optional. It measures the delay and gives the current tick.

**Slow clients:** the match puts messages into an outbox and never waits. A client that is five views behind gets no more until it has taken those. The next one is a snapshot. The match builds nothing for it in the meantime.

**Commands** of a socket go to the match one after the other, so they run in the order in which they were sent, even if storing one takes long. Views and pongs go on meanwhile.

**One socket for each seat:** the newest wins, and the older one closes. So a reconnect works at once, even if the server has not noticed yet that the old connection is dead.

**Losing the right to play:** the server asks the database every 5 seconds whether the session and the account are still good. So a socket closes at most 5 seconds after signing out, a ban or a deletion. A seat that [passes on](#match-lifecycle-and-persistence) is noticed when the seats are read again, at once after leaving and otherwise every 5 seconds, and from then on no view and no chat is sent and no command taken. While the database is down nobody can know, but then the match stops when its lease runs out.

| Close code | Meaning | What the client does |
| --- | --- | --- |
| 1001 | The server stops | Reconnect |
| 1009 | Message too big | A bug, do not repeat |
| 1011 | Internal error | Reconnect, waiting longer each time |
| 4000 | Malformed message, or one at the wrong time | A bug, do not repeat |
| 4001 | Unsupported protocol version, after a `Notice` | Reload the page |
| 4002 | No `Hello` in time | Reconnect |
| 4003 | The session or the account has ended | Sign in |
| 4004 | Somebody else has the seat now, a bot or another player | Leave the match |
| 4005 | Replaced by a newer socket | Wait until the player asks for it |
| 4006 | Too slow | Reconnect, waiting longer each time |
| 4007 | The match has stopped here: it ended, failed, was paused or moved to another server | Ask for a ticket, which says whether it still runs |
| 4008 | No answer to a ping | Reconnect |
| 4009 | Too many messages | A bug or a flood. Reconnect, waiting longer each time |
| 4010 | The game is over for the player, after a `GameOver` | Show how it ended |

**Game over:** when the player has lost or the match has ended, the server sends the results of commands that it still owes, then `GameOver` with the route, the tick, the winner if there is one and whether the time was up, and closes with 4010. No view follows. A ticket is refused with 409 `eliminated` for a player who has lost, and `match_over` for others once the match is finished. A socket that opens before the database knows of the loss gets `Welcome` and `GameOver`.

A client that takes nothing gets no code either, and sees 1006.

**Several servers:** any of them issues tickets, because they share the database. The socket must reach the one that runs the match. Servers do not pass sockets on to each other and do not know each other's address. A proxy can route by the match ID in the address, which is why it is there. Any other server answers `match_not_here` and uses the ticket up, so the client tries again with a new one. One server is enough for launch.

**Cost:** making the views for 16 connections holds up the match for 0.7 ms at p50 and 2.2 ms at p99 if one unit in five moves in every tick, and for 1.2 and 2.5 ms if all 3,200 do. Turning them into bytes and sending them happens beside it. Measured by `BenchmarkSixteenSockets` in `gateway` on an Apple M1 Pro. A view then has about 0.9 or 4 KB, and 0.1 KB if one unit in fifty moves.

### Chat

Players write to everyone in the match, or to one nation. The chat is outside the simulation: it touches neither the state nor the command log nor a snapshot, and `sim` does not know it. It works only in a running match, and survives a restart because every message is in the database.

- **Way of a message:** `gateway` takes a `SendChat` from the socket, `internal/chat` cleans the text, `store` saves it, and it goes to the sockets of the match that may read it. The sender is always the seat of the session. A sender sees the message once it is saved, and then gets a `ChatResult` with the number that the client gave.
- **Order:** the match has one lock for its chat, held from saving a message until all have it. So all readers get the messages in the order in which they were saved, and nobody misses one while the history is read. A save that has begun goes on when its sender leaves, because the database may keep the message anyway and the others must get it.
- **Text:** 1 to 500 characters after trimming, in valid UTF-8. Line breaks and tabs become spaces. These characters are removed, because they could hide a part of a text or make it look like another: control characters, all format characters (those that change the direction of writing or have no width, and tags), variation selectors, fillers, the empty Braille pattern and private ones. So an emoji that is joined from several falls apart. If nothing is left, or too much, the answer is `INVALID_TEXT`.
- **History:** after the connection the client gets a `ChatHistory` with the newest 100 messages that it may read and the nations that it has muted. If the database fails, the server tries again every 5 seconds. Older ones cannot be read yet.
- **Mute:** `MuteNation` hides what a nation writes from one player in this match, old messages too, until the player undoes it. The server keeps it and does not send those messages at all. A new `ChatHistory` follows. Wars, proposals and other events still show.
- **Who may read a private message:** the two accounts that had the seats when it was sent, as long as they have them. Whoever takes over a seat gets only what was for everyone.
- **A muted player:** a [sanction](anti-cheat.md#sanctions) of the kind `chat_mute` makes the server refuse what the player writes, with `FORBIDDEN`. Nobody else is told.
- **Bots** can be written to and never answer. A nation that has lost can not: that gives `INVALID_NATION`.
- **Lost connections:** the client never sends a message again by itself, because the server may have it. The history shows whether it does.
- **Agents** of a player read the same history with [a tool](mcp-server.md#reading-the-chat), in fields that are marked as text by other people.
- **Secrets:** the text is never in a log, an error or a metric.

### The time away

What a report tells, and how it is ordered, is in [gameplay.md](gameplay.md#while-you-were-away).

- **Journal:** `sim/vision` keeps one for each player nation, in its memory. That is saved with snapshots, so recovery and replay bring it back as it was. It compares the parts of the views after each tick. A part that did not change is the same object, so most ticks cost next to nothing. Entries have kinds, keys and numbers, and no text.
- **Merging:** more of the same about the same thing within an hour joins an entry, which keeps up to 4 times apart. So the part after a visit can be told. A nation has at most 300 entries, none older than 7 days. If there are too many, the oldest of the least important goes. A full journal takes at most about 23 KB in a snapshot, 375 KB for 16 nations, before it is compressed.
- **Last visit:** `gateway` reads `last_seen_tick` of the seat when a socket opens, asks the match for the report, sends it after the first view, and only then writes the tick of now. It writes it again every minute and when the socket closes, also when the server stops. A crash loses at most a minute. If the database fails, it tries again every 5 seconds and writes nothing until the report was made, so nothing is lost. The match uses the same number to know when a [caretaker](#the-caretaker) comes.
- **After a late join** `joined_tick` of the seat says from when on the journal belongs to the player. It is 20 seconds after the tick in the database, which can be behind, and stands for the last visit as well. `Entry.From` leaves out all from before, and an entry in which something before and after was merged, so the number in it cannot tell of the time before. Such a thing can therefore be missing from the first report. What still goes on is told from the takeover on.
- **Report:** `match.Summarize` makes it from the journal and the two ticks, and depends on nothing else. The match only waits for a copy of the journal. It keeps the last report of each seat while it runs, and gives it again, marked `again`, to another connection of the same visit.
- **Screen:** `web/src/features/report` has all the words. The dialog opens by itself unless the report is marked `again`, and later from the match bar. A click on a line looks at the place or opens the panel. If nothing happened, there is one line in the bar and no dialog. It is no modal dialog: alerts show beside it.

### Alerts by email

What alerts there are is in [gameplay.md](gameplay.md#alerts), and what they must not show in [anti-cheat.md](anti-cheat.md#what-an-alert-shows).

- **Way of an alert:** every 10 seconds `internal/notify` asks the database for the seats of the matches here whose players want emails, and each of these matches for `News` of the seat: how many entries of each kind have begun in its [journal](#the-time-away) after a tick. The match only waits for a copy of the journal, and only for players who want emails and are away. The simulation knows nothing of it.
- **No queue:** what waits is in the journal, and `alert_marks` has the tick up to which a player has been told. So a crash or a restart loses nothing, and only the minute of grouping begins anew. A journal has at most 300 entries.
- **Before sending** one transaction checks the choices, the quiet hours, the limits, the address and the status of the account as they are then, and writes down the email and the marks. So two servers never send the same. With several servers the limits hold for all of them, but matches on different servers can come in different emails.
- **At most once:** an email that fails is not sent again. The report in the game tells it anyway. After a failure of the mail server nothing is sent for 5 minutes, and what happens meanwhile waits. An address that it refuses holds up nobody else.
- **Mail server:** `SMTP_ADDR`, see the [runbook](../runbooks/alerts.md). Without it the log only says that there would have been an email. The connection must be encrypted, unless the server is on the same computer. An email is plain text and has only our own words, numbers and links, so nothing written by a player gets into it. The address is that of the login, and never comes from a client. Neither it nor the text is ever in a log.
- **In the browser** the client does it alone: `web/src/features/account/browserAlerts.ts` compares views like [the alerts beside the map](#sieges-alerts-and-supply-on-the-map). When a notification is due it asks the server for the choices and for how long the quiet hours last. Without an answer it shows none.

| Request | Answer |
| --- | --- |
| `GET /api/account/alerts` | The choices: `email` and `browser` with the kinds, `quiet` with `from` and `until` or null, `time_zone`, and for the client `quiet_seconds` and `sends_email` |
| `PUT /api/account/alerts` | 204. Replaces the choices. 422 `invalid_settings` if a kind, a time or the time zone is not known |
| `POST /api/alerts/stop` | 204, or 404 `not_found`. Turns off the emails of the player whose `token` it gets. It needs no session |

The link in an email leads to `/alerts/stop#<token>`. What is behind the `#` reaches no server and no log. The token is random, belongs to one player and is good for nothing else, so no key has to be kept in the configuration.

#### Client store

`MatchStore` in `web/src/net` is the only client code that talks to the socket. It uses neither React nor Phaser, and both subscribe to it.

- **State:** the connection (`connecting`, `live`, `reconnecting`, or `ended` with a reason), the view, whether that view is stale, and the commands that are [pending](#pending-commands). A connection is live once its first view has arrived. Parts of the view that a delta does not touch stay the same objects, down to each row of hexes, so only what changed is drawn again. The economy is such a part, and its panel draws again only when it changes. The market is another, for the market panel.
- **Never guess:** a gap in the numbers, a delta that does not fit the view, or a message it cannot read ends the connection. The next one starts with a snapshot, and until then the last view stays, marked as stale.
- **Waiting:** 0.5 s, doubled after each failure up to 30 s, less a random part of up to half. A view resets it. After 1011, 4006 or a gap the waits keep growing until a connection has lasted 30 s. After 4009 it waits 30 to 60 s, and after 429 at least as long as `Retry-After` says. When the browser reports that the network is back, only those two minimums are kept.
- **Silence:** after 5 s without a message it sends a `Ping`. After 15 s, also while connecting, it gives the connection up.
- **Lasting ends:** the ticket answers `not_signed_in`, `not_found`, `match_not_running`, `match_paused`, `match_suspended`, `eliminated`, `match_over` and `foreign_origin`, and the close codes 1009, 4000, 4001, 4003, 4004, 4005 and 4010. When the game is over for the player, the store forgets the view, the chat and the report, and the page shows only how it ended. If the socket has not said that, the page asks the lobby API. After 4005 the player can ask to play here again.
- **Commands:** at most 32 are sent without a result and at most 128 are pending. Those without a result go again, in order and with the same IDs, after a new connection. A rate limited one goes again after 1, 2, 4, 8 and 16 s, and the ones not yet sent wait for it. When the connection ends for good, or the store is closed, pending commands settle as unanswered: they may or may not have run.

##### Pending commands

The server answers a command before it sends the view with its effect, and the answer may overtake views that are on their way. So a command that was accepted stays in the `pending` of the store until the view has reached the tick of the answer, or the next view if the answer has none. Until then the panels show it as sent, and what it changes takes no other order. This is only display: nothing says what the result will be. All panels read it with `useOrders` in `web/src/features/economy`. A form that would fall back to the old state waits for the view with `sendAndSee`.

No command stays pending for good. These end it, whichever comes first:

- a refusal, at once
- a view of that tick or a later one, also if it came before the answer
- the first view of a new connection, whatever its tick is, because it is newer than every answer before it
- the end of the connection for good, or closing the store

### Rate limits

Each limit is a token bucket: it holds a number of tokens and gains one at a steady pace. The buckets of messages and sockets belong to a **seat of a match**, not to a connection, so reconnecting does not fill them, and the [agents](mcp-server.md#limits) of the player share them (`gateway.Limits`). The numbers are constants in `gateway/limits.go`.

| Bucket | Holds | Gains one | When it is empty |
| --- | --- | --- | --- |
| Messages of a seat | 100 | every 50 ms (20 a second) | A command gets `RATE_LIMITED`; a `Ping` gets no `Pong`, and a `SetViewport` is dropped |
| Messages beyond that | 200 | every 50 ms | The socket closes with 4009 |
| Chat messages and mutes of a seat | 5 | every 3 seconds | `ChatResult` with `RATE_LIMITED`. They cost a token for messages too |
| Previews of standing orders of a seat | 3 | every second | `OrdersPreview` with `BUSY`. They cost a token for messages too |
| Sockets a seat opens | 10 | every 3 seconds | 429 |
| Sockets of a seat closed for 4000 or 1009 | 5 | every minute | 429: the seat opens no socket until one is forgotten, which is a minute at most |
| Tickets a player asks for | 20 | every 2 seconds | 429 |
| What the agents of a seat read | 20 | every second | The tool says so, [with the time to wait](mcp-server.md#when-a-limit-is-reached). The same numbers hold for what the agents of a player read outside of a match |
| What the agents of a seat order, try and write | 5 | every 3 seconds | The same. It costs a token for messages too, and for the chat or a preview |
| Calls of the agents of a player | 40 | every 250 ms | 429 |
| Pages of the log of agents that a player opens | 20 | every second | 429 |

- Every message after `Hello` costs a token before it is parsed, whatever it is. A ping of the WebSocket protocol costs one too, because it costs an answer; browsers send none.
- **Why these numbers:** a player who clicks fast sends a few messages a second. After a reconnect a client sends up to 32 unanswered commands at once, which is a third of the bucket. A client is cut off only if it sends 300 messages beyond what has come back, for example at 60 a second for about 13 seconds, or all at once. Up to 40 a second it is only limited. A client should send `SetViewport` only a few times a second.
- A preview costs a core for some hundredths of a second. So besides the bucket a seat has only one at a time, over all its connections, and a server works out two at once for all matches (`gateway/preview.go`). Whoever is beyond that gets `BUSY` too, and the client asks again after a second, four times at most. That can tell a player that others ask for previews, but not who, nor in which match.
- A command that already waits for its result on the socket gets no `RATE_LIMITED`, because it was taken. What is malformed closes the socket at once, with a token or without.
- A socket counts as closed for 4000 or 1009 as soon as the server notices the malformed input, whatever then ends the socket first. So a client that hangs up or reads nothing meanwhile gains nothing.
- A socket is costly to open, because a full view is built for it. Ten at once let a client come back through a bad network. A page cannot read why a handshake was refused, so the request for a ticket also answers 429 when the seat could not open a socket now. The handshake checks this only after the ticket and the seat, so an invalid ticket is refused as ever.
- The limit for tickets is checked before anything else about the match. All limits depend only on what that seat or player has sent, so they reveal nothing.
- Only memory holds the buckets. Full ones are forgotten, and a restart forgets all. With several servers each counts for itself; only the one that runs a match knows the buckets of its seats.

[Agents](mcp-server.md#the-endpoint) have 4 calls at once per player, 64 KiB for a call, 10 seconds to send it and 20 seconds for the answer. These are not buckets, and the numbers are constants in `mcpserver/endpoint.go`. An agent leaves 50 of the 100 messages and 2 of the 5 chat messages for the browser. Their answers come in [pages](mcp-server.md#pages).

## Authentication

The Go server is a confidential OIDC client (authorization code with PKCE). The browser holds only a `HttpOnly`, `Secure`, `SameSite=Lax` session cookie and never sees a token.

- A session lasts 30 days. The server stores only a hash of its token and checks the session and the account's status on every request, so a revoked session or a ban works at once. A suspended or banned player still gets a session, which is good only for the [sanctions](anti-cheat.md#sanctions) against them, an appeal and signing out. Everything else answers 401.
- State-changing requests need an `Origin` header that equals `PUBLIC_URL`. Two kinds of address are without it: the webhooks of payment providers and `/mcp`. Neither reads a cookie, and `/mcp` still refuses a foreign `Origin`.
- Agents of players bring an access token of Keycloak instead of a cookie, and only `/mcp` accepts one. See [the endpoint](mcp-server.md#the-endpoint).
- Over plain HTTP, which is only for local development, cookies lack `Secure` because Safari drops them otherwise.
- After a failed login the browser returns to `/?login=<reason>`: `failed`, `cancelled`, `blocked` or `unavailable`.
- A user is identified by `(issuer, subject)`. **Never by email**: Apple can hide it and addresses get reused.
- Buttons for Google, Microsoft and Apple pass `kc_idp_hint`, which skips the Keycloak page. If the provider is not set up there, Keycloak shows its own page instead. A fourth link always opens that page.
- `GET /api/auth/session` says who is signed in. Being signed out is a normal answer, `{"user": null}`. For a suspended or banned player it is `{"user": null, "barred": true}`. A `user` has `moderator`, which only decides what the client shows.
- When a player signs out, the client first closes the page they are on, which cancels its requests and stops it asking again. A request that reaches the server after the session has ended gets 401, and the player should not see that. If signing out fails, the page comes back.
- The local realm also accepts any port on `127.0.0.1`, for the browser tests. No other realm may do that.
- At first login a player picks a display name of 3 to 24 characters: letters `a` to `z`, digits, and single spaces, hyphens or underscores between them. The server decides, with the words in `internal/auth/blocked_names.txt`; the database refuses a name that looks like a taken one.
- Local development uses Keycloak's own users: `alice`, `bob`, `carol`, all with password `password`.

| Provider | Note |
| --- | --- |
| Google | Built into Keycloak. `make identity` sets it up from the environment, see the [runbook](../runbooks/identity.md) |
| Microsoft | The same, with personal and work accounts. Its addresses are not trusted, so the game does not store them |
| Apple | Not covered by a confirmed built-in provider. It needs `form_post` responses, a public HTTPS callback, and a client secret that is a signed token lasting at most 6 months. Task P1-08 evaluates a maintained extension and automates renewal. |

## Performance targets

| Measure | Target |
| --- | --- |
| Tick time, 16 nations and 3,200 units, p99 | Under 20 ms |
| Command to visible result, excluding network, p99 | Under 600 ms |
| Traffic per player, average | Under 5 KB/s |
| Recovery after a crash | Under 60 s |
| Client frame rate on a mid-range laptop | 60 fps |

### Scripts of a frame

At 60 fps a frame lasts 16.7 ms, and the scripts of the map may take half of it, 8 ms. The browser tests do not compare with that number, because the same client took 4.4 to 8.1 ms on the runners of CI and 1.5 ms on an Apple M1 Pro. They measure a fixed piece of work in the same page just before each frame, the yardstick in `tests/e2e/frameCost.ts`, and compare the means of both. So a slow or busy computer does not fail a test, and a map that has become slower fails it on a fast one too.

| Test | Normal | Limit |
| --- | --- | --- |
| 3,000 units that all move, `fog.spec.ts` | 0.9 to 1.65 yardsticks | 1.8, in one of two measurements |
| 200 units that fight, `fight.spec.ts` | 0.4 to 0.75 | 1 |
| Panning, `map.spec.ts` | 0.4 to 0.75 | 1 |

With 3,000 units it is 2 to 2.3 if the map does its work for each unit twice, and 2.3 to 3.1 if it puts them together anew in each frame. Only a computer so busy that it draws two or three frames a second can hide that. A yardstick takes about 1 ms on an Apple M1 Pro, so the limit for 3,000 units is about 2 ms there. If a change makes the map slower for a good reason, measure the 60 fps again on a real computer before you raise a limit.

Building all land in view anew in each frame gives only 0.9 to 1.05 in the last two tests, too near their limit to be found each time. So they also count the vertices that a frame sends to the graphics card, which is the same on every computer:

| Test | Normal | Limit | All land in view built anew in each frame |
| --- | --- | --- | --- |
| 200 units that fight | 22 to 25 kB | 50 kB | 480 kB |
| Panning | 8 kB | 30 kB | 490 kB |

Marks of fights that stay when they are over also show there, with 210 kB. A test that needs frames waits until they are drawn, with `drawFrames`, and not for a time.

## Health and metrics

- `/healthz` says the process is alive. `/readyz` also needs the database.
- Prometheus metrics are served only on `METRICS_ADDR`, which must stay private.
- **Every request** has one line `http request` in the log, and counts in `http_requests_total` by method, route and status. Every line about it has the same `request_id`. A failure of the server is also an error in the log.
- **Status 499** means that the client left before there was an answer: a closed tab, another page. Nobody gets this status, and nothing is wrong here. The log says `the client cancelled the request` as information, not as an error. If a part of the answer was sent, the status is the one that was sent. A proxy in front that gives up looks the same.
- **Only the end of the request by the client counts as that.** A time limit of the server or its database, an error that has another reason, and a request that the server ends because it stops all stay errors, with the status that the client gets, which is 500 or more. So alert on `status=~"5.."`. `telemetry.LogFailure` and `telemetry.Cancelled` decide this for all handlers, and every new one must call one of them before it answers with a failure.
- **A cancelled request leaves nothing half done.** What belongs together is written in one transaction. What has to follow it, such as telling a running match of a new seat, goes on without the client. A payment page that the provider has made is found again at the next try.
- `alert_messages_total` counts emails with alerts that were `sent` or `failed`, and `alert_events_total` the events that were `grouped` into the email of another or `dropped`, because the player came back or opted out, or the proposal was gone. Both have the labels `channel` and `outcome`, and say nothing about whom. The server never hears of notifications in the browser.
- `agent_calls_total`, `agent_requests_refused_total` and `agent_calls_not_logged_total` count what the agents of players do, see the [runbook](../runbooks/agents.md#what-to-watch). The labels are names of tools, outcomes and codes.
- `match_ledger_mismatches_total` counts the matches that this server stopped because their [ledger](#ledger-audit) did not add up. Any increase needs a person. `match_ledger_mismatch_tick` has the ID of the match as `match` and the tick as its value, until the match runs there again or the server restarts. The database has it for longer.
- `matches_suspended` is how many matches in the database no server runs and this one cannot, because of [other rules](#matches-of-other-rules). Every server counts all of them, so take the maximum and not the sum. Anything above 0 for some minutes needs a person, see the [runbook](../runbooks/suspended-match.md).

## Security baseline

Command validation and vision rules are in [anti-cheat.md](anti-cheat.md). In addition: state-changing REST calls check `Origin`; chat and names are rendered as text only; secrets come from the environment; every admin action is written to `audit_events`, see [the audit trail](anti-cheat.md#the-audit-trail).
