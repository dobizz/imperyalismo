import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import {
  type EconomyDeltaSchema,
  type EspionageDeltaSchema,
  FlowReason,
  type MarketDeltaSchema,
  type ObligationsSchema,
  OrderKind,
  RuleAnswer,
  RuleOutcome,
  SpyMission,
  Stance,
  SupplyStage,
  type TechnologyDeltaSchema,
  Terrain,
  TreatyTermKind,
  UnitBranch,
  UnitEnd,
  type UnitMoveSchema,
  ViewDeltaSchema,
  ViewSnapshotSchema,
  type WarfareSchema,
} from "./gen/imperyalismo/v1/server_pb";
import { snapshot } from "./testSocket";
import {
  applyDelta,
  type Economy,
  type Espionage,
  flowKey,
  fromSnapshot,
  type Market,
  type Technology,
  ViewError,
} from "./view";

const start = () => {
  const message = snapshot();
  if (message?.case !== "viewSnapshot") throw new Error("not a snapshot");
  return fromSnapshot(create(ViewSnapshotSchema, message.value));
};
const delta = (changes: MessageInitShape<typeof ViewDeltaSchema>) =>
  create(ViewDeltaSchema, { tick: 11, ...changes });

test("a snapshot gives every part of the view", () => {
  const view = start();
  expect(view.tick).toBe(10);
  expect(view.nation).toBe("ming");
  expect(view.hexes).toHaveLength(150);
  expect(view.hexes[0]?.[0]).toEqual({
    terrain: Terrain.PLAINS,
    province: "a",
    visible: true,
    lastSeenTick: 0,
    owner: "ming",
    occupier: "",
  });
  expect(view.hexes[0]?.[2]).toMatchObject({ terrain: Terrain.OCEAN, lastSeenTick: 5 });
  expect(view.hexes[0]?.[3]).toBeUndefined();
  expect([...view.towns]).toEqual([0]);
  expect(view.units.get(7n)).toEqual({ id: 7n, column: 0, row: 0, owner: "ming", type: "militia" });
  expect(view.lastSeen.get(1)).toEqual([{ column: 1, row: 0, owner: "mali", type: "cavalry" }]);
});

test("a delta changes hexes, which lose what was last seen on them", () => {
  const before = start();
  const after = applyDelta(
    before,
    delta({ changedHexes: [{ stretches: [1, 1], visible: true, owner: "mali" }] }),
  );
  expect(after.hexes[0]?.[1]).toMatchObject({
    province: "b",
    visible: true,
    lastSeenTick: 0,
    owner: "mali",
  });
  expect(after.lastSeen.size).toBe(0);
  expect(after.hexes[0]?.[0]).toBe(before.hexes[0]?.[0]);
  expect(after.hexes[1]).toBe(before.hexes[1]);
  expect(after.towns).toBe(before.towns);
  expect(after.units).toBe(before.units);
  // The old view is as it was.
  expect(before.hexes[0]?.[1]?.visible).toBe(false);
  expect(before.lastSeen.size).toBe(1);
});

test("a change without an owner keeps it, and an empty one takes it away", () => {
  const before = start();
  const kept = applyDelta(
    before,
    delta({ changedHexes: [{ stretches: [0, 1], lastSeenTick: 9 }] }),
  );
  expect(kept.hexes[0]?.[0]).toMatchObject({ owner: "ming", visible: false, lastSeenTick: 9 });
  const gone = applyDelta(before, delta({ changedHexes: [{ stretches: [0, 1], owner: "" }] }));
  expect(gone.hexes[0]?.[0]?.owner).toBe("");
});

test("stretches skip and may go on into the next row", () => {
  const wide = applyDelta(
    start(),
    delta({
      newHexes: [
        { column: 359, row: 0, province: "c", terrain: [Terrain.COAST] },
        { column: 0, row: 1, province: "c", terrain: [Terrain.COAST] },
      ],
    }),
  );
  const after = applyDelta(
    wide,
    delta({ changedHexes: [{ stretches: [0, 1, 358, 2], visible: true }] }),
  );
  expect(after.hexes[0]?.[359]?.visible).toBe(true);
  expect(after.hexes[1]?.[0]?.visible).toBe(true);
});

test("a delta adds hexes, towns, sightings and units", () => {
  const before = start();
  const after = applyDelta(
    before,
    delta({
      newHexes: [{ column: 5, row: 2, province: "c", visible: true, terrain: [Terrain.DESERT] }],
      newTowns: [{ column: 5, row: 2 }],
      lastSeenUnits: [
        { column: 1, row: 0, owner: "mali", type: "militia" },
        { column: 1, row: 0, owner: "mali", type: "militia" },
      ],
      units: [{ id: 2n ** 63n, column: 5, row: 2, owner: "mali", type: "militia" }],
    }),
  );
  expect(after.tick).toBe(11);
  expect(after.hexes[2]?.[5]?.terrain).toBe(Terrain.DESERT);
  expect([...after.towns]).toEqual([0, 725]);
  expect(after.lastSeen.get(1)).toHaveLength(3);
  expect(after.units.get(2n ** 63n)?.column).toBe(5);
  expect(after.units.get(7n)).toBe(before.units.get(7n));
});

test("units are removed, then moved, then added or replaced", () => {
  const two = applyDelta(
    start(),
    delta({ units: [{ id: 8n, column: 1, row: 0, owner: "mali", type: "militia" }] }),
  );
  const after = applyDelta(
    two,
    delta({
      removedUnits: [7n],
      movedUnits: [{ id: 8n, column: 2, row: 0 }],
      units: [{ id: 8n, column: 2, row: 0, owner: "ming", type: "militia" }],
    }),
  );
  expect([...after.units.values()]).toEqual([
    { id: 8n, column: 2, row: 0, owner: "ming", type: "militia" },
  ]);
  const moved = applyDelta(two, delta({ movedUnits: [{ id: 8n, column: 2, row: 0 }] }));
  expect(moved.units.get(8n)).toMatchObject({ column: 2, owner: "mali" });
  expect(moved.hexes).toBe(two.hexes);
});

