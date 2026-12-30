import { expect, test } from "vitest";
import { OfferSide, SolvencyStage } from "../../net/gen/imperyalismo/v1/server_pb";
import {
  type Control,
  currentStep,
  type Move,
  movesOf,
  nextMove,
  ordered,
  STEPS,
  type StepId,
} from "./steps";
import { type Changes, capital, graz, tutorialView } from "./testTutorial";

const merchant = { id: 5n, column: 0, row: 0, owner: "ming", type: "merchant_ship" };
const archers = { ...merchant, type: "archers", fullStrength: 10_000 };

test("a new nation has done nothing yet", () => {
  expect(ordered(tutorialView())).toEqual([]);
  expect(currentStep(new Set())).toBe("welcome");
});

test.each<[string, Changes, StepId[]]>([
  ["a farm in the queue", { provinces: [graz({ queue: [{ building: "grain_farm" }] })] }, ["food"]],
  ["another way to food", { provinces: [graz({ queue: [{ building: "fishery" }] })] }, ["food"]],
  ["an old farm", { provinces: [graz()] }, []],
  [
    "an offer, also to sell",
    { market: { ownOffers: [{ id: 1n, side: OfferSide.SELL, good: "tea" }] } },
    ["trade"],
  ],
  [
    "goods on their way, although the offer is gone",
    { market: { cargo: [{ good: "timber", amount: 1_000n, partner: "mali" }] } },
    ["trade"],
  ],
  [
    "a sawmill in the queue",
    { provinces: [capital({ queue: [{ building: "sawmill" }] })] },
    ["sawmill"],
  ],
  [
    "a sawmill that stands",
    { provinces: [capital({ buildings: [{ building: "sawmill" }] })] },
    ["sawmill"],
  ],
  [
    "soldiers in training, for which a sawmill is no longer needed",
    { provinces: [capital({ recruitment: [{ id: 1, unit: "archers" }] })] },
    ["sawmill", "soldiers"],
  ],
  ["soldiers", { units: [archers] }, ["sawmill", "soldiers"]],
  ["foreign soldiers", { units: [{ ...merchant, owner: "mali", type: "archers" }] }, []],
  ["a merchant", { units: [merchant] }, []],
  ["a reserve", { reserves: [{ good: "", amount: 1_000n }] }, ["reserve"]],
  ["a server that sends less", { market: null, reserves: null }, []],
])("sees %s", (_, changes, steps) => {
  expect(ordered(tutorialView(changes))).toEqual(steps);
});

test("no order of doing things leads into a dead end", () => {
  // Every set of steps that are done, however the player came to it.
  for (let set = 0; set < 2 ** (STEPS.length - 1); set++) {
    const done = new Set(STEPS.filter((_, i) => set & (1 << i)));
    const step = currentStep(done);
    expect(done.has(step)).toBe(false);
    expect(STEPS.slice(0, STEPS.indexOf(step)).every((one) => done.has(one))).toBe(true);
  }
  expect(currentStep(new Set(STEPS))).toBe("end");
});

const kinds = (moves: Move[]) => moves.map(({ kind }) => kind);
const pick = (moves: Move[], kind: Move["kind"]) => moves.find((one) => one.kind === kind)?.pick;

test("sends the player to a province that has a place", () => {
  const moves = movesOf("food", tutorialView());
  expect(kinds(moves)).toEqual(["panel", "page", "province", "building", "build"]);
  expect(pick(moves, "province")).toBe("vienna");
  const full = tutorialView({ provinces: [graz(), capital({ freeSlots: 0 })] });
  expect(pick(movesOf("food", full), "province")).toBe("graz");
  expect(pick(movesOf("sawmill", full), "building")).toBe("sawmill");
});

test("takes other food where there is no land for a farm, and nothing if there is no place at all", () => {
  const coast = tutorialView({ provinces: [graz({ canBuild: [{ building: "fishery" }] })] });
  expect(pick(movesOf("food", coast), "building")).toBe("fishery");
  expect(movesOf("sawmill", coast)).toEqual([]);
  // For example after the nation has lost its provinces.
  expect(movesOf("food", tutorialView({ provinces: [] }))).toEqual([]);
});

test("offers no way that the server would refuse", () => {
  const poor = tutorialView({ economy: { finances: { stage: SolvencyStage.IN_DEBT } } });
  expect(movesOf("trade", poor)).toEqual([]);
  expect(movesOf("trade", tutorialView({ market: null }))).toEqual([]);
  expect(movesOf("reserve", tutorialView({ reserves: null }))).toEqual([]);
  const locked = { unitTerms: [{ unit: "archers", locked: true }] };
  expect(movesOf("soldiers", tutorialView({ economy: locked }))).toEqual([]);
  const others = { unitTerms: [{ unit: "pikemen" }] };
  expect(pick(movesOf("soldiers", tutorialView({ economy: others })), "unit")).toBe("pikemen");
  expect(movesOf("governance", { ...tutorialView(), economy: null })).toEqual([]);
  expect(movesOf("soldiers", { ...tutorialView(), economy: null })).toEqual([]);
  expect(movesOf("end", tutorialView())).toEqual([]);
});

test("the next move is the first that is not done", () => {
  const moves = movesOf("trade", tutorialView());
  const control = (changes: Partial<Control> = {}): Control => ({
    ...{ value: "", on: false, typing: false },
    ...changes,
  });
  const at = (controls: Record<string, Control>) =>
    moves[nextMove(moves, (target) => controls[target])]?.kind;
  expect(at({})).toBe("panel");
  const open = { "panel Market": control({ on: true }), "page New offer": control({ on: true }) };
  expect(at({ "panel Market": control() })).toBe("panel");
  expect(at({ ...open, "page New offer": control() })).toBe("page");
  expect(at({ ...open, buy: control() })).toBe("buy");
  const chosen = { ...open, buy: control({ on: true }), good: control({ value: "timber" }) };
  expect(at({ ...chosen, good: control() })).toBe("good");
  // Halfway through a number nobody is told to go on.
  expect(at({ ...chosen, quantity: control({ value: "1", typing: true }) })).toBe("quantity");
  expect(at({ ...chosen, quantity: control({ value: "10", typing: true }) })).toBe("price");
  expect(at({ ...chosen, quantity: control({ value: "7" }) })).toBe("price");
  expect(at({ ...chosen, quantity: control({ value: "x" }) })).toBe("quantity");
  const typed = { quantity: control({ value: "10" }), price: control({ value: "1" }) };
  expect(at({ ...chosen, ...typed, post: control() })).toBe("post");
  expect(nextMove([], () => undefined)).toBe(0);
});
