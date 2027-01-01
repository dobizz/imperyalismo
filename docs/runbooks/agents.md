# Agent access

Players with the entitlement `mcp_access` can connect an AI agent of their own to `/mcp`. This page says how to turn that on. What an agent can do is in [mcp-server.md](../design/mcp-server.md), and why it signs in this way is in [decision 0002](../decisions/0002-mcp-protocol-and-login.md).

**State:** Agents can connect, and players can let them into a match on the page `/agents`. They can read a match as their player sees it and play it, within the [limits](../design/mcp-server.md#limits), and the player reads there what they did. So far it was tried with three agents in one match, each on a seat of its own, and not with many matches at once. What players need to know is in the guide, which the game shows at `/agents/guide` with the address of your server, see also [the document](../guides/mcp.md). Its list of clients needs a look before agent access is sold. Try it on a private host first.

In the examples the game is at `https://play.example` and Keycloak at `https://id.example`.

## Turn it on

1. **Prepare the realm.** Set `MCP_URL=https://play.example/mcp` beside the variables of the [identity runbook](identity.md#4-turn-them-on), all of them, and run `make identity`. It prints `agents: on for https://play.example/mcp`. It can run again at any time and keeps what it does not know. Without `MCP_URL` it changes nothing about agents.
2. **Start the game server** with the same `MCP_URL`. `OIDC_ISSUER` must be set too.
3. **Let the proxy pass** `/mcp` and `/.well-known/oauth-protected-resource/mcp` to the game server, and nothing else of `/.well-known`.
4. **Check it:** `curl -i https://play.example/mcp` answers 401, and the header `WWW-Authenticate` names the second address. That one names the login service.

| `MCP_URL` | Meaning |
| --- | --- |
| Not set | Off. Both addresses answer 404 |
| `https://.../mcp` | On. The path must be `/mcp`, with no query. This text is the audience of the tokens, so it must be the same in the realm, letter by letter |
| `http://localhost.../mcp` | Only for a loopback address |

The server does not start with a wrong address, without `OIDC_ISSUER`, or with a public address and a login service on `localhost`.

To turn it off, remove `MCP_URL` and restart the game server. The realm can stay as it is. Players can then still pause and revoke what they have allowed, and labels stay.

## What changes in the realm

- Five scopes, `game:read`, `game:economy`, `game:military`, `game:diplomacy` and `game:chat`. Each puts the address of `/mcp` into the audience of the token and has a text for the consent page.
- The public client `imperyalismo-agent`, for agents on the player's own computer. It has no secret, needs PKCE and asks for consent.
- Every public client needs PKCE.
- Access tokens last 5 minutes, and a refresh token works once.
- **New clients no longer get** `profile`, `email`, `roles`, `web-origins` and `acr` by themselves, or an agent would learn the player's name and address. Clients that exist keep theirs. If you later add one that needs them, add them to it by hand.

Nothing here needs an experimental feature of Keycloak.

## Client ID Metadata Documents

Some agents, such as Claude Code, can name themselves with the address of a document instead of a client that we have registered. Keycloak supports that only as the experimental feature `cimd`. Whether we may use it in production is **for the owner to decide**, see [decision 0002](../decisions/0002-mcp-protocol-and-login.md#still-open).

It is off, and nothing here depends on it. The game server does not look at who the client is, so turning it on later changes only Keycloak: start it with `--features=cimd` and add the policy with the trusted hosts, as `configure` in [run.py](../decisions/0002-prototype/run.py) does.

## On your own computer

Uncomment `MCP_URL` in `.env`. A realm that Keycloak imported before this was added also needs `make identity`. A new one has everything from the file.

Keycloak's own account pages may not work in a new local realm, because the file has to list every scope and leaves out those that only these pages use. The game does not use them. A realm made on the admin page is not affected.

To give a player agent access, take their ID from the export on the **Account** page:

```sh
cd server && go run ./cmd/admin grant USER_ID mcp_access 30
```

The grant is in the [audit trail](moderation.md#read-the-audit-trail). The player must have signed in on the website once. An agent never makes an account.

The [guide for players](../guides/mcp.md#connect-your-agent) has the commands for the clients that we have tried.

`make agents` tries all of this with a real client, see [tests/agents](../../tests/agents/README.md).

`make agent-match` lets three agents without a model play a match of 70 minutes against each other and a bot, and then replays its log, see [the design](../design/mcp-server.md#a-whole-match). It takes about 80 seconds and needs only the PostgreSQL for tests. `AGENT_MATCH_MINUTES=180` plays longer.

## What a player allowed

When was an agent of a player allowed in a match, and to do what? The player sees it on the page `/agents`. For support, with the ID of the match from the address of the page:

```sql
SELECT g.user_id, g.client_id, e.created_at, e.action, e.scopes, e.ends_at
FROM agent_grant_events e JOIN agent_grants g ON g.id = e.grant_id
WHERE g.match_id = 'MATCH_ID' ORDER BY e.created_at;
```

The orders that an agent gave are in `match_commands` with the `source` `mcp`. Which agent it was, and what it read or was refused, is in `agent_calls`, below. What gives land away is there with the `source` `web`, because the player confirmed it. Whether an agent had asked for it, and when the player answered, is in `agent_requests`:

```sql
SELECT g.client_id, r.created_at, r.shown, r.decision, r.decided_at, r.result_tick
FROM agent_requests r JOIN agent_grants g ON g.id = r.grant_id
WHERE g.match_id = 'MATCH_ID' ORDER BY r.created_at;
```

What an agent did, the newest first. A row with a `counted_hour` counts all calls of that kind in the hour, and `calls` says how many. The page has the same:

```sql
SELECT g.client_id, c.created_at, c.last_at, c.tool, c.outcome, c.calls, c.arguments, c.command_id
FROM agent_calls c JOIN agent_grants g ON g.id = c.grant_id
WHERE g.match_id = 'MATCH_ID' AND g.user_id = 'USER_ID' ORDER BY c.last_at DESC LIMIT 200;
```

`command_id` is the `client_command_id` in `match_commands`. Look only if the player has asked for help, and tell nobody but the player: others may know only the label at the seat. There is no page for it on the site of the moderators. The rows go [90 days after the match](../design/database.md#retention).

## When an agent is refused

The game server logs `agent refused` with a `reason` and the `subject`, the player's ID in Keycloak. It never logs a token.

| Status and code | Reason in the log | What to do |
| --- | --- | --- |
| 401 `not_signed_in` | None | Normal: every client begins like this |
| 401 `invalid_token` | `token: ...` | If it is about the audience for everybody, `MCP_URL` differs from the address in the realm |
| 403 `account_refused` | `no account`, or `account is ...` | The player signs in on the website, or reads there what the sanction is |
| 403 `agent_access_required` | `no agent access` | The entitlement is missing or over |
| 403 `insufficient_scope` | `scope` | The player signs the agent in again and allows more. Most clients ask for that by themselves |
| 429 `too_fast` | `calls per second` | The agent makes more than 4 calls a second for a while. Nothing, unless a player complains. It is told when to come back |
| 429 `too_many_calls` | `calls at once` | More than 4 calls at once. The same |
| 200, `rate_limited` or "Too many reads" | None. It is in the metrics and in the log that the player reads | The agent has used up what its seat has. The player sees on the page how much is left |
| 200, the tool says that there is no such match or no permission | `no grant` | The player looks at the page `/agents`: is this agent allowed in this match, under the `client_id` that `whoami` says, and neither paused nor over? |
| 200, the tool names a scope | `scope of the grant` | The player allows more in this match, on the same page |
| 503 `unavailable` | An error, `agent not answered` | The game server cannot reach Keycloak |

## What to watch

The metrics, on `METRICS_ADDR`, name no player, match or agent:

| Metric | Means |
| --- | --- |
| `agent_calls_total{tool,outcome}` | Calls that reached a tool. An outcome with `limited_` hit a limit of the seat |
| `agent_requests_refused_total{code}` | Requests that were refused as a whole, by the code of the table above. A call that the agent cancels is not among them: it has status 499 in [`http_requests_total`](../design/architecture.md#health-and-metrics) |
| `agent_calls_not_logged_total` | Calls that are missing in the log for the players, because the database was away or too slow. It should stay 0. The game server also logs `calls of agents not logged`. Nothing is missing in the match itself |

- **Many `too_fast`:** one player's program goes wrong, or somebody attacks. The log line has the `subject`. It costs the server little. If it still hurts, take the entitlement away, or ban the account.
- **Many `limited_reads` or `limited_actions` for all players** say that the limits are too low for how agents work. They are in `server/internal/gateway/limits.go`, and changing them needs a new release.
- **A flood without good tokens** shows as `invalid_token`. The game server has no limit per address, so that is for the proxy.
- **A restart** makes all limits full again, which is one burst for each seat.
