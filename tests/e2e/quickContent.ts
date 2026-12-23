/**
 * Copies the game data into a directory, with a grain farm that is built in one minute instead of 20 and
 * needs little labour. The game has no way to go faster, so only the server that starts with this data
 * does. With so little labour, every nation can work one more farm, whichever the player gets.
 *
 * Usage: node quickContent.ts DIRECTORY
 */
import { cpSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const target = process.argv[2];
if (!target) {
  throw new Error("name the directory to write to");
}
cpSync(fileURLToPath(new URL("../../content", import.meta.url)), target, { recursive: true });
const file = join(target, "buildings/extraction.yaml");
const before = readFileSync(file, "utf8");
const after = before.replace(
  /(- key: grain_farm\n(?: .*\n)*? {2}build_time: )\d+(\n(?: .*\n)*?.*good: grain, .*labour: )\d+/,
  (_, start: string, middle: string) => `${start}1${middle}500`,
);
if (after === before) {
  throw new Error("the grain farm is not where it was");
}
writeFileSync(file, after);
