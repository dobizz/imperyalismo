import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import { Terrain, ViewDeltaSchema, ViewSnapshotSchema } from "./gen/imperyalismo/v1/server_pb";
import { snapshot } from "./testSocket";
import { applyDelta, fromSnapshot, ViewError } from "./view";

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
  for (const part of ["hexes", "towns", "units", "lastSeen"] as const) {
    expect(after[part]).toBe(before[part]);
  }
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
