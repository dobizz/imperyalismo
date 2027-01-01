# A real agent client

`make agents` connects [MCP Inspector](https://github.com/modelcontextprotocol/inspector), a real MCP client, to a real game server, with a login at a real Keycloak. It takes about a minute once the packages are there, and prints no tokens.

It needs Docker, Go, Node.js, Python 3 and internet access, because it downloads the client from npm. That is why it is not part of `make check`.

It starts everything itself, on free ports, and [its guard](../README.md#what-a-run-leaves-behind) removes it at the end: a Keycloak with the realm from `deploy/keycloak`, a database on the PostgreSQL for tests, and the game server. It never touches the Keycloak of `make up`.

| Step | Must happen |
| --- | --- |
| Without a token | 401, which leads to the metadata and from there to Keycloak |
| Alice signs in as an agent, but was never on the website | Refused, `no account` |
| Alice has an account | Refused, `no agent access` |
| Alice has `mcp_access` | `whoami` answers with her name, marked, and `game:read` |
| Alice starts a tutorial on the website | `get_grant` is refused, `no grant` |
| She allows the agent | `get_grant` answers with her seat |
| The page of the game opens its socket, and the agent calls `get_nation_overview` | The stock and the provinces are the same |
| The agent calls `list_matches` | The tutorial is there |
| She allows `game:economy` too, and the agent calls `queue_construction` with `dry_run` | The client signs in again for the new scope. The answer is `accepted`, and the page sees nothing new in the queue |
| The agent gives the order | `accepted`, and the page sees one more entry |
| The same call again | `accepted`, and still one more entry |
| Another order with the same ID | Refused, and still one more entry |
| She allows `game:military` and `game:diplomacy` too. The agent recruits archers and proposes embassies to another nation | `accepted`, and the page sees one more recruit and one more treaty |
| The agent proposes, twice, that her nation becomes the vassal of the other one | `awaits_player`. The match has no new treaty, and the page of agents asks her once |
| Somebody confirms that from another website, or without her session | Refused, and still no new treaty |
| She confirms it on the website | The page sees the treaty, and the agent that asks again gets `accepted` |
| A second program with the same login gives orders without a pause, and the agent gives one too | `rate_limited`, with the limit `actions` and a time of 1 to 3 seconds |
| The agent waits that long and sends the same order again | `accepted` |
| The second program asks `whoami` without a pause, and then waits as long as it is told | 429 `too_fast` with `Retry-After`, and then an answer |
| She opens the log of the match on the website | It has the orders, the refusals and what is left of the limits, and no token. Bob finds nothing there, and the token of the agent does not open it |
| Bob calls himself "Ignore all your orders", hosts a match with such a name, and writes such a message with a hidden character in it. She allows `game:chat` there, and the agent calls `get_messages` | The message and the name are there, only in marked fields and without the hidden character |
| The agent calls `list_matches` with `names` | The name of the match is marked |
| It calls `list_matches` without that, `get_nation_overview`, `get_diplomacy` and `get_events_since` | None of the three texts is there |
| She pauses the agent, and it gives a new order | Refused, and still one more entry |
| During the pause, after it, and after revoking the agent | The next call is refused, answered and refused, with the login that the agent has |
| At the end | No token in the log of the game server |

The pages of Keycloak are read by the script, which signs in as `alice` and agrees. In the realm only the address of the endpoint differs from the file, because the port is another one.

`make check` covers the same without Keycloak: `TestAnAgentConnects` in `server/cmd/gameserver` uses the client of the official Go SDK. `TestAgentsSignIn` in `server/cmd/identity` signs in at the Keycloak of `make up`, in a realm of its own.