test("an empty delta changes only the tick", () => {
  const before = start();
  const after = applyDelta(before, delta({ tick: 12 }));
  expect(after).toEqual({ ...before, tick: 12 });
  for (const part of [
    "hexes",
    "towns",
    "units",
    "lastSeen",
    "economy",
    "market",
    "technology",
    "espionage",
    "embassies",
    "contracts",
    "blockades",
    "warfare",
    "occupations",
    "obligations",
    "peaceTalks",
    "relations",
    "minorNations",
    "vassals",
    "annexed",
    "congress",
    "scoreboard",
    "historicalEvents",
    "treaties",
  ] as const) {
    expect(after[part]).toBe(before[part]);
  }
});

const { EXTRACTION, TAXATION } = FlowReason;

const rich = () =>
  fromSnapshot(
    create(ViewSnapshotSchema, {
      economy: {
        finances: { money: 5n },
        stock: [
          { good: "coal", amount: 1n },
          { good: "wool", amount: 2n },
        ],
        flows: [
          { good: "", reason: TAXATION, gained: 1n },
          { good: "coal", reason: EXTRACTION, gained: 2n },
        ],
        provinces: [{ province: "a", slots: 8 }, { province: "b" }],
      },
    }),
  );
const economyDelta = (economy: MessageInitShape<typeof EconomyDeltaSchema>) => delta({ economy });

test("a snapshot may have the economy of the nation", () => {
  expect(start().economy).toBeNull();
  const { economy } = rich();
  expect(economy?.finances.money).toBe(5n);
  expect(economy && [...economy.stock]).toEqual([
    ["coal", 1n],
    ["wool", 2n],
  ]);
  expect(economy?.flows.get(flowKey({ good: "", reason: TAXATION }))?.gained).toBe(1n);
  expect(economy?.provinces.get("a")?.slots).toBe(8);
  const sent = create(ViewSnapshotSchema, {
    economy: {
      finances: {},
      governance: { overextensionPercent: 7 },
      provinces: [{ province: "a", unrest: 3 }],
    },
  });
  expect(fromSnapshot(sent).economy?.governance?.overextensionPercent).toBe(7);
  expect(fromSnapshot(sent).economy?.provinces.get("a")?.unrest).toBe(3);
  expect(() => fromSnapshot(create(ViewSnapshotSchema, { economy: {} }))).toThrow(ViewError);
});

test("a delta changes parts of the economy, and the others stay the same objects", () => {
  const before = rich();
  const old = before.economy as Economy;
  const paid = applyDelta(before, economyDelta({ finances: { money: 4n } })).economy as Economy;
  expect(paid.finances.money).toBe(4n);
  expect([paid.stock, paid.flows, paid.provinces]).toEqual([old.stock, old.flows, old.provinces]);
  expect(paid.stock === old.stock && paid.flows === old.flows).toBe(true);
  expect(paid.provinces).toBe(old.provinces);
  expect(paid.transport).toBeUndefined();

  const carried = applyDelta(before, economyDelta({ transport: { land: 40n, landUsed: 5n } }));
  expect(carried.economy?.transport?.landUsed).toBe(5n);
  expect(applyDelta(carried, economyDelta({})).economy?.transport).toBe(carried.economy?.transport);

  expect(paid.governance).toBeUndefined();
  const stretched = applyDelta(before, economyDelta({ governance: { load: 120, capacity: 100 } }));
  expect(stretched.economy?.governance?.load).toBe(120);
  const kept = applyDelta(stretched, economyDelta({}));
  expect(kept.economy?.governance).toBe(stretched.economy?.governance);

  const after = applyDelta(
    before,
    economyDelta({
      stock: [{ good: "coal" }, { good: "tea", amount: 3n }],
      flows: [
        { good: "", reason: TAXATION },
        { good: "coal", reason: EXTRACTION, lost: 9n },
      ],
      provinces: [{ province: "c", slots: 7 }],
      lostProvinces: ["b"],
    }),
  ).economy as Economy;
  expect([...after.stock.keys()]).toEqual(["wool", "tea"]);
  expect([...after.flows.values()].map(({ good, lost }) => [good, lost])).toEqual([["coal", 9n]]);
  expect([...after.provinces.keys()]).toEqual(["a", "c"]);
  expect(after.provinces.get("a")).toBe(old.provinces.get("a"));
  expect(after.finances).toBe(old.finances);
  expect([...old.stock.keys()]).toEqual(["coal", "wool"]);
  expect(applyDelta(before, delta({})).economy).toBe(old);
});

test.each<[string, MessageInitShape<typeof EconomyDeltaSchema>]>([
  ["a good", { stock: [{ good: "tea" }] }],
  ["a flow", { flows: [{ good: "tea", reason: TAXATION }] }],
  ["a province", { lostProvinces: ["c"] }],
])("refuses to take %s out of an economy that does not have it", (_, changes) => {
  expect(() => applyDelta(rich(), economyDelta(changes))).toThrow(ViewError);
});

test("refuses a change of an economy that is not there", () => {
  expect(() => applyDelta(start(), economyDelta({}))).toThrow(ViewError);
});

const trading = () =>
  fromSnapshot(
    create(ViewSnapshotSchema, {
      market: {
        offers: [{ id: 1n, nation: "ming", good: "silk", quantity: 5n }],
        ownOffers: [
          { id: 2n, good: "wool", quantity: 3n, partners: ["ming"] },
          { id: 3n, good: "coal", quantity: 1n },
        ],
        cargo: [{ good: "silk", amount: 2n, partner: "ming", arrivalTick: 600 }],
        partners: [{ nation: "ming", tariff: 10 }, { nation: "venice" }],
        prices: [
          { good: "silk", hourTick: 0, price: 7n, quantity: 1n },
          { good: "silk", hourTick: 18_000, price: 8n, quantity: 1n },
        ],
        raids: [
          { number: 1, good: "tea", amount: 1n, lost: true, raider: "mali" },
          { number: 2, good: "tea", amount: 2n },
        ],
      },
    }),
  );
const marketDelta = (market: MessageInitShape<typeof MarketDeltaSchema>) => delta({ market });

