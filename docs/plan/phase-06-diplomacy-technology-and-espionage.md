# Phase 6: Diplomacy, technology and espionage

Negotiation and knowledge as real ways to win.

**Phase is done when:** A player gains a minor nation and gunpowder without fighting.

## P6-01: Relations and reputation

- [x] Done
- **Depends on:** P2-05
- **Files:** `server/internal/sim/diplomacy`
- **Do:** Pairwise relations, public reputation, drift, and a list of causes shown to players.
- **Verify:** Tests for each cause, limits and drift.

## P6-02: Treaty engine

- [x] Done
- **Depends on:** P6-01, P4-02, P2-15
- **Files:** `server/internal/sim/diplomacy`, `server/internal/sim/state`, `proto`
- **Do:** Propose, counter, accept, expire and break bundles that execute all terms or none.
- **Verify:** If one term cannot be met, nothing changes.

## P6-03: Trade, embassy and embargo terms

- [x] Done
- **Depends on:** P6-02, P4-11
- **Files:** `server/internal/sim/diplomacy`
- **Do:** Connect these agreements to market rules and to the information an embassy gives.
- **Verify:** Tariff and matching results change as specified; embassy data is rounded.

## P6-04: Pacts, alliances and calls to war

- [x] Done
- **Depends on:** P6-02, P5-10
- **Files:** `server/internal/sim/diplomacy`
- **Do:** Notice periods, passage, calls to arms and penalties for refusing.
- **Verify:** Scenario with a four-nation chain of obligations.

## P6-05: Shared vision

- [x] Done
- **Depends on:** P6-04, P3-04
- **Files:** `server/internal/sim/vision`
- **Do:** Share allied vision while the treaty holds and stop at once when it ends.
- **Verify:** Non-interference test passes for former allies after the break.

## P6-06: Vassals and annexation

- [ ] Done
- **Depends on:** P6-04, P4-09
- **Files:** `server/internal/sim/diplomacy`
- **Do:** Tribute, protection, the 72-hour wait, consent to annex, and release.
- **Verify:** A forced annexation is refused; an agreed one transfers everything once.

## P6-07: Loans and subsidies

- [x] Done
- **Depends on:** P6-02, P4-09
- **Files:** `server/internal/sim/diplomacy`
- **Do:** Scheduled payments, default, and bailout from insolvency.
- **Verify:** Default lowers reputation; a bailout clears insolvency.

## P6-08: Peace conferences

- [ ] Done
- **Depends on:** P5-10, P6-02
- **Files:** `server/internal/sim/diplomacy`
- **Do:** War contribution, demands with cost, and a timed settlement.
- **Verify:** Demands beyond contribution are rejected; a timeout gives the documented default.

## P6-09: Minor nations

- [ ] Done
- **Depends on:** P6-01, P4-05
- **Files:** `server/internal/sim/diplomacy`
- **Do:** Simple behaviour, trade, courting, joining and defending.
- **Verify:** A subsidised minor nation joins the best suitor at the threshold.

## P6-10: Congress

- [ ] Done
- **Depends on:** P6-04
- **Files:** `server/internal/sim/diplomacy`
- **Do:** Scheduled votes with resolutions and enforcement.
- **Verify:** Vote weights and ties match the rule; the result takes effect next tick.

## P6-11: Technology data

- [x] Done
- **Depends on:** P0-05, P4-01, P5-01, P9-01
- **Files:** `content/techs`, `content/balance`
- **Do:** About 60 technologies with sources, earliest year, prerequisites, effects and value, plus the common, regional and head start lists.
- **Verify:** The graph has no cycles, every nation has exactly one exclusive head start, nothing known at the start dates after 1500, and starting packages differ by at most 5 percent in value.

## P6-12: Research and diffusion

- [x] Done
- **Depends on:** P6-11, P4-09
- **Files:** `server/internal/sim/tech`
- **Do:** Research queue, earliest year, calendar-scaled cost, contact discount and treaty transfer.
- **Verify:** No technology unlocks before its year by any route; discount stops at 50 percent; cost scales for 7, 14 and 30 day matches.

## P6-13: Espionage

- [x] Done
- **Depends on:** P6-12, P3-04
- **Files:** `server/internal/sim/espionage`
- **Do:** Spy missions, success chance, capture and counter-spying.
- **Verify:** Measured rates match shown chances over 10,000 trials; results reveal nothing beyond the mission.

## P6-14: Diplomacy screens and chat

- [ ] Done
- **Depends on:** P6-02, P6-04, P3-08
- **Files:** `web/src/features/diplomacy`, `server/internal/match`
- **Do:** Relations, treaty builder, proposals, and rate-limited text chat with mute.
- **Verify:** End-to-end counter-offer between two browsers; script in chat shows as text.

## P6-15: Technology and spy screens

- [x] Done
- **Depends on:** P6-12, P6-13, P3-08
- **Files:** `web/src/features/technology`
- **Do:** Tree with known sources and cost breakdown, and mission planning.
- **Verify:** Component tests for locked, discounted, stolen and complete.
