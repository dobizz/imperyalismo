// Draws the placeholder visuals and sounds in web/public/assets. Run it with `make assets`.
// It leaves manifest.json and LICENSES.md alone: people edit those.
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { sounds } from "./assets/sounds.ts";
import { sprites } from "./assets/sprites.ts";
import { tiles } from "./assets/tiles.ts";

const target = join(import.meta.dirname, "../public/assets");
let total = 0;
for (const [name, data] of [...tiles(), ...sprites(), ...sounds()]) {
  const file = join(target, name);
  mkdirSync(dirname(file), { recursive: true });
  writeFileSync(file, data);
  total += Buffer.byteLength(data);
}
console.log(`Wrote ${Math.round(total / 1024)} KiB to ${target}`);
