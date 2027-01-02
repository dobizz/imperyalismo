# Imperyalismo

A free-to-play, real-time multiplayer strategy game in the browser. Up to 16 people and bots lead real nations from the year 1500 and win through trade, diplomacy or war.

[![Imperyalismo trailer](https://img.youtube.com/vi/kGzC1-7GunE/maxresdefault.jpg)](https://www.youtube.com/watch?v=kGzC1-7GunE)

> **Status:** early development. People can sign in, but the game is not built yet; see the [plan](docs/plan/README.md).

## What makes it different

- **Three ways to win:** economy, diplomacy and military count equally.
- **Growth has limits:** every new province needs food, administrators and a garrison.
- **It runs without you:** matches last 7, 14 or 30 days, or have no end. Your standing orders run the nation while you are away.
- **Real history:** nations, resources, technologies and events follow the period.
- **No map hacks:** the server never sends what you cannot see.

## Quick start

You need Go 1.26+, Node 24+, pnpm 10+, Docker with Compose, and [pre-commit](https://pre-commit.com).

```sh
make setup        # install dependencies and git hooks
make up migrate   # start the containers and prepare the database
make dev          # run the server and the web client
```

The first `git commit` or `make lint` takes a few minutes while the hooks are built.

| Service | Address | Login |
| --- | --- | --- |
| Web client | <http://localhost:5173> | A test player, see below |
| Game server | <http://localhost:8080/healthz> | |
| Metrics | <http://localhost:9464/metrics> | |
| Keycloak admin | <http://localhost:8081> | `admin` / `admin` |
| PostgreSQL | `localhost:5432` | `imperyalismo` / `imperyalismo` |
| PostgreSQL for tests | `localhost:5433` | `imperyalismo` / `imperyalismo` |

Keycloak has three test players: `alice`, `bob` and `carol`, all with password `password`. Every button on the login screen leads to Keycloak's own page until you set up a provider. All these passwords are for local use only.

Start the containers with `make up`, not with `docker compose up`, which lacks the files that they need.

To give a player a premium feature locally, run `cd server && go run ./cmd/admin grant USER_ID nation_pick 30` for 30 days.

To check a stored match against the hashes that were recorded while it ran, run `cd server && go run ./cmd/replay MATCH_ID`.

If a server has paused a match because its goods or money did not add up, follow the [runbook for paused matches](docs/runbooks/paused-match.md).

If you change a game rule or anything in `content/`, or pull such a change, your local matches that have started are suspended. They began with other rules, so the server leaves them alone. Its log says so once, with `matches are suspended`, and the game says it when you open one. Matches in the lobby are not affected. To play on, go back to the commit from before. To be rid of them, run `cd server && go run ./cmd/admin suspended` for the list and `go run ./cmd/admin end MATCH_ID` for each. See the [runbook for suspended matches](docs/runbooks/suspended-match.md).

To send alerts by email, follow the [runbook for alerts](docs/runbooks/alerts.md).

To sign in with Google or Microsoft, follow the [identity runbook](docs/runbooks/identity.md).

To let players connect AI agents, follow the [runbook for agent access](docs/runbooks/agents.md). It is off by default. Players find in the [guide](docs/guides/mcp.md), which is also in the game at `/agents/guide`, how to connect an agent and what to watch out for. To try it yourself, see [agents on your own computer](docs/guides/mcp-local.md).

Tests create and drop their databases on a PostgreSQL of their own, which keeps everything in memory and never syncs to disk. Your data is on the other one. `make up` starts both, and the test commands start the one for tests if it is missing. If your `.env` is older and sets `TEST_DATABASE_URL` to port 5432, change it to 5433. A later run removes what a killed run left behind. `make test-leftovers` lists old test databases, also those on the server with your data. See [what a run leaves behind](tests/README.md#what-a-run-leaves-behind).

To change a port or password, copy `.env.example` to `.env`.

### The local login realm

Keycloak reads `deploy/keycloak/realm-imperyalismo.json` only when the realm does not exist yet. Your realm is older than that file if a login or a browser test shows "Invalid parameter: redirect_uri". `make up` also says so when Keycloak was started with another version of the file. To use the version of your worktree:

1. Open the Keycloak admin page, choose the realm `imperyalismo` and delete it under **Realm settings > Action**. This removes only local logins. The test players return with the same IDs.
2. Run `make keycloak`. It replaces the Keycloak container, so logins of other worktrees fail for about 15 seconds. `docker compose restart keycloak` is not enough, because the container keeps the file it was started with.

### Several git worktrees

All worktrees share one set of containers and their data.

- `make up` leaves running containers alone if their configuration in `docker-compose.yaml` and `.env` is the same. If it differs, for example in the version of an image, it replaces them and keeps the data, except that of tests.
- The files in `deploy/` are copied into a container when `make up` starts it. A worktree with another version of them does not replace it.
- `make down` stops the containers for every worktree. `make reset-data` deletes the data of every worktree.
- Worktrees on commits from before this was so still replace the containers, and the next `make up` from a newer one replaces them once more. That also happens the first time you run `make up` after updating. Connections break for about 20 seconds, but data and logins stay. Merge or rebase older branches to end it.

To give a worktree containers and data of its own, create a `.env` there from `.env.example`. Set `COMPOSE_PROJECT_NAME` to a name of your choice, and change the three ports of the containers and the addresses that repeat them. Run `make down` there before you delete the worktree, or `make reset-data` to delete its data too.

## Commands

| Command | Does |
| --- | --- |
| `make help` | Lists every command |
| `make up` / `make down` | Starts or stops the containers, which all worktrees share |
| `make keycloak` | Replaces the Keycloak container, see [the local login realm](#the-local-login-realm) |
| `make compose-check` | Checks that `docker-compose.yaml` means the same in every worktree. Part of `make lint` |
| `make migrate` | Applies all pending database migrations |
| `make migrate-down` | Rolls back the newest migration |
| `make identity` | Sets up Google and Microsoft sign-in in Keycloak, and the login of agents if `MCP_URL` is set |
| `make agents` | Connects a real MCP client to a server and a Keycloak of its own. Needs internet access |
| `make agent-match` | Lets three agents without a model play a match of 70 minutes through `/mcp`, and replays its log |
| `make test` | Runs all unit tests |
| `make lint` | Formats and lints all tracked files |
| `make cover` | Runs all unit tests and fails if coverage is under 90% |
| `make test-e2e` | Runs the browser tests. Needs `make up`. Downloads Chromium the first time |
| `make test-leftovers` | Lists old test databases, directories and containers. With `DROP=yes` it removes those that are left over |
| `make lint-e2e` | Type-checks and lints the browser tests |
| `make image` | Builds the server container image. Its second program, `/migrate`, runs with `docker run --rm -e DATABASE_URL=... --entrypoint /migrate imperyalismo-server:dev up` |
| `make test-image` | Builds the image, starts it and checks it |
| `make image-platforms` | Checks that the image builds for amd64 and arm64 |
| `make generate` | Regenerates code after a change in `proto/` |
| `make check` | Runs everything CI does |
| `make reset-data` | Deletes all local data, of all worktrees, after asking |

CI runs the slow Go tests in parts side by side. The jobs `cover-server-part (state)` and `cover-server-part (other)` measure the coverage, and the job `cover-server` checks the minimum over both together, as `make cover` does.

## Layout

| Path | Contents |
| --- | --- |
| `server/` | Go server. `internal/sim` holds the game rules |
| `web/` | React interface and Phaser map |
| `proto/` | Messages shared by server and client |
| `content/` | Game data: nations, goods, units, technologies, events |
| `deploy/` | Keycloak and PostgreSQL setup |
| `tests/` | End-to-end and load tests, and a real agent client |
| `docs/design/` | How the game and system work |
| `docs/guides/` | The guide for players who connect an agent, and how to try that on your own computer |
| `docs/plan/` | What to build, in order |

## Documentation

- [Gameplay](docs/design/gameplay.md)
- [World and history](docs/design/world-and-history.md)
- [Architecture](docs/design/architecture.md)
- [Database](docs/design/database.md)
- [Anti-cheat](docs/design/anti-cheat.md)
- [Monetization](docs/design/monetization.md)
- [MCP server](docs/design/mcp-server.md)
- [Guide for players: let an AI agent play for you](docs/guides/mcp.md)
- [Development plan](docs/plan/README.md)
- [Guide for coding agents](AGENTS.md)
