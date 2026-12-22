# Phase 3: Live map and fog of war

A player sees and moves units on the real map in real time, and receives nothing hidden.

**Phase is done when:** Two browsers move units on one map, and the non-interference test passes.

## P3-01: Vision levels

- [ ] Done
- **Depends on:** P2-04
- **Files:** `server/internal/sim/vision`
- **Do:** Compute unexplored, explored and visible per nation, updating only what changed.
- **Verify:** Incremental results equal a full recomputation on 1,000 random moves.

## P3-02: View builder

- [ ] Done
- **Depends on:** P3-01, P0-04
- **Files:** `server/internal/sim/vision`
- **Do:** Build a per-nation snapshot from an explicit allow-list, with last-seen state for explored hexes.
- **Verify:** A reflection test fails when a world field has no recorded decision to send or withhold.

## P3-03: Per-viewer entity IDs

- [ ] Done
- **Depends on:** P3-02
- **Files:** `server/internal/sim/vision`
- **Do:** Give each viewer random IDs, renewed when a foreign unit re-enters vision, and translate incoming ones.
- **Verify:** IDs of two viewers never match, and a unit seen again has a new ID.

## P3-04: View deltas

- [ ] Done
- **Depends on:** P3-02, P3-03
- **Files:** `server/internal/sim/vision`
- **Do:** Produce changes since the last acknowledged view with sequence numbers.
- **Verify:** Applying random deltas always equals a fresh snapshot.

## P3-05: Non-interference test

- [ ] Done
- **Depends on:** P3-04, P2-07
- **Files:** `server/internal/sim/vision`
- **Do:** Implement the key test from anti-cheat.md for views, command results and notices.
- **Verify:** It passes on 500 random world pairs and fails when a leak is planted on purpose.

## P3-06: Game socket

- [ ] Done
- **Depends on:** P2-09, P3-04, P1-03
- **Files:** `server/internal/gateway`
- **Do:** Single-use tickets, origin check, hello, heartbeat, snapshots and deltas, and slow client handling.
- **Verify:** Tests cover reused ticket, foreign origin, reconnect, and a stalled client that does not delay ticks.

## P3-07: Rate limits

- [ ] Done
- **Depends on:** P3-06
- **Files:** `server/internal/gateway`
- **Do:** Token bucket per seat, maximum message size, and disconnect after repeated malformed input.
- **Verify:** A flood from one client leaves another client's latency unchanged.

## P3-08: Client network store

- [ ] Done
- **Depends on:** P0-04, P3-06
- **Files:** `web/src/net`
- **Do:** Connect, apply deltas, detect gaps, reconnect with backoff, and track pending commands.
- **Verify:** Unit tests with a fake socket cover a gap, reconnect and rejected command.

## P3-09: Phaser in React

- [ ] Done
- **Depends on:** P0-07
- **Files:** `web/src/game`, `web/package.json`
- **Do:** Mount Phaser 4 from React with clean start and stop and a typed event bridge.
- **Verify:** Mounting and unmounting 20 times leaves one canvas at most and no console errors.

## P3-10: World map data

- [ ] Done
- **Depends on:** P0-05, P2-03
- **Files:** `content/map`, `tools/mapgen`
- **Do:** Convert public-domain Natural Earth data into terrain and provinces with period names.
- **Verify:** A validator finds every land hex in one connected province or island group, and all start towns on land.

## P3-11: Hex map rendering

- [ ] Done
- **Depends on:** P3-09, P3-10
- **Files:** `web/src/game`
- **Do:** Draw the wrapped map with pan, zoom, limits, a minimap and only visible tiles.
- **Verify:** 60 fps while panning on a mid-range laptop; screenshot test across the wrap edge.

## P3-12: Fog and interpolation

- [ ] Done
- **Depends on:** P3-11, P3-08
- **Files:** `web/src/game`
- **Do:** Draw three fog levels and faded last-seen objects, and interpolate units between ticks.
- **Verify:** Screenshot tests for each level; movement is smooth with 150 ms of added jitter.

## P3-13: Placeholder asset set

- [ ] Done
- **Depends on:** P3-09
- **Files:** `web/public/assets`
- **Do:** Create the basic visuals and sounds from world-and-history.md with a manifest and license list.
- **Verify:** A test fails if a file has no license entry or a logical name has no file.

## P3-14: Selection and movement

- [ ] Done
- **Depends on:** P3-12, P2-13, P3-13
- **Files:** `web/src/game`, `server/internal/sim/military`
- **Do:** Click, box select, control groups, and move and stop commands with path preview.
- **Verify:** End-to-end test moves a unit in one browser and sees it only from a nation with vision.

## P3-15: Sound playback

- [ ] Done
- **Depends on:** P3-13
- **Files:** `web/src/game`
- **Do:** Play music and effects by logical name with volume, mute and browser autoplay handling.
- **Verify:** Tests cover mute saved across reloads and no sound for events that are not visible.
