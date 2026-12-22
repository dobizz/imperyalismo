# Phase 10: Hardening and launch

Safe to open to the public.

**Phase is done when:** A 16-player match survives a week of load, failures and attack tests.

## P10-01: Side-channel tests

- [ ] Done
- **Depends on:** P3-05, P6-13, P4-11
- **Files:** `server/internal/sim/vision`
- **Do:** Add one test for each row of the side-channel table in anti-cheat.md.
- **Verify:** Each test fails when its protection is removed.

## P10-02: Hostile client

- [ ] Done
- **Depends on:** P3-07, P5-11, P6-14
- **Files:** `tests/load`
- **Do:** A client that fuzzes every message, forges IDs, replays and floods.
- **Verify:** No crash, no ledger mismatch and no information about hidden units.

## P10-03: Ledger audit

- [ ] Done
- **Depends on:** P4-02, P2-11
- **Files:** `server/internal/match`
- **Do:** Verify conservation every economy tick; pause and alert on a mismatch.
- **Verify:** A planted error pauses only that match and names the tick.

## P10-04: Replay verifier

- [ ] Done
- **Depends on:** P2-11
- **Files:** `server/cmd/replay`
- **Do:** Re-run a stored match, compare hashes and report the first difference.
- **Verify:** It finds a single altered command.

## P10-05: Abuse signals

- [ ] Done
- **Depends on:** P1-09, P6-14
- **Files:** `server/internal/anticheat`, `server/migrations`
- **Do:** Create the trust tables and record the listed signals.
- **Verify:** Fixtures for each signal; normal bot matches raise almost none.

## P10-06: Moderation tools

- [ ] Done
- **Depends on:** P10-05, P10-04
- **Files:** `web/src/features/admin`, `server/internal/httpapi`
- **Do:** Reports, case view, sanctions, appeals and an audit trail.
- **Verify:** A moderator with a seat in the match cannot open its hidden state.

## P10-07: Deployment

- [ ] Done
- **Depends on:** P0-08, P2-12
- **Files:** `deploy/production`, `docs/runbooks`
- **Do:** Repeatable staging and production with TLS, secrets, and match draining.
- **Verify:** A deploy during a staging match pauses it for under 60 seconds.

## P10-08: Backup and restore

- [ ] Done
- **Depends on:** P10-07
- **Files:** `docs/runbooks/backup.md`
- **Do:** Point-in-time backups and a scheduled restore test.
- **Verify:** A match restored from backup reaches its recorded hash.

## P10-09: Dashboards and alerts

- [ ] Done
- **Depends on:** P0-06, P10-07
- **Files:** `deploy/monitoring`
- **Do:** Tick time, recovery, errors, database delay and failed logins.
- **Verify:** Each alert is triggered once on staging.

## P10-10: Full-scale soak test

- [ ] Done
- **Depends on:** P10-07, P8-06, P2-14
- **Files:** `tests/load`
- **Do:** Run 16-seat matches for 7 days with random crashes.
- **Verify:** All targets in architecture.md are met and memory use is flat.

## P10-11: Security review

- [ ] Done
- **Depends on:** P10-02, P10-06, P10-07
- **Files:** `docs/reviews`
- **Do:** Independent review of login, sockets, admin and dependencies.
- **Verify:** No open high-severity finding.

## P10-12: Closed beta

- [ ] Done
- **Depends on:** P10-10, P10-11, P8-10, P9-09
- **Files:** `docs/reviews`
- **Do:** Run invited 7-day matches and collect balance and retention data.
- **Verify:** The go or no-go measures, set beforehand, are met.
