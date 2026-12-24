import { expect, test } from "vitest";
import { province } from "../economy/testEconomy";
import {
  candidateAt,
  newHexLister,
  overlayAreas,
  ownProvinces,
  sameAreas,
  stepOf,
  townsOf,
} from "./model";
import { governedView, hexOf, sentProvinces } from "./testGovernance";

test("knows the towns, the own provinces and the others", () => {
  const view = governedView();
  const towns = townsOf(view);
  expect(towns.get("linz")).toBe(hexOf("linz"));
  expect(ownProvinces(view, towns).map((p) => [p.province, p.capital, p.load.base])).toEqual([
    ["vienna", true, 10],
    ["graz", false, 10],
  ]);
  // A province whose town is unknown cannot be placed.
  expect(ownProvinces(view, new Map())).toEqual([]);
  expect(ownProvinces({ ...view, economy: null }, towns)).toEqual([]);
  expect(candidateAt(view, hexOf("linz") + 1)).toBe("linz");
  expect(candidateAt(view, hexOf("graz"))).toBeUndefined();
  expect(candidateAt(view, 0)).toBeUndefined();
  expect(candidateAt(governedView({}, { towns: ["vienna"] }), hexOf("linz"))).toBeUndefined();
  // A town on a hex that is not explored is not placed.
  expect(townsOf({ ...view, towns: new Set([0]) }).size).toBe(0);
});

test.each([
  ["load", { loadBase: 10, loadPopulation: 9 }, 0],
  ["load", { loadBase: 10, loadPopulation: 10 }, 1],
  ["load", { loadBase: 10, loadDistance: 5, loadNew: 10, loadCulture: 5 }, 2],
  ["unrest", { unrest: 0 }, 0],
  ["unrest", { unrest: 49 }, 1],
  ["unrest", { unrest: 50 }, 2],
] as const)("puts %s %o at step %i", (measure, changes, step) => {
  const view = governedView({ provinces: [province(changes)] });
  const [first] = view.economy?.provinces.values() ?? [];
  expect(first && stepOf(measure, first)).toBe(step);
});

test("colours the own provinces by their step, and the chosen one", () => {
  const list = newHexLister();
  const view = governedView({ provinces: sentProvinces() });
  const both = (key: string) => [hexOf(key), hexOf(key) + 1];
  expect(overlayAreas(view, "load", "linz", list)).toEqual([
    { look: 0, hexes: [...both("vienna"), ...both("graz")].sort((a, b) => a - b) },
    { look: 3, hexes: both("linz") },
  ]);
  // Vienna has much unrest. A chosen province that the nation now has is only one of its own.
  expect(overlayAreas(view, "unrest", "graz", list)).toEqual([
    { look: 0, hexes: both("graz") },
    { look: 2, hexes: both("vienna") },
  ]);
  expect(overlayAreas(view, undefined, "linz", list)).toEqual([]);
  expect(overlayAreas(null, "load", "", list)).toEqual([]);
  expect(overlayAreas({ ...view, economy: null }, "load", "", list)).toEqual([]);
});

test("tells whether two overlays look the same", () => {
  const areas = [{ look: 0 as const, hexes: [1, 2] }];
  expect(sameAreas(areas, [{ look: 0, hexes: [1, 2] }])).toBe(true);
  expect(sameAreas(areas, [])).toBe(false);
  expect(sameAreas(areas, [{ look: 1, hexes: [1, 2] }])).toBe(false);
  expect(sameAreas(areas, [{ look: 0, hexes: [1] }])).toBe(false);
  expect(sameAreas(areas, [{ look: 0, hexes: [1, 3] }])).toBe(false);
});
