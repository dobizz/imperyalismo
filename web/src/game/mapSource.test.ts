import { afterEach, expect, test, vi } from "vitest";
import { staticGeography } from "./mapSource";
import { MAP_COLUMNS, MAP_ROWS, TERRAINS } from "./worldMap";

afterEach(() => vi.unstubAllGlobals());

const { signal } = new AbortController();
const drawing = { showUnits: vi.fn(), showFights: vi.fn(), holdUnits: vi.fn() };

test("shows the file that the manifest names", async () => {
  const files: Record<string, unknown> = {
    "/assets/manifest.json": { "map.world": "somewhere.json" },
    "/assets/somewhere.json": {
      terrain: new Array(MAP_ROWS).fill("o".repeat(MAP_COLUMNS)),
      provinces: new Array(MAP_ROWS).fill(`:${MAP_COLUMNS}`),
      towns: [],
    },
  };
  const fetch = vi.fn(async (url: string, _init: RequestInit) => Response.json(files[url]));
  vi.stubGlobal("fetch", fetch);
  const show = vi.fn();
  await staticGeography({ ...drawing, showMap: show }, signal);
  expect(show).toHaveBeenCalledOnce();
  expect(TERRAINS[show.mock.lastCall?.[0].terrain[0]]).toBe("ocean");
  expect(fetch.mock.lastCall?.[1].signal).toBe(signal);
});

test("fails when a file is missing", async () => {
  vi.stubGlobal("fetch", async () => new Response("", { status: 404 }));
  const show = vi.fn();
  await expect(staticGeography({ ...drawing, showMap: show }, signal)).rejects.toThrow(
    "/assets/manifest.json answered 404",
  );
  expect(show).not.toHaveBeenCalled();
});
