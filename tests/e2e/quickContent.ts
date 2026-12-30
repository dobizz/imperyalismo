/**
 * Copies the game data into a directory and makes some things quick, as the game has no way to go faster. So
 * only the server that starts with this data does.
 *
 * - A grain farm is built in one minute instead of 20 and needs little labour. With so little labour, every
 *   nation can work one more farm, whichever the player gets.
 * - Archers cost only money, which every nation has at the start, are trained in one minute and march a hex
 *   in two seconds on open land.
 * - A survey takes one minute instead of 30, and moving the capital one minute instead of 720.
 * - A town falls after 45 seconds of siege instead of hours.
 * - A nation that has spent nearly all its money in the first year is asked what to do about it, an invented event. Few
 *   tests spend that much.
 *
 * Usage: node quickContent.ts DIRECTORY
 */
import { cpSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const target = process.argv[2];
if (!target) {
  throw new Error("name the directory to write to");
}
cpSync(fileURLToPath(new URL("../../content", import.meta.url)), target, { recursive: true });
/** Replaces what a pattern finds in a file, and fails if that changes nothing. */
function change(name: string, pattern: RegExp, replacement: string) {
  const file = join(target as string, name);
  const before = readFileSync(file, "utf8");
  const after = before.replace(pattern, replacement);
  if (after === before) {
    throw new Error(`${name} is not as it was`);
  }
  writeFileSync(file, after);
}

change(
  "buildings/extraction.yaml",
  /(- key: grain_farm\n(?: .*\n)*? {2}build_time: )\d+(\n(?: .*\n)*?.*good: grain, .*labour: )\d+/,
  "$11$2500",
);
const archers = String.raw`(- key: archers\n(?: .*\n)*? {2}`;
for (const [field, value] of [
  ["cost", "{money: 50000}"],
  ["recruit_time", "1"],
  ["speed", "15000"],
] as const) {
  change("units/ranged.yaml", new RegExp(`${archers}${field}: ).*`), `$1${value}`);
}
change("balance/economy.yaml", /(- key: survey_ticks.*\n {2}value: )\d+/, "$11");
change("balance/economy.yaml", /(- key: capital_move_ticks.*\n {2}value: )\d+/, "$11");
for (const kind of ["town", "fort", "capital"]) {
  change(
    "balance/military.yaml",
    new RegExp(`(- key: siege_ticks_${kind} .*\\n {2}value: )\\d+`),
    "$1225",
  );
}

const nations = readdirSync(join(target, "nations"))
  .filter((name) => name !== "minor.yaml")
  .flatMap((name) => [
    ...readFileSync(join(target, "nations", name), "utf8").matchAll(/^- key: (\w+)/gm),
  ])
  .map(([, key]) => key);
if (nations.length === 0) {
  throw new Error("there are no nations");
}
writeFileSync(
  join(target, "events/quick.yaml"),
  nations
    .map(
      (nation) => `- key: empty_treasury_of_${nation}
  name: An empty treasury
  sources: ["Invented for a test"]
  text: The treasury is nearly empty. What will the court do?
  window: {from: 1500, to: 1500}
  actors: [${nation}]
  conditions:
    - {kind: treasury_at_least, nation: ${nation}, money: 350000, not: true}
  choices:
    - key: sell_grain
      name: Sell grain
      effects:
        - {kind: lose_good, nation: ${nation}, good: grain, percent: 5}
    - {key: wait, name: Wait}
  default: wait
  timeout_hours: 1
`,
    )
    .join(""),
);
