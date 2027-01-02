# Guide for coding agents

Imperyalismo is a real-time multiplayer strategy game: Go server, React and Phaser client, PostgreSQL, Keycloak. Tasks are in [docs/plan](docs/plan/README.md) and designs in [docs/design](docs/design).

## Working on a task

1. Read the task, then the design documents it touches. The task index says which.
2. Check that everything under "Depends on" is merged. If not, stop and say so.
3. Do only that task. Report other problems you notice; do not fix them.
4. Write unit tests for every change and keep coverage as high as possible. Cover the "Verify" line with an automated test wherever possible.
5. Run `make check`. Report what you ran and the real result, including failures and skipped steps.
6. Tick the task's box in the same change.

If the design is unclear or wrong, ask. If you change behaviour the design describes, update the document too.

## Commands

| Need | Command |
| --- | --- |
| Install | `make setup` |
| Start PostgreSQL, the one for tests and Keycloak | `make up` |
| Everything CI needs | `make check` |
| Tests with the coverage minimum | `make cover` |
| Tick times of a full match | `make bench` |
| Results of bot matches as JSON, `-h` lists the flags | `make simulate ARGS="-matches 4 -nations 8 -levels medium,hard"` |
| Whole matches of bots, about 10 minutes | `make bot-trial` |
| Win rates by nation and path, and the test of expansion, 3 to 4 hours, or 15 to 30 minutes with `balance-short` | `make balance` |
| Whether each level of bots beats the one below, about 12 minutes | `make bot-levels` |
| What the leanings of the nations change for bots, about 20 minutes | `make bot-leanings` |
| Whether a caretaker keeps its promises in 50 matches, about 35 minutes | `make bot-caretaker` |
| Which abuse signals two matches of bots raise, about 8 minutes | `make bot-signals` |
| Attack a server of its own with a hostile client, about 15 minutes | `make hostile` |
| Three agents without a model play a match of 70 minutes through `/mcp`, and its log is replayed, about 80 seconds | `make agent-match` |
| Connect a real MCP client to `/mcp`, with a Keycloak of its own, about a minute | `make agents` |
| List what killed tests left behind, `DROP=yes` removes it, see [tests](tests/README.md) | `make test-leftovers` |
| After changing the guide for players who connect an agent | `make guide` |
| After changing `proto/` | `make generate` |
| One Go package | `cd server && go test -race ./internal/sim/kernel` |
| One web test | `pnpm --dir web exec vitest run src/app/App.test.tsx` |

`make lint` checks tracked files only, so `git add` new files first. Never run `make reset-data` unless asked: it deletes the developer's data. All worktrees share the containers, so `make down` and `make keycloak` also interrupt other sessions.

## Rules that must never break

### The simulation is deterministic (`server/internal/sim/**`)

- No clock, I/O, goroutines, floats or standard library random numbers. Use ticks, fixed-point integers and the match PRNG.
- Never let map iteration order affect the result. Iterate over sorted IDs.
- Raise `ruleset.Version` with every change after which a match could go on differently. See [when](docs/design/architecture.md#ruleset-version).

### The server keeps secrets

- Only `sim/vision` produces data for players, bots and MCP agents. Never send world state any other way.
- A new state field is hidden until it is deliberately added to a view.
- Errors must not reveal hidden things. A hidden target and a missing target give the same answer.

### The client is untrusted

- Commands carry intentions, never results, balances, positions or times.
- Take the player's identity from the session, never from the message.
- Move goods and money only through the ledger function.

### Money stays out of the game

- `billing` and `sim` never import each other. Payment never changes a match beyond nation choice.

### History is sourced

- Every historical fact in `content/` has a source. Never invent one. Follow the difficult history section in [world-and-history.md](docs/design/world-and-history.md).

### Assets are licensed

- Every asset has an entry in `web/public/assets/LICENSES.md`. Nothing comes from Imperialism II or Red Alert.

## Code conventions

- **Go:** keep packages small, wrap errors with context, use table tests. A test waits with `wait.Until`, `wait.Receive` or `wait.Done` and empties a budget with `wait.UseUp`, never without a limit. A bubble is a `wait.Bubble`, not a `synctest.Test`. SQL lives only in `internal/store`. Never edit a merged migration.
- **TypeScript:** strict mode, no `any`. React owns menus and panels; Phaser owns the map. The client displays rules but never decides them.
- **Text for players** goes in `web/src/i18n/en`, as whole sentences. See [language and text](docs/design/architecture.md#language-and-text).
- **Balance numbers** go in `content/balance`, not in code.
- **Generated code** is never edited by hand.
- **Dependencies:** prefer the standard library. Explain each new one in the pull request.
- **Secrets** never enter the repository. The passwords in `.env.example` and the local Keycloak realm are for local containers only.

## Commits

Use [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/), created with `cz commit`. Write the description in the imperative, in lowercase, without a final period. A hook checks the format.

```text
feat(economy): escrow goods when an offer is posted

Refs: P4-11
```

Use the area as the scope, for example `sim`, `economy`, `vision`, `gateway`, `web`, `content` or `docs`.
