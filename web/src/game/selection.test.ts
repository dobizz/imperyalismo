import { expect, test } from "vitest";
import type { Unit, View } from "../net/view";
import {
  choose,
  MOST_PREVIEWS,
  type Movement,
  parts,
  previewWays,
  prune,
  routesOf,
} from "./selection";
import { hexIndex } from "./worldMap";

const unit = (id: bigint, column: number, more: Partial<Unit> = {}): Unit => ({
  ...{ id, column, row: 0, owner: "ming", type: "militia" },
  ...more,
});

/** A view of one row of plains with water from column 30 on. */
function view(...units: Unit[]): View {
  const row = Array.from({ length: 360 }, (_, column) => ({
    ...{
      terrain: column < 30 ? 1 : 11,
      province: "p",
      visible: true,
      lastSeenTick: 0,
      owner: "",
      occupier: "",
    },
  }));
  return {
    ...{ tick: 1, nation: "ming", hexes: [row], towns: new Set(), lastSeen: new Map() },
    units: new Map(units.map((one) => [one.id, one])),
    economy: null,
    market: null,
    technology: null,
    espionage: null,
    embassies: new Map(),
    contracts: new Map(),
    sieges: new Map(),
    blockades: [],
    warfare: null,
    occupations: new Map(),
    standingOrders: null,
    supplyReach: null,
    obligations: null,
    peaceTalks: null,
    relations: new Map(),
    minorNations: new Map(),
    vassals: new Map(),
    annexed: new Map(),
    eliminated: new Map(),
    congress: null,
    scoreboard: null,
    historicalEvents: null,
    treaties: [],
    strikes: new Map(),
    lostUnits: new Map(),
  };
}

/** Only the known plains can be walked, so that no search floods the unknown. */
const movement: Movement = {
  landCosts: [0, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 0, 0],
  seaCosts: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 100, 100],
  ships: new Set(["junks"]),
  unitsPerOrder: 400,
  waypointsPerOrder: 8,
};

test("keeps the own units that are still there", () => {
  const now = view(unit(1n, 0), unit(2n, 0, { owner: "mali" }));
  const all = new Set([1n]);
  expect(prune(all, now)).toBe(all);
  expect([...prune(new Set([1n, 2n, 3n]), now)]).toEqual([1n]);
});

test("adds to a selection or takes its place", () => {
  expect([...choose(new Set([1n]), [2n], true)]).toEqual([1n, 2n]);
  expect([...choose(new Set([1n]), [2n], false)]).toEqual([2n]);
});

test("splits a list into the parts that one order takes", () => {
  expect(parts([1, 2, 3, 4, 5], 2)).toEqual([[1, 2], [3, 4], [5]]);
  expect(parts([], 2)).toEqual([]);
});

test("gives each route once, from the hex of its unit", () => {
  const route = [hexIndex(1, 0), hexIndex(2, 0)];
  const now = view(unit(1n, 0, { route }), unit(2n, 0, { route }), unit(3n, 5));
  expect(routesOf(now, new Set([1n, 2n, 3n, 4n]))).toEqual([[0, ...route]]);
});

test("shows the way of units on land and at sea, one for those that stand together", () => {
  const now = view(unit(1n, 0), unit(2n, 0), unit(3n, 32, { type: "junks" }));
  const ids = new Set([1n, 2n, 3n, 4n]);
  expect(previewWays(now, ids, hexIndex(2, 0), movement)).toEqual({
    ways: [[0, 1, 2]],
    blocked: false,
  });
  expect(previewWays(now, ids, hexIndex(31, 0), movement)).toEqual({
    ways: [[32, 31]],
    blocked: false,
  });
  expect(previewWays(now, new Set([1n]), hexIndex(31, 0), movement)).toEqual({
    ways: [],
    blocked: true,
  });
  expect(previewWays(now, new Set(), 1, movement)).toEqual({ ways: [], blocked: false });
  // A hex in a row that the view does not have is unknown.
  expect(previewWays(now, new Set([1n]), hexIndex(0, 1), movement).blocked).toBe(true);
});

test("works out only so many ways", () => {
  const army = Array.from({ length: MOST_PREVIEWS + 3 }, (_, i) => unit(BigInt(i + 1), i));
  const ids = new Set(army.map(({ id }) => id));
  expect(previewWays(view(...army), ids, hexIndex(20, 0), movement).ways).toHaveLength(
    MOST_PREVIEWS,
  );
});
