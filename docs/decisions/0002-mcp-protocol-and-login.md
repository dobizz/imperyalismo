# 0002: MCP revision 2026-07-28, with login through client metadata documents

- **Status:** proposed, December 2026
- **Task:** P12-01

## Decision

| Topic | Choice |
| --- | --- |
| Protocol | Revision **2026-07-28**. Older revisions stay on as long as the SDK serves them without extra work |
| Transport | Streamable HTTP at `/mcp`, `POST` only, without sessions |
| Library | The official Go SDK, `github.com/modelcontextprotocol/go-sdk` **v1.9.1**. We write the token check ourselves, with `go-oidc`, which the server already uses |
| Who a client is | A **client ID metadata document** (CIMD), from a list of hosts we trust. A **pre-registered** public client, `imperyalismo-agent`, for every other agent. No dynamic registration |
| Audience | The exact address of `/mcp`, put into the token by an **audience mapper on each `game:` scope** |
| Scopes | The five in the [design](../design/mcp-server.md#tools). The first challenge asks for `game:read` alone |
| Lifetimes | Access token 5 minutes. Refresh tokens work once |
| Keycloak | **26.8.4 or newer**, with the feature `cimd` |

**One condition.** In Keycloak `cimd` is experimental, and a maintainer [warns](https://github.com/keycloak/keycloak/issues/51236#issuecomment-7772991345) that it "is not supported to be used in the production deployments" and that a database which has used it may not survive a later upgrade. So:

- Local development and tests turn it on.
- Production turns it on only once Keycloak calls it at least a preview, or the owner accepts that risk in writing. Until then production has only the pre-registered client, which needs no experimental feature.
- The game server is the same in both cases. It checks tokens and does not care how the client registered.

## A real login

On 31 December 2026 three existing clients signed in as the local player `alice`, against Keycloak 26.8.4 and a small endpoint built with the Go SDK:

| Client | Identifies itself by | Result |
| --- | --- | --- |
| MCP Inspector 2.21.0, command line | The pre-registered client | **The whole chain**, up to the result of a tool |
| Claude Code 2.1.358 | `https://claude.ai/oauth/claude-code-client-metadata` | Signed in, then connected and listed the tools |
| Codex 0.180.0 | `https://chatgpt.com/oauth/codex/client.json` | Signed in. Its command line calls tools only through a model, so no call was made |

The Inspector's own trace, shortened, with secrets removed by the Inspector:

```text
POST /mcp server/discover, no token
  -> 401 Bearer resource_metadata="http://localhost:58021/.well-known/oauth-protected-resource/mcp", scope="game:read"
GET http://localhost:58021/.well-known/oauth-protected-resource/mcp
  -> 200 {"resource":"http://localhost:58021/mcp","authorization_servers":["http://localhost:58020/realms/imperyalismo"],"scopes_supported":["game:read"]}
GET http://localhost:58020/.well-known/oauth-authorization-server/realms/imperyalismo
  -> 200 {"issuer":"http://localhost:58020/realms/imperyalismo", ...}
open http://localhost:58020/realms/imperyalismo/protocol/openid-connect/auth?response_type=code&client_id=imperyalismo-agent
  &code_challenge=[redacted]&code_challenge_method=S256&redirect_uri=http://127.0.0.1:58430/oauth/callback
  &scope=game:read+offline_access&resource=http://localhost:58021/mcp
  login page: alice. Consent page: "Grant Access to Your AI agent | Offline Access | Play for you: game:read"
  -> http://127.0.0.1:58430/oauth/callback?code=[redacted]&iss=http://localhost:58020/realms/imperyalismo
POST .../token grant_type=authorization_code code=[redacted] code_verifier=[redacted] resource=http://localhost:58021/mcp
  -> 200 {"access_token":"[redacted]","expires_in":300,"refresh_token":"[redacted]","scope":"offline_access game:read"}
POST /mcp tools/call whoami, with the token
  -> 200 {"client":"imperyalismo-agent","scopes":["offline_access","game:read"],"subject":"00000000-0000-4000-8000-000000000001"}
```

What the endpoint and Keycloak refused:

| Attempt | Answer |
| --- | --- |
| A valid token of the same issuer and player with the audience `https://elsewhere.example/api` | 401 `invalid_token` |
| A token without an audience, an ID token, a changed token, an expired token | 401 |
| A token for `/mcp` with `game:chat` but not `game:read` | 403 |
| A login without PKCE, by the pre-registered client and by one with a document | `invalid_request` |
| A refresh token used a second time | Refused |
| A stranger who registers dynamically | 403 |
| A metadata document from a host that is not on the list | 400 |

### Run it again

```sh
python3 docs/decisions/0002-prototype/run.py
```

This takes about a minute. It needs Docker, Go, Node.js and internet access. It starts a Keycloak of its own on a free port and removes it afterwards, so the one from `make up` is not touched. A script stands in for the person at the login page. The clients are the real programs.

- `--clients claude,codex` tries those two, if they are installed.
- `--features ""` runs Keycloak without experimental features, and `--features cimd,resource-indicators` with both.

The [prototype](0002-prototype) is throwaway code. It is a Go module of its own, so neither `make lint` nor the tests of the server look at it, and it must not be imported.

## What was checked

All pages were read on 31 December 2026.

### The protocol

| Finding | Source |
| --- | --- |
| "The **current** protocol version is **2026-07-28**" | [Versioning](https://modelcontextprotocol.io/specification/versioning) |
| It has no sessions, no `Mcp-Session-Id` and no `initialize`. Each request carries its version. `server/discover` is required | [Changes](https://modelcontextprotocol.io/specification/2026-07-28/changelog) |
| Every `POST` needs `MCP-Protocol-Version` and `Mcp-Method`, and `tools/call` needs `Mcp-Name`. A server must refuse headers that differ from the body, and must answer 403 to an invalid `Origin` | [Streamable HTTP](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http) |
| A server must publish protected resource metadata (RFC 9728) and accept only tokens issued for it. It should name the scopes in the 401 and should not ask for `offline_access` | [Authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization) |
| A client must send `resource` (RFC 8707) with the login and the token request, whether or not the authorization server supports it, and must use PKCE with `S256` | [Authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization), [security](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization/security-considerations) |
| The authorization server must offer RFC 8414 or OpenID Connect discovery, and must rotate the refresh tokens of public clients. It should send `iss` (RFC 9207), which is expected to become a must | The same two pages |
| Clients try a pre-registered client first, then a metadata document, then dynamic registration (RFC 7591) | [Registration](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization/client-registration) |
| Dynamic registration is deprecated. It may be removed in the first revision on or after 2027-07-28 | [Deprecated features](https://modelcontextprotocol.io/specification/2026-07-28/deprecated) |
| The next revision is a draft with small changes. For us only one matters: it moves from version 00 of the metadata document draft to version 03 | [Draft changes](https://modelcontextprotocol.io/specification/draft/changelog) |
| Metadata documents are still an IETF draft: version 03, of 2 November 2026 | [IETF](https://datatracker.ietf.org/doc/draft-ietf-oauth-client-id-metadata-document/) |

### Keycloak

Our version, 26.8.4 of 21 December 2026, is also the newest release. The main source is its [MCP guide](https://www.keycloak.org/securing-apps/mcp-authz-server), and "tested" means by the prototype.

| Needed | In 26.8.4 | How we use it |
| --- | --- | --- |
| Metadata discovery | Supported. Tested at `/.well-known/oauth-authorization-server/realms/<realm>`. The OpenID form with the path at the end works too | Nothing to do |
| `iss` in the answer | Supported and announced. Tested | Nothing to do |
| Metadata documents | **Experimental**, off by default. Tested | `--features=cimd` and a client policy with a list of hosts |
| `resource` (RFC 8707) | **Experimental**, off by default. Without it Keycloak ignores the parameter. Tested both ways | Not used. See below |
| Dynamic registration | Supported. Strangers are refused by default. Tested | Stays closed |
| PKCE | Supported, but must be demanded. Tested | On the pre-registered client, and by a policy for all public clients |
| Consent | Always on for clients with a document. Shows their host name. Tested | Also on for the pre-registered client |
| Refresh token rotation | Supported, off by default, for the whole realm. Tested | On. The game's own login uses no refresh tokens |

Neither experimental feature has moved up in the [current source](https://github.com/keycloak/keycloak/blob/main/common/src/main/java/org/keycloak/common/Profile.java). A preview of resource indicators is [planned for the development milestone of 27.0](https://github.com/keycloak/keycloak/issues/47118), and 27.0 itself is [due](https://github.com/keycloak/keycloak/milestones) on 31 March 2027. We found no such plan for metadata documents.

Open faults that concern us:

| Fault | Effect here |
| --- | --- |
| [#52795](https://github.com/keycloak/keycloak/issues/52795): a PKCE rule in the same policy as the metadata documents does nothing | The rule has a policy of its own. Tested |
| [#56434](https://github.com/keycloak/keycloak/issues/56434): a trusted host can make Keycloak fetch an internal address | One more reason to trust few hosts, never a pattern like `*` |
| [#53261](https://github.com/keycloak/keycloak/issues/53261): with resource indicators, refreshing an offline token widens its audience | One more reason not to use them yet. All three clients ask for `offline_access`. Our realm has only one audience, so the prototype did not show it |
| [#55594](https://github.com/keycloak/keycloak/issues/55594): a loopback address with a port accepts only that port | VS Code cannot sign in while its port 33418 is taken |
| CVE-2026-125652, "client-level mandatory PKCE is not applied" in one case, [fixed in 26.8.4](https://github.com/keycloak/keycloak/releases/tag/26.8.4) | 26.8.4 is the oldest version to run |

### Libraries

| Option | Finding |
| --- | --- |
| [Official Go SDK](https://github.com/modelcontextprotocol/go-sdk) v1.9.1, 7 December 2026 | Serves 2026-07-28 [since v1.7.0](https://github.com/modelcontextprotocol/go-sdk/releases/tag/v1.7.0), and older revisions beside it. Stable since 1.0. Licence: MIT, moving to Apache 2.0. For the login it has the 401 and 403 answers and the metadata page. Checking the token is left to us |
| [mcp-go](https://github.com/mark3labs/mcp-go) v1.10.0, 16 December 2026, MIT | Its README names 2025-11-25 as the newest revision |
| Our own on `net/http` | The login part is small. The protocol is not: discovery, header checks, streams, schemas and the older revisions, all of which change each year |

**The SDK it is.** It is the one new direct dependency of P12-02. It brings five modules that the server does not have yet: `google/jsonschema-go`, `segmentio/encoding`, `segmentio/asm`, `yosida95/uritemplate` and `golang.org/x/time`.

### Clients

| Client | What it asks of us | Source |
| --- | --- | --- |
| MCP Inspector | A client ID, a document of our choice, or dynamic registration. Returns to `http://127.0.0.1:6276/oauth/callback` by default | [README](https://github.com/modelcontextprotocol/inspector/blob/2.21.0/clients/cli/README.md) and tested |
| Claude Code | A document, or `--client-id`. Any port on `localhost` | [Its MCP page](https://code.claude.com/docs/en/mcp) and tested |
| Claude on the web, desktop and phone | A 401, and an authorization server that announces both `client_id_metadata_document_supported` and the method `none`. Returns to `https://claude.ai/api/mcp/auth_callback`, so it needs a public HTTPS address | [Connector guide](https://www.claude.com/docs/connectors/building/authentication). **Not tested** |
| Codex | A document, or a client ID. Its document names a logo on `persistent.oaistatic.com`, which must be trusted too, or Keycloak refuses it | [Its MCP page](https://developers.openai.com/codex/mcp) and tested |
| VS Code | A document at `https://vscode.dev/oauth/client-metadata.json` | [Keycloak's guide](https://www.keycloak.org/securing-apps/mcp-authz-server). **Not tested** |

## Why the audience hangs on the scopes

The specification binds a token to a server through the `resource` parameter. Keycloak's guide offers a mapper on the scopes for realms without that feature, and we choose it because it is stable and is not touched by the fault with offline tokens.

What it costs: Keycloak ignores what the client asked for. A login for `https://elsewhere.example/mcp` that asks for `game:read` still gets a token for our `/mcp`, where resource indicators answer `invalid_target`. That does no harm while the realm has one MCP server, because a `game:` scope can mean nothing else. **If a second resource joins the realm, decide this again.** The check in our server is the same either way.

## What follows for the next tasks

### P12-02, the realm

`configure` in [run.py](0002-prototype/run.py) makes all of these changes through the admin API. They must be made that way, because Keycloak imports the realm file only into an empty database. `make identity` is the example to follow.

- The five scopes, as optional ones, each with the mapper for the address of `/mcp` and a text for the consent page.
- The client `imperyalismo-agent`: public, `S256`, with consent, and only loopback return addresses without a port.
- The policy for metadata documents and its hosts, and the separate policy that demands PKCE from public clients.
- Refresh tokens that work once.
- `profile`, `email`, `roles`, `web-origins` and `acr` are no longer given to new clients. Otherwise the token of an agent carries the player's name and email address. Existing clients keep theirs, so the game's login does not change.
- `--features=cimd` in `docker-compose.yaml`. Changing that file recreates the shared container, see [#91](https://github.com/dobizz/imperyalismo/issues/91).

### P12-02, the server

On **every** call, in this order:

1. The `Origin`, if there is one, equals `PUBLIC_URL`. The SDK does not do this for a public address.
2. The signature, the issuer and the expiry, and that `aud` contains the exact address of `/mcp`.
3. `typ` is `Bearer`, so that an ID token never passes.
4. The player, by `(iss, sub)`, exists and is not suspended or banned. A login through MCP never creates an account.
5. The entitlement `mcp_access`. A refusal is a 403 **without** `insufficient_scope`, or clients ask the player to sign in again and again.
6. The scope of the tool. The SDK checks one fixed list for the whole endpoint. A tool that needs more must answer 403 with `insufficient_scope` and the scope's name before the SDK starts its answer.

Also:

- Use `Stateless: true`. The SDK refuses 2026-07-28 without it.
- Ask for the token before looking at the method. Codex begins with a `GET` and needs the 401.
- Tell the caller only that a token is invalid. The SDK sends the text of the error along.
- Middleware that wraps the answer needs `Unwrap`, or streams never leave the server. The prototype first hung on this.
- Publish the metadata at `/.well-known/oauth-protected-resource/mcp`, and add the new package to both lists of the [fairness guard](../design/monetization.md#fairness-guard).

### Later tasks

| Task | What to know |
| --- | --- |
| P12-03 grants | `agent_grants.client_id` is the claim `azp`: an address for clients with a document. All agents that use the pre-registered client share one ID, so two of them on one seat cannot be told apart. What an agent may do is what the token **and** the grant allow. Revoking must work in our database, because an access token lives on for up to 5 minutes and Keycloak does not tell us |
| P12-04 to P12-06 tools | No sessions, so each tool takes a `match_id`. Send `ttlMs` and `cacheScope: "private"` with lists. Mark `declare_war` as destructive |
| P12-07 untrusted text | Client names come from strangers' documents. Treat them like player names |
| P12-08 limits | Count by seat, not by token: a refresh gives a new one every 5 minutes |
| P12-09 full match | The script needs a login without a person. The one in `run.py` works |
| P12-10 guide | Give the steps for Claude Code and Codex, and `imperyalismo-agent` for the rest |

## Security

- **Tokens are never passed on.** The MCP server must not send a player's token to anything, neither Keycloak's other services nor our own. It uses the token to learn who is calling, and from there on only the player's ID. The specification forbids passthrough.
- **Confused deputy.** That attack needs a server that signs in elsewhere with one shared client. Ours does not. The consent page, shown for each new client, covers the rest.
- **A stolen access token** works for at most 5 minutes, on `/mcp` alone, within its scopes. It cannot open the website, whose sessions are cookies, nor change grants. From P12-03 on it also reaches only matches with an active grant.
- **A stolen refresh token** is worse: with `offline_access` it lasts 30 days from its last use. It works once, so when thief and player both use it, the login ends. Revoking the grant stops both at once.
- **The server keeps its secrets.** An agent gets what `sim/vision` gives its player. A valid token widens nothing, and a match without a grant gets the same answer as one that does not exist.
- **Client names can be faked on the player's own computer.** Any local program can claim to be Claude Code, because loopback clients have no secret. The specification wants the consent page to show the host of the return address and to warn about `localhost`. Keycloak shows only the host of the client.

## Still open

- **Is `cimd` allowed in production?** The owner decides before agent access is sold.
- **Clients in the cloud**, such as Claude on the web, need a public address. Try them on staging.
- **How long an offline login may last** in total. Keycloak sets no limit by default. P12-03 can choose one.
- **The consent page** needs our own wording for the return address, see above.

## Check again before release

- [ ] The current revision, and whether dynamic registration or anything we use has been removed.
- [ ] Whether `cimd` and `resource-indicators` are still experimental, and the faults above.
- [ ] The hosts in the documents of the clients we name in the guide. They change without notice.
- [ ] The versions of the SDK and Keycloak, and their security notes.
- [ ] `run.py` with all three clients.
