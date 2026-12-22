# Phase 1: Accounts and lobby

People can sign in, create a match, invite others and get a nation.

**Phase is done when:** Two people sign in on two browsers, join one match, and each gets a different nation.

## P1-01: Account tables

- [x] Done
- **Depends on:** P0-03
- **Files:** `server/migrations`, `server/internal/store`
- **Do:** Create the Accounts tables from database.md and their queries.
- **Verify:** Tests prove one identity maps to one user and duplicate names fail in any letter case.

## P1-02: OIDC login

- [x] Done
- **Depends on:** P1-01
- **Files:** `server/internal/auth`, `server/internal/httpapi`
- **Do:** Add `/api/auth/login` and `/api/auth/callback` using code flow with PKCE, state and nonce. Create the user at first login.
- **Verify:** An integration test logs in as `alice`. Wrong state, nonce, audience and a reused code are rejected.

## P1-03: Sessions and logout

- [x] Done
- **Depends on:** P1-02
- **Files:** `server/internal/auth`
- **Do:** Issue opaque cookies, store only hashes, add expiry, logout, a session list and revoke.
- **Verify:** A revoked session gets 401 on its next request. Cookie flags are asserted.

## P1-04: Cross-site request protection

- [x] Done
- **Depends on:** P1-03
- **Files:** `server/internal/httpapi`
- **Do:** Reject state-changing requests with a missing or foreign `Origin`.
- **Verify:** Table test over methods and origins.

## P1-05: App shell and login screen

- [ ] Done
- **Depends on:** P1-03
- **Files:** `web/src/app`, `web/src/features/account`
- **Do:** Add routing, a session query, and buttons for Google, Microsoft and Apple that pass a provider hint.
- **Verify:** Component tests for signed-in and signed-out states; end-to-end login as `alice`.

## P1-06: Display name setup

- [ ] Done
- **Depends on:** P1-05
- **Files:** `web/src/features/account`, `server/internal/httpapi`
- **Do:** Ask for a unique name at first login. Validate length, allowed characters and a blocked-word list.
- **Verify:** Tests cover taken, blocked, too short and valid names.

## P1-07: Google and Microsoft sign-in

- [ ] Done
- **Depends on:** P1-02
- **Files:** `deploy/keycloak`, `docs/runbooks/identity.md`
- **Do:** Configure both as brokers with settings from the environment, and write setup steps.
- **Verify:** A person signs in with each on a staging host; no secret is in the repository.

## P1-08: Apple sign-in

- [ ] Done
- **Depends on:** P1-07
- **Files:** `deploy/keycloak`, `docs/runbooks/identity.md`
- **Do:** Compare a maintained Keycloak extension with a custom one. Record the choice, then automate renewal of the client secret.
- **Verify:** Sign-in works on staging with a hidden email address, and renewal is shown working before expiry.

## P1-09: Match tables

- [x] Done
- **Depends on:** P1-01
- **Files:** `server/migrations`, `server/internal/store`
- **Do:** Create the Matches tables from database.md.
- **Verify:** Tests prove one seat per user, one nation per seat, and valid state values.

## P1-10: Create, list and join matches

- [x] Done
- **Depends on:** P1-09, P1-04
- **Files:** `server/internal/lobby`, `server/internal/httpapi`
- **Do:** Support duration, seats, privacy, invite codes, and bot seats with a level. Enforce active match limits.
- **Verify:** With 20 simultaneous joins for 15 free seats, exactly 15 succeed.

## P1-11: Nation pick and random assignment

- [x] Done
- **Depends on:** P1-10, P0-05
- **Files:** `server/internal/lobby`
- **Do:** Reserve a nation if entitled, first come, first served. At start, assign the rest at random from what is left.
- **Verify:** 50 simultaneous claims for one nation give one winner. 1,000 random starts have no duplicates and an even spread.

## P1-12: Entitlement check

- [x] Done
- **Depends on:** P1-01
- **Files:** `server/migrations`, `server/internal/billing`
- **Do:** Create `entitlements` and one `Has(user, key, now)` function, plus an admin command to grant one.
- **Verify:** Tests cover active, expired, revoked and not yet started.

## P1-13: Lobby screens

- [ ] Done
- **Depends on:** P1-10, P1-11, P1-05, P1-15
- **Files:** `web/src/features/lobby`
- **Do:** List, create, join, leave, nation pick and start. The host starts the match; there is no separate ready state.
- **Verify:** End-to-end test with two browsers reaching the started state.

## P1-14: Account deletion and export

- [ ] Done
- **Depends on:** P1-03, P1-09
- **Files:** `server/internal/auth`, `web/src/features/account`
- **Do:** Export personal data as JSON. Delete per the retention section and turn seats over to a bot.
- **Verify:** After deletion no table holds the email, name or identity, and the match still loads.

## P1-15: Leave and cancel a lobby

- [x] Done
- **Depends on:** P1-10, P1-11
- **Files:** `server/internal/lobby`, `server/internal/store`, `server/internal/httpapi`
- **Do:** Let a player leave before the start and cancel the match when the host leaves, so that abandoned lobbies do not use up the match limit. List the nations for the picker.
- **Verify:** After leaving, the seat and nation are free again, and a player at the limit can create a new match.
