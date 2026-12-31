# Phase 12: MCP server for player agents

A paid way to let your own AI agent play for you.

**Phase is done when:** An agent plays a full match through MCP with no advantage over a person.

## P12-01: Protocol and login check

- [x] Done
- **Depends on:** P1-02
- **Files:** `docs/decisions`
- **Do:** Confirm the current MCP revision, SDK support, and Keycloak support for client metadata documents, resource binding and metadata discovery. Prototype one login.
- **Verify:** A written decision, with a real MCP client completing login locally.

## P12-02: Endpoint and token checks

- [x] Done
- **Depends on:** P12-01, P1-12
- **Files:** `server/internal/mcpserver`
- **Do:** Serve `/mcp`, publish resource metadata, and check issuer, audience, expiry, scope and entitlement on every call.
- **Verify:** Tokens with a wrong audience, expired or without entitlement are refused.

## P12-03: Agent grants

- [x] Done
- **Depends on:** P12-02, P1-10
- **Files:** `server/migrations`, `server/internal/mcpserver`, `web/src/features/agents`
- **Do:** Create the agent tables and a page to grant, limit, pause and revoke per match. Label seats with an active grant in the seat list.
- **Verify:** Revoking takes effect on the next call; a grant works in every match type, and the label does not change when the agent connects.

## P12-04: Read tools

- [x] Done
- **Depends on:** P12-03, P3-04, P6-14
- **Files:** `server/internal/mcpserver`
- **Do:** Implement the read tools with paging and size limits.
- **Verify:** Output for each tool equals data from the player's own view; the non-interference test includes MCP.

## P12-05: Economy tools

- [x] Done
- **Depends on:** P12-04, P4-11, P6-12
- **Files:** `server/internal/mcpserver`
- **Do:** Implement the economy tools with dry run and repeat safety.
- **Verify:** Same accept and reject results as the browser for one shared set of cases.

## P12-06: Military and diplomacy tools

- [x] Done
- **Depends on:** P12-05, P5-11, P6-08
- **Files:** `server/internal/mcpserver`
- **Do:** Implement the remaining tools and browser confirmation for ceding land.
- **Verify:** Scope tests for each tool; unconfirmed land transfer does nothing.

## P12-07: Untrusted text handling

- [x] Done
- **Depends on:** P12-04
- **Files:** `server/internal/mcpserver`
- **Do:** Mark chat and names as untrusted and keep them out of other tools.
- **Verify:** Hostile chat and nation names appear only in marked fields.

## P12-08: Limits and call log

- [x] Done
- **Depends on:** P12-05
- **Files:** `server/internal/mcpserver`, `web/src/features/agents`
- **Do:** Shared budgets, clear retry errors, and a log the player can read.
- **Verify:** Browser and agent together cannot exceed one seat's budget.

## P12-09: Full agent match

- [x] Done
- **Depends on:** P12-06, P12-07, P12-08
- **Files:** `server/cmd/gameserver/agentmatch_test.go`
- **Do:** Script an MCP client through an accelerated match without any model.
- **Verify:** It completes, and its log replays to the same hash.

## P12-10: Player guide

- [ ] Done
- **Depends on:** P12-09
- **Files:** `docs/guides/mcp.md`
- **Do:** Explain connecting, scopes, limits, safety and an example strategy prompt.
- **Verify:** Someone new connects an agent by following it. Scripts have followed it with three real clients. A person who has not seen the game before still has to, with a program that has a model.