test("a delta changes parts of the market, and the others stay the same objects", () => {
  expect(start().market).toBeNull();
  const before = trading();
  const old = before.market as Market;
  expect(applyDelta(before, marketDelta({})).market).toEqual(old);
  expect(applyDelta(before, delta({})).market).toBe(old);

  const closed = applyDelta(before, marketDelta({ partners: [{ nation: "ming", embargo: true }] }));
  expect(closed.market?.partners.get("ming")?.embargo).toBe(true);
  expect(closed.market?.partners.get("venice")).toBe(old.partners.get("venice"));
  expect(closed.market?.offers).toBe(old.offers);
  expect(closed.market?.ownOffers).toBe(old.ownOffers);
  expect(closed.market?.cargo).toBe(old.cargo);
  expect(closed.market?.prices).toBe(old.prices);
  expect(closed.market?.raids).toBe(old.raids);

  const after = applyDelta(
    before,
    marketDelta({
      removedOffers: [1n, 2n],
      offers: [{ id: 4n, good: "tea", quantity: 6n }],
      ownOffers: [{ id: 3n, good: "coal", quantity: 9n }],
      cargo: [
        { good: "silk", partner: "ming", arrivalTick: 600 },
        { good: "silk", partner: "ming", arrivalTick: 900, amount: 4n },
      ],
      prices: [
        { good: "silk", hourTick: 0 },
        { good: "silk", hourTick: 18_000, price: 9n, quantity: 2n },
      ],
      removedRaids: [1],
      raids: [{ number: 3, good: "coal", amount: 3n }],
    }),
  ).market as Market;
  expect([...after.offers.keys()]).toEqual([4n]);
  expect([...after.ownOffers.values()].map(({ id, quantity }) => [id, quantity])).toEqual([
    [3n, 9n],
  ]);
  expect([...after.cargo.values()].map(({ arrivalTick }) => arrivalTick)).toEqual([900]);
  expect([...after.prices.values()].map(({ price }) => price)).toEqual([9n]);
  expect([...after.raids.values()].map(({ amount }) => amount)).toEqual([2n, 3n]);
  expect(old.offers.size + old.ownOffers.size).toBe(3);
});

test.each<[string, MessageInitShape<typeof MarketDeltaSchema>]>([
  ["an offer", { removedOffers: [9n] }],
  ["cargo", { cargo: [{ good: "tea", partner: "ming", arrivalTick: 600 }] }],
  ["a price", { prices: [{ good: "tea" }] }],
  ["a raid", { removedRaids: [9] }],
])("refuses to take %s out of a market that does not have it", (_, changes) => {
  expect(() => applyDelta(trading(), marketDelta(changes))).toThrow(ViewError);
});

test("refuses a change of a market that is not there", () => {
  expect(() => applyDelta(start(), marketDelta({}))).toThrow(ViewError);
});

const unit = { id: 9n, column: 0, row: 0, owner: "ming", type: "militia" };

test.each<[string, MessageInitShape<typeof ViewDeltaSchema>]>([
  ["a change of an unexplored hex", { changedHexes: [{ stretches: [5, 1] }] }],
  ["a stretch without a length", { changedHexes: [{ stretches: [0] }] }],
  ["a stretch beyond the map", { changedHexes: [{ stretches: [54_000, 1] }] }],
  ["a hex that is new twice", { newHexes: [{ column: 0, row: 0, terrain: [Terrain.PLAINS] }] }],
  ["a row beyond the map", { newHexes: [{ column: 0, row: 150, terrain: [Terrain.PLAINS] }] }],
  [
    "a run beyond its row",
    { newHexes: [{ column: 359, row: 1, terrain: [Terrain.PLAINS, Terrain.PLAINS] }] },
  ],
  ["a town on an unknown hex", { newTowns: [{ column: 9, row: 9 }] }],
  ["a sighting beyond the map", { lastSeenUnits: [{ column: 360, row: 0 }] }],
  ["a unit on an unknown hex", { units: [{ ...unit, row: 9 }] }],
  ["an unknown unit that is removed", { removedUnits: [1n] }],
  ["an unknown unit that moves", { movedUnits: [{ id: 1n, column: 1, row: 0 }] }],
  ["a move to an unknown hex", { movedUnits: [{ id: 7n, column: 9, row: 9 }] }],
])("refuses %s, and leaves the view as it was", (_, changes) => {
  const before = start();
  const whole = structuredClone(before);
  // Something that would apply comes first, so that half a delta would show.
  const mixed = { changedHexes: [{ stretches: [0, 1], lastSeenTick: 3 }], ...changes };
  expect(() => applyDelta(before, delta(mixed))).toThrow(ViewError);
  expect(before).toEqual(whole);
});

test("follows the step and route of a unit", () => {
  const step = (column: number, fromTick: number) => ({
    column,
    row: 0,
    fromTick,
    toTick: fromTick + 5,
  });
  const marching = applyDelta(
    start(),
    delta({
      movedUnits: [{ id: 7n, column: 0, row: 0, step: step(1, 11), route: { hexes: [1, 2] } }],
    }),
  );
  expect(marching.units.get(7n)).toMatchObject({ step: step(1, 11), route: [1, 2] });

  // The route that is not sent loses the hex that the unit has reached.
  const next = applyDelta(
    marching,
    delta({ movedUnits: [{ id: 7n, column: 1, row: 0, step: step(2, 16) }] }),
  );
  expect(next.units.get(7n)).toMatchObject({ column: 1, step: step(2, 16), route: [2] });
  // Or stays as it is while the unit has not moved.
  const faster = applyDelta(
    next,
    delta({ movedUnits: [{ id: 7n, column: 1, row: 0, step: step(2, 17) }] }),
  );
  expect(faster.units.get(7n)?.route).toEqual([2]);
  const stopped = applyDelta(
    faster,
    delta({ movedUnits: [{ id: 7n, column: 1, row: 0, route: {} }] }),
  );
  expect(stopped.units.get(7n)).not.toHaveProperty("route");
  expect(stopped.units.get(7n)).not.toHaveProperty("step");

  const whole = fromSnapshot(
    create(ViewSnapshotSchema, {
      nation: "ming",
      hexes: [{ column: 0, row: 0, terrain: [1] }],
      units: [{ id: 1n, owner: "ming", type: "militia", step: step(1, 3), route: { hexes: [1] } }],
    }),
  );
  expect(whole.units.get(1n)).toMatchObject({ step: step(1, 3), route: [1] });
});

