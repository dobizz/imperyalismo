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
| `server/internal/sim/events` | Historical events, from the data in `content/events` | Hold the story of any event |
| `server/internal/sim/vision` | Everything a player may see | Be bypassed |
| `server/internal/match` | Ticking, persistence, recovery | Contain game rules |
| `server/internal/gateway` | Sockets and rate limits | Read world state directly |
| `server/internal/store` | All SQL | Contain game rules |
| `server/internal/billing` | Purchases to entitlements | Touch `sim` |
| `web/src/game` | Phaser scenes | Decide rule outcomes |
| `web/src/features` | React screens | Talk to the socket except through `web/src/net` |
| `content/` | Data: nations, goods, units, techs, events | Contain logic |

## Time

The simulation runs at **5 ticks per second** (one tick is 200 ms). The client interpolates between ticks, so movement looks smooth. A match that falls behind runs at most 5 ticks in one go and skips the rest of the lost time. Time spent paused is not caught up.

| Cadence | Ticks | Runs |
| --- | --- | --- |
| Base | 1 | Commands, movement, combat, vision |
| Economy | 300 (1 minute) | Production, transport, consumption, markets, construction |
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
- A state hash is recorded every 300 ticks. It covers everything except commands that still wait for their tick, because when those arrived depends on the clock. A replay therefore gives the same hashes.

## Hex grid

The map has 360 columns and 150 rows and wraps east to west. Hexes have a point at the top, row 0 is the northern edge, and odd rows sit half a hex further east ("odd-r" layout). `sim/world` and the Phaser map must use the same layout.

### Drawing the map

- **Chunks:** tiles and borders are in chunks of 15 by 15 hexes, kept on the graphics card (`SpriteGPULayer`). Only chunks on the screen are drawn, and only changed ones are built again. Phaser's tilemaps are not used, because they process every visible tile in every frame.
- **Far zoom:** when a hex is narrower than 9 pixels, one image of the whole known map replaces the tiles.
- **Wrap:** every object has one position in the world. Near the seam a second camera draws the world again, one map width away.
- **Limits:** the screen never shows a place twice, nor anything beyond the northern and southern edges.
- **Source:** the scene draws what a `MapSource` gives it, and an unknown hex is a terrain of its own. Until the socket exists (P3-08), the source is `web/public/assets/map/world.json`: terrain, provinces and towns from `content/map`, which are public. Deposits, owners and units must never be in that file.

## Match lifecycle and persistence

States: `lobby` → `starting` → `running` ⇄ `paused` → `finished`, or `cancelled` from `lobby`.

1. The gateway checks a command's shape, session and rate limit.
2. The match assigns it a sequence number and an execution tick at least 2 ticks ahead.
3. The command is written to `match_commands`. **It must be stored before it is executed.** If the write is late, the command moves to a later tick, and that tick is stored first too.
4. The kernel executes it and the player receives `accepted` or `rejected`.

The match never waits for the database. One write runs at a time and holds every command that waits to be stored, in order of their sequence. A failed write is repeated until it succeeds or the match stops, because nobody can know whether the database has stored it after all. So a sender gets no answer during an outage, and learns what became of a command by sending the same `client_command_id` again. After a restart, stored commands that had no turn yet run.

A command is at most 4 KiB, and at most 64 of a seat's commands wait at a time; more are refused at once. The state keeps the last 256 results of each seat, so a repeated `client_command_id` returns the first result after a restart too. The log refuses an ID that is older than that.

A snapshot is written every 5 minutes of play and on graceful shutdown. It holds the whole state and the commands that still wait, up to `last_seq`. Its format has a version and a checksum, and the server refuses a version it does not know. Only copying the state holds up the tick loop; compressing and storing happen beside it.

Every second the server looks for matches in `starting` or `running` that nobody runs, so the lobby does not have to tell it about a new one. A starting match is built from its seats, seed and game data, and becomes `running` together with its first snapshot, at tick 0.

Recovery loads the newest snapshot, checks its state hash, and tries the one before it if it is damaged. It then runs the later commands at full speed, up to the last tick that the database knows of, and resumes. A stored command that never had its turn, because it was too late for its tick, moves to a later tick first. Match length is counted in ticks, so downtime pauses a match and does not consume it.

A match that fails for any other reason than the database is left alone until the server restarts, because it would fail again in the same way.

A server refuses a match that was started with another `content_hash` or `ruleset_version`, because it would go on differently. Rules can change between releases, and a replay never crosses versions: to carry a match over, a deploy must drain it, snapshot it, and start the new version from that snapshot. That last step does not exist yet. Each command records the `ruleset_version` that ran it.

The simulation does not know who controls a seat: a seat keeps its nation for the whole match. If a player deletes the account or leaves, the lobby or `DeleteUser` turns the seat into a bot in `match_seats`. The server that runs the match reads the seats again with every renewal of its lease, and `Running.Seats` in `match` tells the gateway and the bots who may send commands for which seat.

One process owns a match through a row in `match_leases`. A lease lasts 15 seconds and is renewed every 5, which also records the tick that the match has reached. Each takeover increases a fencing token, and every command, snapshot and renewal checks it in its own SQL statement, while a lock on the row holds back a takeover. A process that lost its lease therefore cannot write. It stops the match without a snapshot as soon as a write is refused, or when it could not renew the lease in time. A server that shuts down gives its leases back at once; those of a server that died run out.

## Lobby API

JSON over REST, for signed-in players only. The rules are in `lobby` and the endpoints in `httpapi`. Changes need the right `Origin`, and a body of at most 4 KiB without unknown fields.

