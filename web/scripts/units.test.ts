// @vitest-environment node
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { expect, test } from "vitest";
import { kindOf, PLAIN } from "../src/game/figures.ts";
import { encodeUnitClasses, unitClasses } from "./units/unit-classes.ts";

const root = join(import.meta.dirname, "../..");
const units = join(root, "content/units");
const files = readdirSync(units)
  .sort()
  .map((name) => readFileSync(join(units, name), "utf8"));

test("the client's unit classes are up to date with content/units", () => {
  const text = readFileSync(join(root, "web/src/game/unitClasses.json"), "utf8");
  expect(encodeUnitClasses(unitClasses(...files)) === text, "run `make units`").toBe(true);
});

test("every unit type with a class has a sprite", () => {
  const types = Object.keys(unitClasses(...files));
  expect(types.length).toBeGreaterThan(15);
  expect(types.filter((type) => kindOf(type) === PLAIN)).toEqual([]);
});

test("a unit without a class is left out", () => {
  expect(
    unitClasses("- key: settlers\n", "- key: a # x\n  name: A\n  class: navy # ship\n"),
  ).toEqual({ a: "navy" });
});
