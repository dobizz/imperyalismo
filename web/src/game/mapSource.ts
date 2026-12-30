import { assetUrl, MANIFEST_URL, type Manifest } from "./assets";
import type { FightEvent } from "./fights";
import type { Drawable, Look } from "./figures";
import { type ClientMap, decodeMap, type KnownMap } from "./worldMap";

/** The units that a player knows of at one tick. Parts that did not change are the same objects. */
export interface SeenUnits extends Look {
  readonly tick: number;
  /** The units in view, by ID. */
  readonly units: ReadonlyMap<bigint, Drawable>;
  /** Units that were seen on hexes which are not visible now, by the index of the hex. */
  readonly lastSeen: ReadonlyMap<number, readonly Drawable[]>;
  /** Nothing links these units to the ones before, so they must not glide from there. */
  readonly fresh: boolean;
}

/** What draws a map. */
export interface MapDrawing {
  /** Shows everything the player knows about the land, in place of what was shown before. */
  showMap(map: KnownMap): void;
  /** Shows all units, in place of those before. */
  showUnits(units: SeenUnits): void;
  /** Marks what has happened to the units that were shown last. It changes nothing about them. */
  showFights(events: readonly FightEvent[]): void;
  /** Says that what is shown is out of date. Units stand still until the next ones, which are fresh. */
  holdUnits(): void;
}

/**
 * Where the map comes from. A source tells the drawing what to show, once or each time that this
 * changes, until the signal aborts. Its promise rejects if it cannot start.
 */
export type MapSource = (drawing: MapDrawing, signal: AbortSignal) => Promise<void>;

/** Shows the public geography from a file, as if the player had explored and saw everything. */
export const staticGeography: MapSource = async (drawing, signal) => {
  drawing.showMap(decodeMap(await fetchGeography(signal)));
};

/** Reads the file with the public geography. A match may take only names from it. */
export async function fetchGeography(signal: AbortSignal): Promise<ClientMap> {
  const manifest = await fetchJson<Manifest>(MANIFEST_URL, signal);
  return fetchJson<ClientMap>(assetUrl(manifest, "map.world"), signal);
}

async function fetchJson<T>(url: string, signal: AbortSignal): Promise<T> {
  const response = await fetch(url, { signal });
  if (!response.ok) {
    throw new Error(`${url} answered ${response.status}`);
  }
  return response.json();
}
