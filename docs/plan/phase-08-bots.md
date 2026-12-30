# Phase 8: Bots

Opponents at four levels that follow the same rules as people.

**Phase is done when:** A match with one person and 15 bots is playable, and levels rank in the right order.

## P8-01: Bot interface

- [x] Done
- **Depends on:** P3-04, P2-07
- **Files:** `server/internal/bots`
- **Do:** Give bots only views and commands, with a time budget, off the tick goroutine. Bot commands go in the log.
- **Verify:** A lint rule blocks importing world state; a slow bot does not delay a tick.

## P8-02: Headless match tool

- [x] Done
- **Depends on:** P8-01, P7-10
- **Files:** `server/cmd/simulate`
- **Do:** Run bot matches at full speed and output results as JSON.
- **Verify:** The same seed gives the same result; report simulated days per minute.

## P8-03: Economy planner

- [x] Done
- **Depends on:** P8-01, P4-11
- **Files:** `server/internal/bots`
- **Do:** Food first, then materials, trade and administrative capacity.
- **Verify:** Alone for 7 days on 20 seeds, no bankruptcy and no famine.

## P8-04: Military planner

- [x] Done
- **Depends on:** P8-01, P5-08, P5-07
- **Files:** `server/internal/bots`
- **Do:** Estimate threats, garrison, attack, retreat and supply.
- **Verify:** It defends a scripted attack and refuses a hopeless one.

## P8-05: Diplomacy planner

- [x] Done
- **Depends on:** P8-01, P6-08, P6-09
- **Files:** `server/internal/bots`
- **Do:** Value treaties, answer offers, form coalitions against a leader, and court minor nations.
- **Verify:** It rejects unfair deals in a fixture set and accepts fair ones.

## P8-06: Four difficulty levels

- [x] Done
- **Depends on:** P8-03, P8-04, P8-05, P8-02
- **Files:** `server/internal/bots`, `content/balance`
- **Do:** Set decision interval, planning depth and quality per level, with no bonuses.
- **Verify:** Over 100 matches each, a higher level beats the next lower one at least 65 percent of the time.

## P8-07: Personality by nation

- [x] Done
- **Depends on:** P8-06
- **Files:** `content/nations`
- **Do:** Historical leanings such as trade, expansion or caution.
- **Verify:** Leanings show in measured choices while strength stays within 3 points.

## P8-08: Balance suite

- [ ] Done
- **Depends on:** P8-06, P7-09
- **Files:** `tests/balance`, `Makefile`
- **Do:** Batch matches that report win rate by nation and by path, and test the rapid-expansion rule.
- **Verify:** Uncontrolled expansion scores below measured growth; no path wins over 45 percent.

## P8-09: Caretaker

- [x] Done
- **Depends on:** P8-06, P7-05
- **Files:** `server/internal/bots`
- **Do:** Take over after 72 hours within the limits in gameplay.md, and hand back at once.
- **Verify:** It never declares war or cedes land in 50 runs.

## P8-10: Tutorial match

- [ ] Done
- **Depends on:** P8-06, P4-12, P5-11
- **Files:** `web/src/features/tutorial`, `content/events`
- **Do:** A short guided match covering food, trade, defence and governance.
- **Verify:** A new player finishes without outside help in a hallway test with five people. The script and the table for it are in [reviews](../reviews/tutorial-hallway-test.md).
