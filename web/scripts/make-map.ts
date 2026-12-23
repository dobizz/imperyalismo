// Writes the client's static geography from content/map. `make map` runs it after mapgen.
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { clientMap, encodeClientMap } from "./map/client-map.ts";

const content = join(import.meta.dirname, "../../content/map");
const target = join(import.meta.dirname, "../public/assets/map/world.json");
const read = (name: string) => readFileSync(join(content, name), "utf8");
const text = encodeClientMap(clientMap(read("land.yaml"), read("sea.yaml")));
mkdirSync(dirname(target), { recursive: true });
writeFileSync(target, text);
console.log(`Wrote ${Math.round(Buffer.byteLength(text) / 1024)} KiB to ${target}`);