test("keeps the order and stance of a unit until they change", () => {
  const move = (change: MessageInitShape<typeof UnitMoveSchema>) =>
    delta({ movedUnits: [{ id: 7n, column: 0, row: 0, ...change }] });
  const patrol = { kind: OrderKind.PATROL, hexes: [0, 2], target: 0n };
  const patrolling = applyDelta(start(), move({ order: patrol, stance: Stance.HOLD }));
  expect(patrolling.units.get(7n)).toMatchObject({ order: patrol, stance: Stance.HOLD });
  // What is not sent stays.
  const later = applyDelta(patrolling, move({}));
  expect(later.units.get(7n)).toMatchObject({ order: patrol, stance: Stance.HOLD });
  // An empty order takes the order away, but not the stance.
  const idle = applyDelta(later, move({ order: {} }));
  expect(idle.units.get(7n)).not.toHaveProperty("order");
  expect(idle.units.get(7n)?.stance).toBe(Stance.HOLD);

  const attack = { kind: OrderKind.ATTACK, hexes: [], target: 9n };
  const whole = fromSnapshot(
    create(ViewSnapshotSchema, {
      nation: "ming",
      hexes: [{ column: 0, row: 0, terrain: [1] }],
      units: [{ id: 1n, owner: "ming", type: "militia", order: attack, stance: Stance.AGGRESSIVE }],
    }),
  );
  expect(whole.units.get(1n)).toMatchObject({ order: attack, stance: Stance.AGGRESSIVE });
});

test("keeps the strength and morale of a unit until they change", () => {
  const whole = fromSnapshot(
    create(ViewSnapshotSchema, {
      nation: "ming",
      hexes: [{ column: 0, row: 0, terrain: [1] }],
      units: [
        { id: 1n, owner: "ming", type: "pikemen", strength: 9500, morale: 940 },
        { id: 2n, owner: "france", type: "pikemen", strength: 4 },
      ],
    }),
  );
  expect(whole.units.get(1n)).toMatchObject({ strength: 9500, morale: 940 });
  expect(whole.units.get(2n)).toMatchObject({ strength: 4 });
  expect(whole.units.get(2n)).not.toHaveProperty("morale");

  const move = (view: typeof whole, change: MessageInitShape<typeof UnitMoveSchema>) =>
    applyDelta(view, delta({ movedUnits: [{ column: 0, row: 0, ...change }] }));
  const same = move(whole, { id: 1n });
  expect(same.units.get(1n)).toMatchObject({ strength: 9500, morale: 940 });
  const beaten = move(move(same, { id: 1n, strength: 12, morale: 0 }), { id: 2n, strength: 3 });
  expect(beaten.units.get(1n)).toMatchObject({ strength: 12, morale: 0 });
  expect(beaten.units.get(2n)).toMatchObject({ strength: 3 });
  expect(beaten.units.get(2n)).not.toHaveProperty("morale");
});

test("keeps that a unit is routed until the server says that it has rallied", () => {
  const whole = fromSnapshot(
    create(ViewSnapshotSchema, {
      nation: "ming",
      hexes: [{ column: 0, row: 0, terrain: [1] }],
      units: [
        { id: 1n, owner: "ming", type: "pikemen", routed: true },
        { id: 2n, owner: "ming", type: "pikemen" },
      ],
    }),
  );
  expect(whole.units.get(1n)?.routed).toBe(true);
  expect(whole.units.get(2n)).not.toHaveProperty("routed");

  const move = (view: typeof whole, change: MessageInitShape<typeof UnitMoveSchema>) =>
    applyDelta(view, delta({ movedUnits: [{ column: 0, row: 0, ...change }] }));
  const same = move(whole, { id: 1n });
  expect(same.units.get(1n)?.routed).toBe(true);
  expect(move(same, { id: 2n, routed: true }).units.get(2n)?.routed).toBe(true);
  expect(move(same, { id: 1n, routed: false }).units.get(1n)).not.toHaveProperty("routed");
});

test("keeps the supply stage until the server says that the unit is supplied", () => {
  const whole = fromSnapshot(
    create(ViewSnapshotSchema, {
      nation: "ming",
      hexes: [{ column: 0, row: 0, terrain: [1] }],
      units: [
        { id: 1n, owner: "ming", type: "pikemen", supply: SupplyStage.RATIONS },
        { id: 2n, owner: "ming", type: "pikemen" },
      ],
    }),
  );
  expect(whole.units.get(1n)?.supply).toBe(SupplyStage.RATIONS);
  expect(whole.units.get(2n)).not.toHaveProperty("supply");

  const move = (view: typeof whole, change: MessageInitShape<typeof UnitMoveSchema>) =>
    applyDelta(view, delta({ movedUnits: [{ column: 0, row: 0, ...change }] }));
  const same = move(whole, { id: 1n });
  expect(same.units.get(1n)?.supply).toBe(SupplyStage.RATIONS);
  const worse = move(same, { id: 1n, supply: SupplyStage.STARVING });
  expect(worse.units.get(1n)?.supply).toBe(SupplyStage.STARVING);
  const fed = move(worse, { id: 1n, supply: SupplyStage.UNSPECIFIED });
  expect(fed.units.get(1n)).not.toHaveProperty("supply");
});

test("keeps which ship a unit is aboard until it goes ashore", () => {
  const whole = fromSnapshot(
    create(ViewSnapshotSchema, {
      nation: "ming",
      hexes: [{ column: 0, row: 0, terrain: [1] }],
      units: [
        { id: 1n, owner: "ming", type: "pikemen", aboard: 9n },
        { id: 2n, owner: "ming", type: "pikemen" },
      ],
    }),
  );
  expect(whole.units.get(1n)?.aboard).toBe(9n);
  expect(whole.units.get(2n)).not.toHaveProperty("aboard");

  const move = (view: typeof whole, change: MessageInitShape<typeof UnitMoveSchema>) =>
    applyDelta(view, delta({ movedUnits: [{ column: 0, row: 0, ...change }] }));
  const same = move(whole, { id: 1n });
  expect(same.units.get(1n)?.aboard).toBe(9n);
  expect(move(same, { id: 2n, aboard: 9n }).units.get(2n)?.aboard).toBe(9n);
  expect(move(same, { id: 1n, aboard: 0n }).units.get(1n)).not.toHaveProperty("aboard");
});

const learned = () =>
  fromSnapshot(
    create(ViewSnapshotSchema, {
      technology: {
        known: ["weaving"],
        queue: [{ technology: "gunpowder", done: 3 }],
        unknown: [{ technology: "gunpowder", money: 9n, done: 3 }, { technology: "porcelain" }],
        needed: 202,
      },
    }),
  );
const technologyDelta = (technology: MessageInitShape<typeof TechnologyDeltaSchema>) =>
  delta({ technology });

