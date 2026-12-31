# Agent access

Players with the entitlement `mcp_access` can connect an AI agent of their own to `/mcp`. This page says how to turn that on. What an agent can do is in [mcp-server.md](../design/mcp-server.md), and why it signs in this way is in [decision 0002](../decisions/0002-mcp-protocol-and-login.md).

**State:** Agents can connect, and players can let them into a match on the page `/agents`. They can read a match as their player sees it and play it. There is no limit on calls per minute yet, so leave this off on a public host.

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

The player must have signed in on the website once. An agent never makes an account.

`make agents` tries all of this with a real client, see [tests/agents](../../tests/agents/README.md).

## What a player allowed

When was an agent of a player allowed in a match, and to do what? The player sees it on the page `/agents`. For support, with the ID of the match from the address of the page:

```sql
SELECT g.user_id, g.client_id, e.created_at, e.action, e.scopes, e.ends_at
FROM agent_grant_events e JOIN agent_grants g ON g.id = e.grant_id
WHERE g.match_id = 'MATCH_ID' ORDER BY e.created_at;
```

The orders that an agent gave are in `match_commands` with the `source` `mcp`, but not which agent of the player it was. What gives land away is there with the `source` `web`, because the player confirmed it. Whether an agent had asked for it, and when the player answered, is in `agent_requests`:

```sql
SELECT g.client_id, r.created_at, r.shown, r.decision, r.decided_at, r.result_tick
FROM agent_requests r JOIN agent_grants g ON g.id = r.grant_id
WHERE g.match_id = 'MATCH_ID' ORDER BY r.created_at;
```

Whether an agent only read at that time is not recorded yet. Tell nobody but the player: others may know only the label at the seat.

## When an agent is refused

The game server logs `agent refused` with a `reason` and the `subject`, the player's ID in Keycloak. It never logs a token.

| Status and code | Reason in the log | What to do |
| --- | --- | --- |
| 401 `not_signed_in` | None | Normal: every client begins like this |
| 401 `invalid_token` | `token: ...` | If it is about the audience for everybody, `MCP_URL` differs from the address in the realm |
| 403 `account_refused` | `no account`, or `account is ...` | The player signs in on the website, or reads there what the sanction is |
| 403 `agent_access_required` | `no agent access` | The entitlement is missing or over |
| 403 `insufficient_scope` | `scope` | The player signs the agent in again and allows more. Most clients ask for that by themselves |
| 200, the tool says that there is no such match or no permission | `no grant` | The player looks at the page `/agents`: is this agent allowed in this match, under the `client_id` that `whoami` says, and neither paused nor over? |
| 200, the tool names a scope | `scope of the grant` | The player allows more in this match, on the same page |
| 503 `unavailable` | An error, `agent not answered` | The game server cannot reach Keycloak |
