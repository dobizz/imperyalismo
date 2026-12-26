# Phase 5: Military

Real-time armies and fleets that depend on supply and morale.

**Phase is done when:** Two players fight a land and sea war, take a town by siege, and retreat works.

## P5-01: Unit data

- [x] Done
- **Depends on:** P0-05, P4-01
- **Files:** `content/units`
- **Do:** Define each unit's cost, upkeep, speed, vision, strength, class and requirements.
- **Verify:** The validator checks costs use real goods and each class has a counter.

## P5-02: Recruitment and upkeep

- [x] Done
- **Depends on:** P5-01, P4-08, P4-09
- **Files:** `server/internal/sim/military`
- **Do:** Recruit from population and stock; charge upkeep; disband.
- **Verify:** Population and goods are conserved; unpaid units lose morale.

## P5-03: Movement orders

- [x] Done
- **Depends on:** P3-14, P5-01
- **Files:** `server/internal/sim/military`
- **Do:** Attack-move, patrol, guard, stances, formations, and stacking limits.
- **Verify:** Scenario tests for each order, including the target disappearing into fog.

## P5-04: Combat

- [x] Done
- **Depends on:** P5-03, P2-02
- **Files:** `server/internal/sim/military`
- **Do:** Resolve every 5 ticks using the factors in gameplay.md.
- **Verify:** Golden tests by matchup; 1,000 even fights stay within 47 to 53 percent.

## P5-05: Morale and retreat

- [x] Done
- **Depends on:** P5-04
- **Files:** `server/internal/sim/military`
- **Do:** Rout at zero morale and fall back to the nearest safe owned or allied town.
- **Verify:** Tests cover nearest town, blocked route, allied town and no town.

## P5-06: Supply

- [x] Done
- **Depends on:** P5-02, P4-06
- **Files:** `server/internal/sim/military`
- **Do:** Supply range, consumption, and staged penalties.
- **Verify:** An army beyond supply weakens on the documented schedule.

## P5-07: Forts and sieges

- [x] Done
- **Depends on:** P5-04, P5-06
- **Files:** `server/internal/sim/military`
- **Do:** Siege progress, minimum times, relief, surrender and occupation.
- **Verify:** No attacking force can finish faster than the minimum times.

## P5-08: Navy

- [x] Done
- **Depends on:** P5-04, P2-13
- **Files:** `server/internal/sim/military`
- **Do:** Sea movement, transport, naval combat and repair in port.
- **Verify:** Sinking a transport loses its passengers; ships cannot enter land.

## P5-09: Blockade and raiding

- [x] Done
- **Depends on:** P5-08, P4-11
- **Files:** `server/internal/sim/military`, `server/internal/sim/economy`
- **Do:** Block ports and capture cargo.
- **Verify:** Captured goods move to the raider with nothing created or lost.

## P5-10: War state and ownership

- [x] Done
- **Depends on:** P5-07
- **Files:** `server/internal/sim/military`, `server/internal/sim/diplomacy`
- **Do:** Track who is at war, occupation time, and transfer after 48 hours.
- **Verify:** Attacks without war are rejected; transfer happens at the exact tick.

## P5-11: Military interface

- [x] Done
- **Depends on:** P5-03, P5-05, P5-07, P3-14
- **Files:** `web/src/features/military`, `web/src/game`
- **Do:** Command bar, unit panel, stance, supply overlay, siege timer and battle alerts.
- **Verify:** End-to-end siege between two browsers in an accelerated test match.

## P5-12: Combat visuals and sound

- [ ] Done
- **Depends on:** P5-11, P3-15
- **Files:** `web/src/game`
- **Do:** Simple attack, damage and rout effects using placeholder assets.
- **Verify:** 200 units fighting on screen stay at 60 fps.

## P5-13: Move the capital

- [ ] Done
- **Depends on:** P5-10, P4-10
- **Files:** `server/internal/sim/economy`, `server/internal/sim/state`, `proto`, `web/src/features/economy`
- **Do:** A command that moves the capital to another own province for ducats and time, also after the old one was lost, and a button for it in the province panel. Transport, distance to the capital and trade routes follow the new one.
- **Verify:** The cost is charged once through the ledger; a province that is foreign, occupied or lost before the move ends is refused or cancels it; connections and administrative load are those of the new capital.