test("a snapshot may have the technology of the nation", () => {
  expect(start().technology).toBeNull();
  const { technology } = learned();
  expect(technology?.known).toEqual(new Set(["weaving"]));
  expect(technology?.queue[0]?.done).toBe(3);
  expect(technology?.unknown.get("gunpowder")?.money).toBe(9n);
  expect(technology?.needed).toBe(202);
});

test("a delta changes parts of the technology, and the others stay the same objects", () => {
  const before = learned();
  const old = before.technology as Technology;
  expect(applyDelta(before, delta({})).technology).toBe(old);

  const cheaper = applyDelta(
    before,
    technologyDelta({ unknown: [{ technology: "porcelain", discountPercent: 10 }] }),
  ).technology as Technology;
  expect(cheaper.unknown.get("porcelain")?.discountPercent).toBe(10);
  expect(cheaper.unknown.get("gunpowder")).toBe(old.unknown.get("gunpowder"));
  expect(cheaper.known).toBe(old.known);
  expect(cheaper.queue).toBe(old.queue);

  const done = applyDelta(before, technologyDelta({ learned: ["gunpowder"], queue: {} }))
    .technology as Technology;
  expect([...done.known]).toEqual(["weaving", "gunpowder"]);
  expect(done.queue).toEqual([]);
  expect([...done.unknown.keys()]).toEqual(["porcelain"]);
  expect(done.needed).toBe(202);
  // The old view is as it was.
  expect(old.known.size).toBe(1);
  expect(old.unknown.size).toBe(2);
});

test("refuses a change of technology that does not fit", () => {
  expect(() => applyDelta(start(), technologyDelta({}))).toThrow(ViewError);
  expect(() => applyDelta(learned(), technologyDelta({ learned: ["weaving"] }))).toThrow(ViewError);
});

const spying = () =>
  fromSnapshot(
    create(ViewSnapshotSchema, {
      espionage: {
        spies: [
          { id: 1, skill: 1 },
          { id: 3, skill: 2, mission: SpyMission.COUNTER_SPY },
        ],
        missions: [{ mission: SpyMission.SCOUT, price: 50_000n, minutes: 30 }],
        recruitPrice: 200_000n,
        mostSpies: 4,
        reports: [{ number: 7 }, { number: 8 }],
      },
    }),
  );
const espionageDelta = (espionage: MessageInitShape<typeof EspionageDeltaSchema>) =>
  delta({ espionage });

test("a snapshot may have the spies of the nation", () => {
  expect(start().espionage).toBeNull();
  const { espionage } = spying();
  expect(espionage?.spies.get(3)?.mission).toBe(SpyMission.COUNTER_SPY);
  expect([...(espionage?.reports.keys() ?? [])]).toEqual([7, 8]);
  expect(espionage?.missions[0]?.minutes).toBe(30);
  expect(espionage?.recruitPrice).toBe(200_000n);
  expect(espionage?.mostSpies).toBe(4);
});

test("a delta changes parts of the espionage, and the others stay the same objects", () => {
  const before = spying();
  const old = before.espionage as Espionage;
  expect(applyDelta(before, delta({})).espionage).toBe(old);

  const sent = applyDelta(
    before,
    espionageDelta({ spies: [{ id: 1, mission: SpyMission.SCOUT, province: "a" }] }),
  ).espionage as Espionage;
  expect(sent.spies.get(1)?.province).toBe("a");
  expect(sent.spies.get(3)).toBe(old.spies.get(3));
  expect(sent.reports).toBe(old.reports);
  expect(sent.missions).toBe(old.missions);

  const caught = applyDelta(
    before,
    espionageDelta({ removedSpies: [1], reports: [{ number: 9 }], removedReports: [7] }),
  ).espionage as Espionage;
  expect([...caught.spies.keys()]).toEqual([3]);
  expect([...caught.reports.keys()]).toEqual([8, 9]);
  expect(caught.mostSpies).toBe(4);
  // The old view is as it was.
  expect(old.spies.size).toBe(2);
  expect(old.reports.size).toBe(2);
});

test("refuses a change of espionage that does not fit", () => {
  expect(() => applyDelta(start(), espionageDelta({}))).toThrow(ViewError);
  expect(() => applyDelta(spying(), espionageDelta({ removedSpies: [2] }))).toThrow(ViewError);
});

test("a snapshot may have embassies, and a delta changes and removes them", () => {
  expect(start().embassies.size).toBe(0);
  const before = fromSnapshot(
    create(ViewSnapshotSchema, {
      embassies: [
        { nation: "mali", tick: 5, money: 100_000n },
        { nation: "venice", tick: 5 },
      ],
    }),
  );
  expect(before.embassies.get("mali")?.money).toBe(100_000n);
  expect(applyDelta(before, delta({})).embassies).toBe(before.embassies);

  const after = applyDelta(
    before,
    delta({
      embassies: {
        embassies: [{ nation: "mali", tick: 6, money: 200_000n }],
        removed: ["venice"],
      },
    }),
  );
  expect([...after.embassies.keys()]).toEqual(["mali"]);
  expect(after.embassies.get("mali")?.tick).toBe(6);
  expect(before.embassies.size).toBe(2);
  expect(() => applyDelta(after, delta({ embassies: { removed: ["venice"] } }))).toThrow(ViewError);
});

test("a snapshot may have contracts, and a delta changes and removes them", () => {
  expect(start().contracts.size).toBe(0);
  const before = fromSnapshot(
    create(ViewSnapshotSchema, {
      contracts: [
        { nation: "mali", number: 1, term: 0, left: 100n },
        { nation: "mali", number: 1, term: 1, left: 7n },
      ],
    }),
  );
  expect(before.contracts.get("mali 1 0")?.left).toBe(100n);
  expect(applyDelta(before, delta({})).contracts).toBe(before.contracts);

  const after = applyDelta(
    before,
    delta({
      contracts: {
        contracts: [{ nation: "mali", number: 1, term: 0, left: 50n }],
        removed: [{ nation: "mali", number: 1, term: 1 }],
      },
    }),
  );
  expect([...after.contracts.keys()]).toEqual(["mali 1 0"]);
  expect(after.contracts.get("mali 1 0")?.left).toBe(50n);
  expect(before.contracts.size).toBe(2);
  const gone = delta({ contracts: { removed: [{ nation: "mali", number: 1, term: 1 }] } });
  expect(() => applyDelta(after, gone)).toThrow(ViewError);
});

