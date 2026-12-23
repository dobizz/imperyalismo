import { expect, test } from "vitest";
import { arrange, type Drawable, kindOf, type Look, MORE, PLAIN, SPRITES } from "./figures";
import { hexIndex } from "./worldMap";

const look: Look = {
  nation: "ming",
  ownerNumber: (nation) => ["", "ming", "mali"].indexOf(nation),
  towns: new Set([hexIndex(9, 9)]),
};
const unit = (owner: string, type: string, column = 5): Drawable => ({
  owner,
  type,
  column,
  row: column,
});

test("each type of unit has the shape of its class", () => {
  expect(SPRITES[kindOf("pikemen")]).toBe("infantry");
  expect(SPRITES[kindOf("merchant_ships")]).toBe("navy");
  expect(kindOf("something_new")).toBe(PLAIN);
});

test("units of one owner and class on one hex are one figure", () => {
  const units = [
    unit("mali", "pikemen"),
    unit("ming", "archers"),
    unit("ming", "crossbowmen"),
    unit("ming", "archers", 6),
  ];
  const figures = arrange(units, look);
  expect(figures.map(({ owner, own, units }) => [owner, own, units.length])).toEqual([
    [1, true, 2],
    [2, false, 1],
    [1, true, 1],
  ]);
  // Two on a hex stand side by side, and one alone in the middle.
  expect(figures[0]?.slot.x).toBe(-(figures[1]?.slot.x ?? 0));
  expect(figures[2]?.slot).toMatchObject({ x: 0, y: 0 });
});

test("units that are not in the same place yet are figures of their own in the same slot", () => {
  const units = [unit("ming", "archers"), unit("ming", "archers"), unit("ming", "archers")];
  const figures = arrange(units, look, (one) => (one === units[1] ? "from the west" : ""));
  expect(figures.map(({ units }) => units.length)).toEqual([2, 1]);
  expect(figures[0]?.slot).toBe(figures[1]?.slot);
});

test("what has no room of its own shares the last place", () => {
  const types = ["pikemen", "archers", "lancers", "bombards", "galleys"];
  const units = [...types, ...types.slice(0, 2)].map((type) => unit("mali", type));
  const figures = arrange([...units, unit("ming", "pikemen")], look);
  expect(figures).toHaveLength(4);
  expect(figures[0]?.own).toBe(true);
  expect(figures[3]).toMatchObject({ kind: MORE, owner: 0, own: false });
  expect(figures.reduce((sum, { units }) => sum + units.length, 0)).toBe(8);
  expect(new Set(figures.map(({ slot }) => slot)).size).toBe(4);
});

test("units leave the middle of a hex to its town", () => {
  const [figure] = arrange([unit("ming", "archers", 9)], look);
  expect(Math.hypot(figure?.slot.x ?? 0, figure?.slot.y ?? 0)).toBeGreaterThan(20);
});
