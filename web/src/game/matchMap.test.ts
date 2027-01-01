import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import {
  Terrain,
  UnitEnd,
  ViewDeltaSchema,
  ViewSnapshotSchema,
} from "../net/gen/imperyalismo/v1/server_pb";
import type { MatchState } from "../net/matchStore";
import { applyDelta, fromSnapshot, type View } from "../net/view";
import type { FightEvent } from "./fights";
import type { SeenUnits } from "./mapSource";
import { MatchMap } from "./matchMap";
import { type SentSnapshot, type SentUnit, sentHexes } from "./testView";
import {
  hexIndex,
  type KnownMap,
  MAP_COLUMNS,
  NO_OWNER,
  NO_PROVINCE,
  TERRAINS,
  UNKNOWN,
} from "./worldMap";

const names = [
  { name: "Manila", row: 10, col: 10 },
  { name: "Cebu", row: 12, col: 11 },
];

beforeEach(() => {
  vi.stubGlobal("fetch", async () => Response.json({ "map.world": "world.json", towns: names }));
});
afterEach(() => vi.unstubAllGlobals());

/** Rows 10 to 12 from column 10: two hexes of ours, one of theirs, and the sea. */
const hexes = sentHexes(({ column, row }) =>
  row < 10 || row > 12 || column < 10 || column > 13
    ? undefined
    : column === 13
      ? { terrain: Terrain.OCEAN, province: "bay", visible: false }
      : {
          terrain: Terrain.PLAINS,
          province: column === 12 ? "theirs" : "ours",
          visible: row < 12,
          owner: column === 12 ? "mali" : "ming",
        },
);

function viewOf(changes: SentSnapshot = {}): View {
  const sent = { tick: 1, nation: "ming", hexes, ...changes };
  return fromSnapshot(create(ViewSnapshotSchema, sent));
}

const scout: SentUnit = { id: 7n, column: 10, row: 10, owner: "ming", type: "pikemen" };

