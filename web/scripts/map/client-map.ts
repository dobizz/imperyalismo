import {
  type ClientMap,
  MAP_COLUMNS,
  MAP_ROWS,
  TERRAIN_LETTERS,
  type Town,
} from "../../src/game/worldMap.ts";

// The lines that server/cmd/mapgen writes. Anything else is an error, so nothing is lost silently.
const TILES = /^ {4}- \{row: (\d+), col: (\d+), terrain: ([a-z]+)\}$/;
const TOWN = /^ {2}town: \{name: (".*"), row: (\d+), col: (\d+)\}$/;
const TYPE = /^ {2}type: (land|sea)$/;
const NOT_NEEDED =
  /^(#.*|- key: .*| {2}(name|culture|circa): .*| {2}(sources|tiles):| {4}- ".*"|)$/;

/**
 * Turns the generated files of content/map into the static geography for the client: terrain, land
 * provinces and towns. Everything else, such as sources and sea zones, stays out.
 */
export function clientMap(...files: readonly string[]): ClientMap {
  const size = MAP_COLUMNS * MAP_ROWS;
  const terrain = new Array<string>(size).fill("");
  const province = new Array<string>(size).fill("");
  const towns: Town[] = [];
  let land = false;

  for (const line of files.flatMap((file) => file.split("\n"))) {
    const tiles = TILES.exec(line);
    const town = TOWN.exec(line);
    const type = TYPE.exec(line);
    if (tiles) {
      const start = Number(tiles[1]) * MAP_COLUMNS + Number(tiles[2]);
      for (const [i, letter] of [...(tiles[3] as string)].entries()) {
        if (terrain[start + i] !== "" || !TERRAIN_LETTERS.includes(letter)) {
          throw new Error(`bad or repeated hex: ${line.trim()}`);
        }
        terrain[start + i] = letter;
        province[start + i] = land ? String(towns.length - 1) : "";
      }
    } else if (town) {
      towns.push({
        name: JSON.parse(town[1] as string),
        row: Number(town[2]),
        col: Number(town[3]),
      });
    } else if (type) {
      land = type[1] === "land";
    } else if (!NOT_NEEDED.test(line)) {
      throw new Error(`unexpected line: ${line}`);
    }
  }
  const missing = terrain.indexOf("");
  if (missing >= 0) {
    throw new Error(
      `no terrain at row ${Math.floor(missing / MAP_COLUMNS)}, column ${missing % MAP_COLUMNS}`,
    );
  }
  const rows = <T>(make: (start: number) => T) =>
    Array.from({ length: MAP_ROWS }, (_, row) => make(row * MAP_COLUMNS));
  return {
    terrain: rows((start) => terrain.slice(start, start + MAP_COLUMNS).join("")),
    provinces: rows((start) => runs(province.slice(start, start + MAP_COLUMNS))),
    towns,
  };
}

/** Writes "7,7,7,,," as "7:3,:3". */
function runs(values: readonly string[]): string {
  const result: [value: string, count: number][] = [];
  for (const value of values) {
    const last = result.at(-1);
    if (last?.[0] === value) {
      last[1]++;
    } else {
      result.push([value, 1]);
    }
  }
  return result.map(([value, count]) => `${value}:${count}`).join(",");
}

export function encodeClientMap(map: ClientMap): string {
  return `${JSON.stringify(map, null, 2)}\n`;
}
