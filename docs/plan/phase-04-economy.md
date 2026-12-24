# Phase 4: Economy

A working chain from land to goods to market, with real limits on growth.

**Phase is done when:** A nation can grow, trade, overexpand and go bankrupt, and no goods appear from nowhere.

## P4-01: Goods and recipes data

- [x] Done
- **Depends on:** P0-05
- **Files:** `content/goods`, `content/buildings`, `content/balance`
- **Do:** Write the goods, buildings and recipes in gameplay.md with costs.
- **Verify:** The validator proves each non-raw good is reachable from raw goods.

## P4-02: Ledger

- [x] Done
- **Depends on:** P2-04
- **Files:** `server/internal/sim/economy`
- **Do:** One function to move goods and money with a reason; named sources and sinks; conservation check.
- **Verify:** Property test: 100,000 random transfers conserve totals and never go below zero.

## P4-03: Deposit generation

- [x] Done
- **Depends on:** P4-01, P2-02, P3-10
- **Files:** `server/internal/sim/world`, `content/map`
- **Do:** Place deposits by regional weight, minimum and maximum, plus the start guarantees.
- **Verify:** Over 1,000 seeds, no good appears in a zero-weight region and every start is viable.

## P4-04: Prospecting

- [x] Done
- **Depends on:** P4-03, P3-02, P2-15
- **Files:** `server/internal/sim/economy`
- **Do:** Reveal minerals by prospecting, only to the nation that did it.
- **Verify:** Non-interference test still passes with different hidden deposits.

## P4-05: Production

- [x] Done
- **Depends on:** P4-02, P4-01, P2-15
- **Files:** `server/internal/sim/economy`
- **Do:** Run extraction and workshops each economy tick, limited by inputs, labour and capacity.
- **Verify:** Table tests for each recipe and for shortage of each input.

## P4-06: Transport

- [x] Done
- **Depends on:** P4-05
- **Files:** `server/internal/sim/economy`
- **Do:** Link provinces by road, river or port and share limited capacity by priority.
- **Verify:** Cutting a road or blockading a port stops exactly the goods that used it.

## P4-07: Population and food

- [x] Done
- **Depends on:** P4-05
- **Files:** `server/internal/sim/economy`
- **Do:** Eating, growth, hunger stages, and worker training.
- **Verify:** A scenario with no food goes through each stage at the stated time and recovers when fed.

## P4-08: Construction queue

- [x] Done
- **Depends on:** P4-02, P2-15
- **Files:** `server/internal/sim/economy`
- **Do:** Ordered queue per province with escrowed cost, time, cancel and refund.
- **Verify:** Cancelling returns the documented amount; a queue waits for resources and then continues.

## P4-09: Taxes, upkeep and solvency

- [x] Done
- **Depends on:** P4-02, P2-15
- **Files:** `server/internal/sim/economy`
- **Do:** Income, upkeep, credit, interest and the four solvency stages.
- **Verify:** Scenario test passes through each stage and out of insolvency by each exit that exists so far.

## P4-10: Governance and unrest

- [ ] Done
- **Depends on:** P4-09, P4-07
- **Files:** `server/internal/sim/economy`
- **Do:** Implement the load, capacity and overextension formulas, unrest and rebellion.
- **Verify:** Tests match every row of the table in gameplay.md.

## P4-11: World market

- [x] Done
- **Depends on:** P4-02, P4-06
- **Files:** `server/internal/sim/trade`
- **Do:** Offers with escrow, matching, tariffs, embargoes, and cargo that travels.
- **Verify:** Property test: goods and money are conserved, and results do not depend on arrival order within equal priority.

## P4-12: Economy screens

- [x] Done
- **Depends on:** P4-05, P4-08, P4-09, P3-08
- **Files:** `web/src/features/economy`
- **Do:** Stock, flows, production, workers, queue and budget, each showing why something is blocked.
- **Verify:** Component tests with fixtures; end-to-end test builds a farm and sees output rise.

## P4-13: Market screen

- [x] Done
- **Depends on:** P4-11, P3-08
- **Files:** `web/src/features/market`
- **Do:** Post, edit and cancel offers, price history and partner filters.
- **Verify:** End-to-end trade between two browsers.

## P4-14: Governance overlay

- [ ] Done
- **Depends on:** P4-10, P3-11
- **Files:** `web/src/features/governance`, `web/src/game`
- **Do:** Map overlay and a panel showing load by province and the effect of adding one.
- **Verify:** The predicted value equals the server value after annexing a test province.

## P4-15: Tariff and embargo screen

- [x] Done
- **Depends on:** P4-11, P4-13
- **Files:** `web/src/features/market`
- **Do:** A page of the market panel that shows and sets the tariff for each partner, closes and opens trade, shows when an embargo may change again, and lists the tariffs and embargoes of others against the player.
- **Verify:** Component tests for each setting and refusal; an end-to-end test sets a tariff and an embargo, and the other player's browser shows both.
