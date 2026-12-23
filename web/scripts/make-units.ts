// Writes the class of each unit type from content/units, for the map. `make units` runs it.
import { readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { encodeUnitClasses, unitClasses } from "./units/unit-classes.ts";

const content = join(import.meta.dirname, "../../content/units");
const target = join(import.meta.dirname, "../src/game/unitClasses.json");
const files = readdirSync(content).sort();
const classes = unitClasses(...files.map((name) => readFileSync(join(content, name), "utf8")));
writeFileSync(target, encodeUnitClasses(classes));
console.log(`Wrote ${Object.keys(classes).length} unit types to ${target}`);
