# Phase 7: Offline play and victory

A match that runs for days and ends fairly.

**Phase is done when:** A 7-day match, run at high speed, finishes with ranked results while every player is offline.

## P7-01: Standing order engine

- [x] Done
- **Depends on:** P2-07, P4-02, P2-15
- **Files:** `server/internal/sim/orders`
- **Do:** Store prioritised rules, evaluate them on a fixed cadence, and respect reserves.
- **Verify:** Reserves always win; the result is the same online and offline.

## P7-02: Trade and build rules

- [x] Done
- **Depends on:** P7-01, P4-11, P4-08
- **Files:** `server/internal/sim/orders`
- **Do:** Conditional offers and queue continuation.
- **Verify:** A posted rule trades when a matching offer appears later.

## P7-03: Military rules

- [x] Done
- **Depends on:** P7-01, P5-05, P5-07
- **Files:** `server/internal/sim/orders`
- **Do:** Recruitment targets, stance and fallback threshold.
- **Verify:** An attacked army withdraws to the nearest safe town with no player connected.

## P7-04: Diplomacy rules

- [x] Done
- **Depends on:** P7-01, P6-04
- **Files:** `server/internal/sim/orders`
- **Do:** Automatic answers to proposals and calls to war.
- **Verify:** Tests for accept, refuse and leave for the player.

## P7-05: Standing order screens

- [x] Done
- **Depends on:** P7-02, P7-03, P7-04, P3-08
- **Files:** `web/src/features/orders`, `server/internal/sim/state/standing_preview.go`
- **Do:** Rule builder with plain sentences, order and a preview of what would happen now.
- **Verify:** The preview equals the result of the next evaluation.

## P7-06: While you were away

- [x] Done
- **Depends on:** P7-01
- **Files:** `server/internal/match`, `web/src/features/report`
- **Do:** Summarise events since the last visit by importance, with reasons for failed rules.
- **Verify:** A fixture of 500 events gives a report that fits one screen.

## P7-07: Alerts

- [ ] Done
- **Depends on:** P7-06
- **Files:** `server/internal/notify`, `web/src/features/account`
- **Do:** Email and browser notifications with choices, quiet hours and grouping.
- **Verify:** 50 events in a minute send one message; opting out sends none.

## P7-08: Elimination

- [x] Done
- **Depends on:** P5-10, P4-09, P6-06
- **Files:** `server/internal/sim/victory`
- **Do:** Three elimination routes, resignation, and last nation standing.
- **Verify:** One scenario for each route, and one for two eliminations in the same tick.

## P7-09: Scores

- [x] Done
- **Depends on:** P7-08, P6-10
- **Files:** `server/internal/sim/victory`
- **Do:** Compute the three categories and delayed public bands.
- **Verify:** Hand-calculated examples match; ties resolve as specified.

## P7-10: Match end and results

- [x] Done
- **Depends on:** P7-09, P2-11
- **Files:** `server/internal/match`, `web/src/features/results`
- **Do:** End at the exact tick, save results, and show a ranked summary with a timeline.
- **Verify:** Recovering during the final tick still writes results exactly once.

## P7-11: Infinite matches

- [ ] Done
- **Depends on:** P7-10, P1-12
- **Files:** `server/internal/match`, `server/internal/lobby`
- **Do:** Require the entitlement to host, publish 30-day rankings, and prune old commands.
- **Verify:** Recovery works after pruning; hosting without the entitlement is refused.

## P7-12: Late join and leaving

- [ ] Done
- **Depends on:** P7-08, P1-11
- **Files:** `server/internal/lobby`, `server/internal/match`
- **Do:** Let a person take a bot seat during the first 10 percent, and hand abandoned seats to a bot.
- **Verify:** A new owner cannot read the previous player's private chat.