/** A map that follows a store whose state a test sets. */
async function follow(first: Partial<MatchState> = {}) {
  let state: MatchState = {
    ...{
      connection: { phase: "live" },
      view: null,
      stale: false,
      pending: [],
      chat: null,
      report: null,
      over: null,
    },
    ...first,
  };
  const listeners = new Set<() => void>();
  const map = new MatchMap({
    getState: () => state,
    subscribe: (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  });
  map.setSeats([
    { seat_no: 1, nation: "mali" },
    { seat_no: 2, nation: "ming" },
    { seat_no: 3, nation: null },
  ]);
  const drawing = {
    showMap: vi.fn<(map: KnownMap) => void>(),
    showUnits: vi.fn<(units: SeenUnits) => void>(),
    showFights: vi.fn<(events: readonly FightEvent[]) => void>(),
    holdUnits: vi.fn(),
  };
  const controller = new AbortController();
  await map.source(drawing, controller.signal);
  const set = (changes: Partial<MatchState>) => {
    state = { ...state, ...changes };
    for (const listener of listeners) {
      listener();
    }
  };
  const shown = () => drawing.showMap.mock.lastCall?.[0] as KnownMap;
  return { ...drawing, controller, listeners, set, shown };
}

test("the terrains of the server and of the map are the same numbers", () => {
  for (const [i, name] of TERRAINS.entries()) {
    expect(Terrain[i]).toBe(name === "unknown" ? "UNSPECIFIED" : name.toUpperCase());
  }
});

test("nothing is shown before the first view, and then only what it says", async () => {
  const { showMap, showUnits, holdUnits, shown, set } = await follow();
  expect(showMap).not.toHaveBeenCalled();
  expect(holdUnits).not.toHaveBeenCalled();
  set({ view: viewOf({ units: [scout] }) });
  const { terrain, province, owner, visible } = shown();
  const known = [...terrain.keys()].filter((index) => terrain[index] !== UNKNOWN);
  expect(known).toHaveLength(12);

  const [ours, theirs, sea] = [hexIndex(10, 10), hexIndex(12, 12), hexIndex(13, 10)];
  expect(TERRAINS[terrain[sea] ?? 0]).toBe("ocean");
  expect([owner[ours], owner[theirs], owner[sea], owner[0]]).toEqual([2, 1, NO_OWNER, NO_OWNER]);
  expect([visible[ours], visible[theirs], visible[0]]).toEqual([1, 0, 0]);
  expect(province[ours]).not.toBe(province[theirs]);
  expect([province[sea], province[0]]).toEqual([NO_PROVINCE, NO_PROVINCE]);

  const units = showUnits.mock.lastCall?.[0];
  expect(units).toMatchObject({ tick: 1, nation: "ming", fresh: true });
  expect(units?.units.size).toBe(1);
  // Nations that no seat plays have numbers of their own.
  expect(["", "mali", "bengal", "siam", "bengal"].map((key) => units?.ownerNumber(key))).toEqual([
    0, 1, 17, 18, 17,
  ]);
});

test("only a change of the land makes a new map", async () => {
  const before = viewOf({ units: [scout] });
  const { showMap, showUnits, shown, set } = await follow({ view: before });
  const first = shown();
  const moved = create(ViewDeltaSchema, {
    tick: 2,
    movedUnits: [{ id: 7n, column: 11, row: 10 }],
  });
  const second = applyDelta(before, moved);
  set({ view: second });
  expect(showMap).toHaveBeenCalledTimes(1);
  expect(showUnits.mock.lastCall?.[0]).toMatchObject({ tick: 2, fresh: false });
  // Something else in the store has changed, such as the pending commands.
  set({ pending: [] });
  expect(showUnits).toHaveBeenCalledTimes(2);

  const taken = create(ViewDeltaSchema, {
    tick: 3,
    changedHexes: [{ stretches: [10 * MAP_COLUMNS + 10, 1], visible: false, owner: "mali" }],
  });
  set({ view: applyDelta(second, taken) });
  expect(showMap).toHaveBeenCalledTimes(2);
  const index = hexIndex(10, 10);
  expect([shown().owner[index], shown().visible[index]]).toEqual([1, 0]);
  // The map that was shown before is as it was.
  expect([first.owner[index], first.visible[index]]).toEqual([2, 1]);
  expect(shown().towns).toBe(first.towns);
});

test("a view that knows less than the last one leaves nothing of it", async () => {
  const { shown, set } = await follow({ view: viewOf() });
  set({ view: viewOf({ tick: 2, hexes: sentHexes(() => undefined) }) });
  const { terrain, province, owner, visible } = shown();
  const index = hexIndex(10, 10);
  expect([terrain[index], province[index], owner[index], visible[index]]).toEqual([
    ...[UNKNOWN, NO_PROVINCE, NO_OWNER, 0],
  ]);
});

test("towns come from the view, and only their names from the file", async () => {
  const town = { column: 10, row: 10 };
  const before = viewOf({ towns: [town, { column: 12, row: 11 }] });
  const { shown, set } = await follow({ view: before });
  const { towns } = shown();
  expect(towns).toEqual([names[0], { name: "", row: 11, col: 12 }]);
  const found = create(ViewDeltaSchema, { tick: 2, newTowns: [{ column: 11, row: 12 }] });
  set({ view: applyDelta(before, found) });
  expect(shown().towns).toHaveLength(3);
  expect(shown().towns[1]).toBe(towns[1]);
  expect(shown().towns[2]).toEqual(names[1]);
});

test("units wait while the view is out of date, and the next ones are fresh", async () => {
  const view = viewOf({ units: [scout] });
  const { showUnits, holdUnits, showMap, set } = await follow({ view });
  set({ stale: true });
  set({ stale: true });
  expect(holdUnits).toHaveBeenCalledOnce();
  set({ view: viewOf({ units: [scout], tick: 60 }), stale: false });
  expect(showUnits.mock.lastCall?.[0]).toMatchObject({ tick: 60, fresh: true });
  // The store was closed, which forgets the view. What was drawn stays until another comes.
  set({ view: null });
  expect(holdUnits).toHaveBeenCalledTimes(2);
  expect(showMap).toHaveBeenCalledTimes(2);
});

test("tells what has happened to units between two views, but not over a lost connection", async () => {
  const pikes = { ...scout, strength: 9000, fullStrength: 9000 };
  const view = viewOf({ units: [pikes] });
  const { showUnits, showFights, set } = await follow({ view });
  const hit = (before: View, tick: number, strength: number) =>
    applyDelta(before, create(ViewDeltaSchema, { tick, movedUnits: [{ ...pikes, strength }] }));
  const second = hit(view, 2, 8000);
  set({ view: second });
  expect(showFights).toHaveBeenCalledExactlyOnceWith([{ kind: "damage", unit: 7n }]);
  // The units come first, so that a mark finds its unit where it is now.
  expect(showUnits.mock.invocationCallOrder[1]).toBeLessThan(
    showFights.mock.invocationCallOrder[0] as number,
  );
  set({ view: hit(second, 3, 8000) });
  set({ stale: true });
  set({ view: viewOf({ units: [{ ...pikes, strength: 100 }], tick: 60 }), stale: false });
  expect(showFights).toHaveBeenCalledOnce();
});

test("tells whom a unit of the player struck and that it fell, each with the view that says so", async () => {
  const pikes = { ...scout, strength: 9000, fullStrength: 9000 };
  const foe = { ...scout, id: 8n, owner: "mali", strength: 4 };
  const view = viewOf({ units: [pikes, foe] });
  const { showFights, set } = await follow({ view });
  const delta = (changes: MessageInitShape<typeof ViewDeltaSchema>) =>
    create(ViewDeltaSchema, changes);
  const second = applyDelta(view, delta({ tick: 5, strikes: [{ unit: 7n, target: 8n }] }));
  set({ view: second });
  const third = applyDelta(second, delta({ tick: 6 }));
  set({ view: third });
  expect(showFights.mock.calls).toEqual([
    [[expect.objectContaining({ kind: "attack", unit: 7n, target: 8n })]],
  ]);
  const { column, row } = scout;
  const lostUnits = [{ unit: 7n, reason: UnitEnd.FELL }];
  set({ view: applyDelta(third, delta({ tick: 10, removedUnits: [7n], lostUnits })) });
  expect(showFights).toHaveBeenLastCalledWith([{ kind: "loss", unit: 7n, at: { column, row } }]);
});

test("a map that starts while the connection is lost shows the last view, at a standstill", async () => {
  const { showMap, showUnits, holdUnits } = await follow({ view: viewOf(), stale: true });
  expect(showMap).toHaveBeenCalledOnce();
  expect(showUnits).toHaveBeenCalledOnce();
  expect(holdUnits).toHaveBeenCalledOnce();
});

test("the home is the town in the middle of the player's own, or a unit", async () => {
  const towns = [
    { column: 12, row: 10 },
    { column: 10, row: 10 },
    { column: 11, row: 11 },
    { column: 11, row: 12 },
  ];
  expect((await follow({ view: viewOf({ towns }) })).shown().home).toEqual({ col: 11, row: 11 });
  const units = [{ ...scout, owner: "mali", id: 1n }, scout];
  expect((await follow({ view: viewOf({ units }) })).shown().home).toEqual({ col: 10, row: 10 });
  expect((await follow({ view: viewOf() })).shown().home).toBeUndefined();
});

test("stops following when it is aborted, also while it still loads", async () => {
  const { controller, listeners } = await follow();
  expect(listeners.size).toBe(1);
  controller.abort();
  expect(listeners.size).toBe(0);

  const subscribe = vi.fn();
  const map = new MatchMap({ getState: vi.fn(), subscribe });
  const late = new AbortController();
  const loading = map.source({} as never, late.signal);
  late.abort();
  await loading;
  expect(subscribe).not.toHaveBeenCalled();
});
