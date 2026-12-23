import { assetUrl, MANIFEST_URL, type Manifest } from "./assets";
import { type ClientMap, decodeMap, type KnownMap } from "./worldMap";

/**
 * Where the map comes from. A source calls show with everything the player knows, once or each time
 * that grows, until the signal aborts. Its promise rejects if it cannot start.
 */
export type MapSource = (show: (map: KnownMap) => void, signal: AbortSignal) => Promise<void>;

/**
 * Shows the public geography from a file. A match must replace it by the server's view, which leaves
 * out what the player has not explored (tasks P3-08 and P3-12).
 */
export const staticGeography: MapSource = async (show, signal) => {
  const manifest = await fetchJson<Manifest>(MANIFEST_URL, signal);
  const file = await fetchJson<ClientMap>(assetUrl(manifest, "map.world"), signal);
  show(decodeMap(file));
};

async function fetchJson<T>(url: string, signal: AbortSignal): Promise<T> {
  const response = await fetch(url, { signal });
  if (!response.ok) {
    throw new Error(`${url} answered ${response.status}`);
  }
  return response.json();
}
