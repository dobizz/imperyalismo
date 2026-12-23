/** The size of the map in hexes. The same as in server/internal/sim/world. */
export const MAP_COLUMNS = 360;
export const MAP_ROWS = 150;

/** The kinds of terrain, in the order of the server. The first stands for a hex nobody has seen. */
export const TERRAINS = [
  "unknown",
  "plains",
  "farmland",
  "forest",
  "jungle",
  "hills",
  "mountains",
  "desert",
  "tundra",
  "swamp",
  "coast",
  "ocean",
] as const;

/** The letter of each terrain in map files, in the order of TERRAINS. */
export const TERRAIN_LETTERS = "?pafjhmdtsco";

export const UNKNOWN = 0;
export const NO_PROVINCE = -1;
export const NO_OWNER = 0;

export interface Town {
  /** The period name, with the modern one in brackets if it differs. */
  name: string;
  row: number;
  col: number;
}

/**
 * What the player knows about the map. Hexes are in rows from the north, each from west to east.
 * An unknown hex has no province, no owner and no town.
 */
export interface KnownMap {
  /** An index of TERRAINS for each hex. */
  terrain: Uint8Array;
  /** A number for each land province, or NO_PROVINCE. */
  province: Int16Array;
  /** The number of the nation that owns each hex, or NO_OWNER. The seat of a player is its number. */
  owner: Uint8Array;
  /** 1 for each hex that is visible now, and 0 for the others. */
  visible: Uint8Array;
  towns: readonly Town[];
  /** Where the player starts, if the map knows. */
  home?: Pick<Town, "row" | "col">;
}

/** Whether the player has explored a hex and does not see it now. */
export function isFogged(map: KnownMap, index: number): boolean {
  return map.visible[index] === 0 && map.terrain[index] !== UNKNOWN;
}

/** The file format of the static geography, written by web/scripts/make-map.ts. */
export interface ClientMap {
  /** One letter of TERRAIN_LETTERS per hex. */
  terrain: readonly string[];
  /** Runs of "<province>:<number of hexes>". The province is empty at sea. */
  provinces: readonly string[];
  towns: readonly Town[];
}

export function hexIndex(col: number, row: number): number {
  return row * MAP_COLUMNS + ((col + MAP_COLUMNS) % MAP_COLUMNS);
}

/** Reads the static geography, and throws if it does not describe the whole map. */
export function decodeMap(file: ClientMap): KnownMap {
  const terrain = Uint8Array.from(file.terrain.join(""), (letter) =>
    TERRAIN_LETTERS.indexOf(letter),
  );
  const province = Int16Array.from(
    file.provinces.flatMap((row) =>
      row.split(",").flatMap((run) => {
        const [id, count] = run.split(":");
        return new Array<number>(Number(count)).fill(id ? Number(id) : NO_PROVINCE);
      }),
    ),
  );
  const size = MAP_COLUMNS * MAP_ROWS;
  if (terrain.length !== size || province.length !== size || terrain.includes(255)) {
    throw new Error("the map file is damaged");
  }
  const known = (index: number) => terrain[index] !== UNKNOWN;
  return {
    terrain,
    province: province.map((id, index) => (known(index) ? id : NO_PROVINCE)),
    owner: new Uint8Array(size).fill(NO_OWNER),
    visible: terrain.map((_, index) => Number(known(index))),
    towns: file.towns.filter((town) => known(hexIndex(town.col, town.row))),
  };
}