test("a hex says who occupies its town, until a change says otherwise", () => {
  const before = fromSnapshot(
    create(ViewSnapshotSchema, {
      hexes: [{ column: 0, row: 0, terrain: [Terrain.PLAINS], owner: "ming", occupier: "mali" }],
    }),
  );
  expect(before.hexes[0]?.[0]?.occupier).toBe("mali");
  const kept = applyDelta(before, delta({ changedHexes: [{ stretches: [0, 1] }] }));
  expect(kept.hexes[0]?.[0]?.occupier).toBe("mali");
  const freed = applyDelta(before, delta({ changedHexes: [{ stretches: [0, 1], occupier: "" }] }));
  expect(freed.hexes[0]?.[0]).toMatchObject({ owner: "ming", occupier: "" });
});

test("a snapshot may have sieges, and a delta changes and removes them", () => {
  const siege = { province: "paris", besieger: "england", progress: 5, needed: 600, pace: 100 };
  const before = fromSnapshot(
    create(ViewSnapshotSchema, { sieges: [siege, { ...siege, besieger: "mali" }] }),
  );
  expect(before.sieges.get("paris england")?.progress).toBe(5);
  expect(applyDelta(before, delta({})).sieges).toBe(before.sieges);
  const after = applyDelta(
    before,
    delta({
      sieges: {
        sieges: [{ ...siege, progress: 6 }],
        removed: [{ province: "paris", besieger: "mali" }],
      },
    }),
  );
  expect([...after.sieges.keys()]).toEqual(["paris england"]);
  expect(after.sieges.get("paris england")?.progress).toBe(6);
  expect(before.sieges.size).toBe(2);
  expect(() =>
    applyDelta(after, delta({ sieges: { removed: [{ province: "paris", besieger: "mali" }] } })),
  ).toThrow(ViewError);
});

test("a snapshot may have standing orders, and a delta replaces them", () => {
  expect(start().standingOrders).toBeNull();
  const reserves = [{ good: "", amount: 5n }];
  const rules = [{ rule: 1, on: true }];
  const before = fromSnapshot(create(ViewSnapshotSchema, { standingOrders: { reserves, rules } }));
  expect(before.standingOrders?.rules).toHaveLength(1);
  expect(applyDelta(before, delta({})).standingOrders).toBe(before.standingOrders);
  const after = applyDelta(before, delta({ standingOrders: {} }));
  expect(after.standingOrders?.rules).toHaveLength(0);
  expect(after.standingOrders?.reserves).toHaveLength(0);
  expect(before.standingOrders?.reserves[0]?.amount).toBe(5n);
});

test("rules that trade and build keep their terms and the open offer", () => {
  const buy = { good: "wool", quantity: 5000n, price: 300n, stock: 20000n };
  const steps = [{ building: "mine", good: "gold", count: 2 }];
  const rules = [
    { rule: 1, on: true, offer: 77n, kind: { case: "buy" as const, value: buy } },
    { rule: 2, on: true, kind: { case: "sell" as const, value: buy } },
    { rule: 3, on: true, kind: { case: "build" as const, value: { province: "paris", steps } } },
  ];
  const before = fromSnapshot(create(ViewSnapshotSchema, { standingOrders: { rules } }));
  expect(before.standingOrders?.rules).toMatchObject(rules);
  const closed = [{ rule: 1, on: true, kind: { case: "buy" as const, value: buy } }];
  const after = applyDelta(before, delta({ standingOrders: { rules: closed } }));
  expect(after.standingOrders?.rules).toMatchObject([{ ...closed[0], offer: 0n }]);
});

test("rules about units keep their terms and outcomes", () => {
  const land = { units: { case: "branch" as const, value: UnitBranch.LAND } };
  const paris = { units: { case: "province" as const, value: "paris" } };
  const recruit = { unit: "pikemen", count: 6 };
  const rules = [
    {
      rule: 1,
      on: true,
      outcome: RuleOutcome.NO_UNIT,
      kind: {
        case: "recruit" as const,
        value: { ...recruit, place: { case: "borders" as const, value: true } },
      },
    },
    {
      rule: 2,
      on: true,
      kind: {
        case: "recruit" as const,
        value: { ...recruit, place: { case: "province" as const, value: "paris" } },
      },
    },
    {
      rule: 3,
      on: false,
      kind: { case: "stance" as const, value: { scope: land, stance: Stance.HOLD } },
    },
    {
      rule: 4,
      on: true,
      outcome: RuleOutcome.NO_REFUGE,
      kind: { case: "fallBack" as const, value: { scope: paris, strengthPercent: 40 } },
    },
  ];
  const before = fromSnapshot(create(ViewSnapshotSchema, { standingOrders: { rules } }));
  expect(before.standingOrders?.rules).toMatchObject(rules);
  const after = applyDelta(before, delta({ standingOrders: { rules: rules.slice(3) } }));
  expect(after.standingOrders?.rules).toMatchObject(rules.slice(3));
});

test("rules that answer other nations keep their terms", () => {
  const rules = [
    {
      rule: 1,
      on: true,
      kind: {
        case: "answerProposals" as const,
        value: {
          nation: "mali",
          answer: RuleAnswer.ACCEPT,
          relation: -20,
          terms: [TreatyTermKind.EMBASSY, TreatyTermKind.PEACE],
        },
      },
    },
    {
      rule: 2,
      on: true,
      kind: {
        case: "answerCalls" as const,
        value: { nation: "", answer: RuleAnswer.LEAVE, relation: 50, attacked: true },
      },
    },
  ];
  const before = fromSnapshot(create(ViewSnapshotSchema, { standingOrders: { rules } }));
  expect(before.standingOrders?.rules).toMatchObject(rules);
  const after = applyDelta(before, delta({ standingOrders: { rules: rules.slice(1) } }));
  expect(after.standingOrders?.rules).toMatchObject(rules.slice(1));
});