| Request | Body | Success |
| --- | --- | --- |
| `GET /api/matches` | None | 200 `{"open": [summary], "mine": [summary]}` |
| `POST /api/matches` | `name`, `duration_days`, `max_seats`, `private`, `bots` | 201 details |
| `GET /api/matches/{id}` | None | 200 details |
| `POST /api/matches/{id}/join` | `{}`, or `{"invite_code": "..."}` for a private match | 200 details |
| `POST /api/matches/join` | `{"invite_code": "..."}` | 200 details. For a player who has only the code of a private match |
| `DELETE /api/matches/{id}/seat` | None | 204. The player leaves; if it is the host, the match is cancelled |
| `GET /api/nations` | None | 200 `{"nations": [{"key", "name"}]}` |
| `PUT /api/matches/{id}/nation` | `{"nation": "<key>"}` | 200 details |
| `POST /api/matches/{id}/start` | None | 200 details, with `status` `starting` and a nation in every taken seat |

- `name` has 3 to 60 printable characters. `duration_days` is 7, 14 or 30, or null for an infinite match. `max_seats` is 2 to 16 and counts everyone. `bots` lists one level per bot: `easy`, `medium`, `hard` or `insane`.
- `open` holds the newest 100 public matches that the player can join. `mine` holds the player's active matches.
- A **summary** has `id`, `name`, `host` (a display name or null), `is_host`, `status`, `duration_days`, `max_seats`, `seats_taken`, `bots`, `private` and `created_at`.
- **Details** add `seats`, and `invite_code` for the host of a private match. A seat has `seat_no`, `player` (a display name or null), `you`, `controller` (`human` or `bot`), `bot_level`, `nation` and `picked`.
- The host takes seat 1. Joining twice changes nothing and succeeds.
- Leaving is possible only in the lobby. It frees the seat and a reserved nation.
- Only players in a match can see it once it leaves the lobby, or if it is private. The seed is never sent.
- Reserving again replaces the earlier reservation. Only the host may start, with at least 2 seats taken. Seats that nobody took stay empty.
- Starting pins the match to the current rules and game data. Nations are drawn from the stream `lobby/nations` of the match seed.
- An invite link is `/lobby/{id}#<code>`. Browsers do not send the part after `#`, so the code stays out of access logs. The client keeps it in the tab's session storage during a sign-in, which would lose it.
- `/lobby/{id}` shows a match before it starts and `/match/{id}` its map. There is no push to the lobby: its pages ask again every 3 seconds (one match) or 10 seconds (the list), and not while the tab is hidden.

An error is `{"error": "<code>"}`:

| Status | Codes |
| --- | --- |
| 400 | `bad_request`, `invalid_name`, `invalid_duration`, `invalid_seats`, `invalid_bots`, `unknown_nation` |
| 401 | `not_signed_in` |
| 403 | `foreign_origin`, `premium_required`, `not_host` |
| 404 | `not_found`: no such match, or the player may not know about it. A private match without its code gives the same answer. |
| 409 | `match_closed` (it left the lobby or was cancelled), `match_full`, `too_many_matches`, `nation_taken`, `too_few_players` |
| 413 | `too_large` |
| 503 | `too_few_nations`: the game data has fewer nations than the match has seats |

## Network protocol

- Client to server: `Hello`, `Command`, `SetViewport`, `Ping`.
- Server to client: `Welcome`, `ViewSnapshot`, `ViewDelta`, `CommandResult`, `Notice`, `Pong`.
- `SetViewport` only reduces what is sent. It can never widen vision.
- Each delta builds on the last view sent. The socket keeps messages in order, so views need no acknowledgement.
- Each delta has a sequence number. After a gap or reconnect the server sends a fresh `ViewSnapshot`. It also does so when a delta would be larger, or when the client is so far behind that the server no longer knows what it has.
- Each connection has its own last view and its own numbers, which start at 1. They are not part of the match state, so they are not hashed or saved.
- A message is sent at every step of the cadence. If nothing changed for the player, it is an empty delta.
- A slow client is moved to snapshots, then disconnected. It never slows the tick loop.
- The socket opens with a single-use ticket that lasts 30 seconds, obtained over the authenticated REST API. The server also checks `Origin`.

## Authentication

The Go server is a confidential OIDC client (authorization code with PKCE). The browser holds only a `HttpOnly`, `Secure`, `SameSite=Lax` session cookie and never sees a token.

- A session lasts 30 days. The server stores only a hash of its token and checks the session and the account's status on every request, so a revoked session or a ban works at once.
- State-changing requests need an `Origin` header that equals `PUBLIC_URL`.
- Over plain HTTP, which is only for local development, cookies lack `Secure` because Safari drops them otherwise.
- After a failed login the browser returns to `/?login=<reason>`: `failed`, `cancelled`, `blocked` or `unavailable`.
- A user is identified by `(issuer, subject)`. **Never by email**: Apple can hide it and addresses get reused.
- Buttons for Google, Microsoft and Apple pass `kc_idp_hint`, which skips the Keycloak page. If the provider is not set up there, Keycloak shows its own page instead. A fourth link always opens that page.
- `GET /api/auth/session` says who is signed in. Being signed out is a normal answer, `{"user": null}`.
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

## Health and metrics

- `/healthz` says the process is alive. `/readyz` also needs the database.
- Prometheus metrics are served only on `METRICS_ADDR`, which must stay private.

## Security baseline

Command validation and vision rules are in [anti-cheat.md](anti-cheat.md). In addition: state-changing REST calls check `Origin`; chat and names are rendered as text only; secrets come from the environment; every admin action is written to `audit_events`.