test("the wars come in a snapshot, and a delta replaces or clears them", () => {
  const war = { aggressor: "england", defender: "mali", sinceTick: 7, withCause: true };
  const before = fromSnapshot(create(ViewSnapshotSchema, { warfare: { wars: [war] } }));
  expect(before.warfare?.wars[0]?.defender).toBe("mali");
  expect(fromSnapshot(create(ViewSnapshotSchema)).warfare).toBeNull();
  for (const [sent, field] of [
    [{ truces: [{ nation: "mali", untilTick: 9 }] }, "truces"],
    [{ causes: ["mali"] }, "causes"],
    [{ wars: [war] }, "wars"],
  ] satisfies [MessageInitShape<typeof WarfareSchema>, "truces" | "causes" | "wars"][]) {
    expect(applyDelta(before, delta({ warfare: sent })).warfare?.[field]).toHaveLength(1);
  }
  expect(applyDelta(before, delta({ warfare: {} })).warfare).toBeNull();
});

test("pacts, notices and calls come in a snapshot, and a delta replaces or clears them", () => {
  const pact = { nation: "mali", noticeTicks: 9 };
  const before = fromSnapshot(create(ViewSnapshotSchema, { obligations: { pacts: [pact] } }));
  expect(before.obligations?.pacts[0]?.nation).toBe("mali");
  expect(fromSnapshot(create(ViewSnapshotSchema)).obligations).toBeNull();
  for (const [sent, field] of [
    [{ pacts: [pact] }, "pacts"],
    [{ notices: [{ nation: "mali", startTick: 9 }] }, "notices"],
    [{ calls: [{ nation: "mali", enemy: "england" }] }, "calls"],
  ] satisfies [MessageInitShape<typeof ObligationsSchema>, "pacts" | "notices" | "calls"][]) {
    expect(applyDelta(before, delta({ obligations: sent })).obligations?.[field]).toHaveLength(1);
  }
  expect(applyDelta(before, delta({ obligations: {} })).obligations).toBeNull();
});

test("points and conferences come in a snapshot, and a delta replaces or clears them", () => {
  const points = [{ nation: "mali", own: 10, openTick: 9 }];
  const before = fromSnapshot(create(ViewSnapshotSchema, { peaceTalks: { points } }));
  expect(before.peaceTalks?.points[0]?.own).toBe(10);
  expect(fromSnapshot(create(ViewSnapshotSchema)).peaceTalks).toBeNull();
  const conferences = [{ nation: "mali", endTick: 90 }];
  const after = applyDelta(before, delta({ peaceTalks: { points, conferences } }));
  expect(after.peaceTalks?.conferences).toHaveLength(1);
  expect(applyDelta(after, delta({ peaceTalks: {} })).peaceTalks).toBeNull();
});

test("a snapshot may have occupations, and a delta changes and removes them", () => {
  const paris = { province: "paris", nation: "england", occupying: false, transferTick: 100 };
  const before = fromSnapshot(
    create(ViewSnapshotSchema, { occupations: [paris, { ...paris, province: "timbuktu" }] }),
  );
  expect(before.occupations.get("paris")?.transferTick).toBe(100);
  const after = applyDelta(
    before,
    delta({
      occupations: { occupations: [{ ...paris, transferTick: 200 }], removed: ["timbuktu"] },
    }),
  );
  expect([...after.occupations.keys()]).toEqual(["paris"]);
  expect(after.occupations.get("paris")?.transferTick).toBe(200);
  expect(before.occupations.size).toBe(2);
  expect(() => applyDelta(after, delta({ occupations: { removed: ["timbuktu"] } }))).toThrow(
    ViewError,
  );
});

test("a siege fades while its progress falls, and no longer when nothing is said about it", () => {
  const siege = { province: "paris", besieger: "england", progress: 5, needed: 600, pace: 0 };
  const other = { ...siege, besieger: "mali", pace: 100 };
  const before = fromSnapshot(create(ViewSnapshotSchema, { sieges: [siege, other] }));
  const falls = applyDelta(before, delta({ sieges: { sieges: [{ ...siege, progress: 3 }] } }));
  expect(falls.sieges.get("paris england")).toMatchObject({ progress: 3, fading: true });
  expect(falls.sieges.get("paris mali")).toBe(before.sieges.get("paris mali"));
  const holds = applyDelta(falls, delta({}));
  expect(holds.sieges.get("paris england")).toMatchObject({ progress: 3, fading: false });
  const third = applyDelta(
    before,
    delta({ sieges: { sieges: [{ ...siege, besieger: "korea" }] } }),
  );
  expect(third.sieges.get("paris korea")?.fading).toBeUndefined();
  const gone = delta({ sieges: { removed: [{ province: "paris", besieger: "england" }] } });
  expect([...applyDelta(falls, gone).sieges.keys()]).toEqual(["paris mali"]);
});

test("keeps the full strength of a unit and what it lacks until they change", () => {
  const unit = { id: 8n, owner: "ming", type: "archers", strength: 900, fullStrength: 1100 };
  const before = applyDelta(start(), delta({ units: [{ ...unit, lacksGoods: true }] }));
  expect(before.units.get(8n)).toMatchObject({ fullStrength: 1100, lacksGoods: true });
  const move = (changes: MessageInitShape<typeof UnitMoveSchema>) =>
    applyDelta(before, delta({ movedUnits: [{ id: 8n, ...changes }] })).units.get(8n);
  expect(move({})).toMatchObject({ fullStrength: 1100, lacksGoods: true });
  expect(move({ fullStrength: 1200 })?.fullStrength).toBe(1200);
  expect(move({ lacksGoods: false })).not.toHaveProperty("lacksGoods");
});

test("the reach of supply comes in a snapshot, and a delta replaces it", () => {
  expect(start().supplyReach).toBeNull();
  const before = fromSnapshot(
    create(ViewSnapshotSchema, { supplyReach: { land: [3, 2], sea: [9, 1] } }),
  );
  expect(before.supplyReach?.land).toEqual([3, 2]);
  expect(applyDelta(before, delta({})).supplyReach).toBe(before.supplyReach);
  const after = applyDelta(before, delta({ supplyReach: { land: [4, 1] } }));
  expect(after.supplyReach).toMatchObject({ land: [4, 1], sea: [] });
});

test("what units take is the same until the server says otherwise", () => {
  const before = fromSnapshot(
    create(ViewSnapshotSchema, { economy: { finances: {}, unitTerms: [{ unit: "archers" }] } }),
  );
  const terms = before.economy?.unitTerms;
  expect(terms).toHaveLength(1);
  expect(applyDelta(before, delta({ economy: {} })).economy?.unitTerms).toBe(terms);
  const more = { economy: { unitTerms: [{ unit: "archers" }, { unit: "junks" }] } };
  expect(applyDelta(before, delta(more)).economy?.unitTerms).toHaveLength(2);
});

test("relations change one by one, and treaties all together", () => {
  const before = fromSnapshot(
    create(ViewSnapshotSchema, {
      relations: [
        { nation: "ming", reputation: 70 },
        { nation: "mali", relation: 5, reputation: 60 },
      ],
      treaties: { treaties: [{ nation: "mali", number: 1 }] },
    }),
  );
  expect(before.treaties).toMatchObject([{ nation: "mali", number: 1 }]);
  const after = applyDelta(
    before,
    delta({
      relations: [{ nation: "mali", relation: -5, reputation: 40 }],
      treaties: { treaties: [{ nation: "mali", number: 2, signed: true }] },
    }),
  );
  expect(after.relations.get("mali")).toMatchObject({ relation: -5, reputation: 40 });
  expect(after.relations.get("ming")).toBe(before.relations.get("ming"));
  expect(after.treaties).toMatchObject([{ number: 2, signed: true }]);
  expect(applyDelta(after, delta({ treaties: {} })).treaties).toEqual([]);
});

test("a delta replaces the vassals and the annexed nations", () => {
  const mali = { nation: "mali", overlord: "france", sinceTick: 5, annexableTick: 9 };
  const before = fromSnapshot(create(ViewSnapshotSchema, { vassalages: { vassals: [mali] } }));
  expect(before.vassals.get("mali")).toMatchObject(mali);
  expect(before.annexed.size).toBe(0);
  const gone = { nation: "mali", by: "france", tick: 10, vassalSinceTick: 5 };
  const after = applyDelta(before, delta({ vassalages: { annexed: [gone] } }));
  expect(after.vassals.size).toBe(0);
  expect(after.annexed.get("mali")).toMatchObject(gone);
});

test("a delta replaces the blockades, also with none", () => {
  const graz = { province: "graz", blockader: "mali" };
  const before = fromSnapshot(create(ViewSnapshotSchema, { blockades: { blockades: [graz] } }));
  expect(before.blockades).toMatchObject([graz]);
  expect(applyDelta(before, delta({})).blockades).toBe(before.blockades);
  expect(applyDelta(before, delta({ blockades: {} })).blockades).toEqual([]);
});

test("a delta replaces the Congress", () => {
  expect(fromSnapshot(create(ViewSnapshotSchema)).congress).toBeNull();
  const before = fromSnapshot(
    create(ViewSnapshotSchema, { congress: { session: 1, favour: false } }),
  );
  expect(before.congress).toMatchObject({ session: 1, favour: false });
  expect(applyDelta(before, delta({})).congress).toBe(before.congress);
  const after = applyDelta(before, delta({ congress: { session: 2 } }));
  expect(after.congress).toMatchObject({ session: 2 });
  expect(after.congress?.favour).toBeUndefined();
});

test("a delta replaces the standings", () => {
  expect(fromSnapshot(create(ViewSnapshotSchema)).scoreboard).toBeNull();
  const nations = [{ nation: "mali", economy: 1 }, { nation: "ming" }];
  const before = fromSnapshot(create(ViewSnapshotSchema, { scoreboard: { tick: 5, nations } }));
  expect(before.scoreboard).toMatchObject({ tick: 5, nations });
  expect(applyDelta(before, delta({})).scoreboard).toBe(before.scoreboard);
  const seasons = [{ number: 1, tick: 4, places: [{ place: 1, nation: "mali" }] }];
  const after = applyDelta(
    before,
    delta({ scoreboard: { tick: 6, nations: [nations[1] ?? {}], seasons } }),
  );
  expect(after.scoreboard).toMatchObject({ tick: 6, nations: [nations[1]], seasons });
  expect(after.scoreboard?.nations).toHaveLength(1);
});

test("a delta replaces the historical events", () => {
  expect(fromSnapshot(create(ViewSnapshotSchema)).historicalEvents).toBeNull();
  const happened = [{ event: "plague", tick: 5 }];
  const questions = [{ event: "plague", choices: ["flee", "stay"], deadlineTick: 9 }];
  const before = fromSnapshot(
    create(ViewSnapshotSchema, { historicalEvents: { happened, questions } }),
  );
  expect(before.historicalEvents).toMatchObject({ happened, questions });
  expect(applyDelta(before, delta({})).historicalEvents).toBe(before.historicalEvents);
  const answered = { happened: [{ event: "plague", tick: 5, choice: "stay" }] };
  const after = applyDelta(before, delta({ historicalEvents: answered })).historicalEvents;
  expect(after).toMatchObject(answered);
  expect(after?.questions).toEqual([]);
});

test("minor nations change one by one", () => {
  const before = fromSnapshot(
    create(ViewSnapshotSchema, { minorNations: [{ nation: "brunei" }, { nation: "kilwa" }] }),
  );
  const change = delta({ minorNations: [{ nation: "kilwa", favour: 4, change: 4 }] });
  const after = applyDelta(before, change);
  expect(after.minorNations.get("kilwa")).toMatchObject({ favour: 4, change: 4 });
  expect(after.minorNations.get("brunei")).toBe(before.minorNations.get("brunei"));
});

test("a view has the strikes and losses of the last message only", () => {
  const first = start();
  expect([first.strikes.size, first.lostUnits.size]).toEqual([0, 0]);
  const second = applyDelta(
    first,
    delta({
      strikes: [{ unit: 7n, target: 8n }],
      lostUnits: [{ unit: 9n, reason: UnitEnd.STARVED }],
    }),
  );
  expect([...second.strikes]).toEqual([[7n, 8n]]);
  expect([...second.lostUnits]).toEqual([[9n, UnitEnd.STARVED]]);
  const third = applyDelta(second, delta({ tick: 12 }));
  expect(third.strikes).toBe(first.strikes);
  expect(third.lostUnits).toBe(first.lostUnits);
});

test("nations that have lost are added and never go", () => {
  const before = fromSnapshot(
    create(ViewSnapshotSchema, { eliminated: [{ nation: "kilwa", tick: 5 }] }),
  );
  expect(applyDelta(before, delta({})).eliminated).toBe(before.eliminated);
  const after = applyDelta(before, delta({ eliminated: [{ nation: "mali", tick: 9 }] }));
  expect([...after.eliminated].map(([nation, { tick }]) => [nation, tick])).toEqual([
    ["kilwa", 5],
    ["mali", 9],
  ]);
});
