import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { EventBridge } from "./bridge";
import type { Box } from "./camera";
import { CHUNK_COUNT } from "./chunks";
import { HEX_WIDTH, hexCentre, WORLD_WIDTH } from "./hex";
import { MapScene, START_VIEW } from "./MapScene";
import { plainMap } from "./testMap";
import { hexIndex, type KnownMap, TERRAINS } from "./worldMap";

type Handler = (...args: unknown[]) => void;

/** Remembers handlers and calls them, like the event emitters of Phaser. */
class FakeEvents {
  readonly #handlers = new Map<string, Handler>();
  on(name: string, handler: Handler) {
    this.#handlers.set(name, handler);
  }
  emit(name: string, ...args: unknown[]) {
    this.#handlers.get(name)?.(...args);
  }
}

/** Records what the scene sets on an object or a camera. */
class FakeObject {
  visible = true;
  scale = 1;
  zoom = 1;
  centre = { x: 0, y: 0 };
  members: { frame: number }[] = [];
  destroyed = false;
  constructor(readonly label = "") {}
  setVisible(visible: boolean) {
    this.visible = visible;
    return this;
  }
  setScale(scale: number) {
    this.scale = scale;
    return this;
  }
  setZoom(zoom: number) {
    this.zoom = zoom;
    return this;
  }
  centerOn(x: number, y: number) {
    this.centre = { x, y };
    return this;
  }
  resize() {
    this.members = [];
  }
  addMember(member: { frame: number }) {
    this.members.push(member);
  }
  destroy() {
    this.destroyed = true;
  }
  setY = () => this;
  setOrigin = () => this;
  setDepth = () => this;
  setDisplaySize = () => this;
}

// jsdom has no canvas. The browser tests run the real Phaser.
vi.mock("phaser", () => ({ Scene: class {} }));

function fakeTexture() {
  const pixels = (_x: number, _y: number, width: number, height: number) => ({
    data: new Uint8ClampedArray(4 * width * height),
  });
  const context = new Proxy({} as Record<string, unknown>, {
    get: (target, name: string) =>
      name === "getImageData"
        ? () => pixels(0, 0, 1, 1)
        : name === "createImageData"
          ? (width: number, height: number) => pixels(0, 0, width, height)
          : (target[name] ?? (() => {})),
  });
  return {
    context,
    canvas: document.createElement("canvas"),
    add: vi.fn(),
    refresh: vi.fn(),
    getSourceImage: () => document.createElement("img"),
  };
}

function start({ source = plainMap("ocean") as KnownMap | Error, keyboard = true } = {}) {
  const bridge = new EventBridge();
  const controller = new AbortController();
  const heard = {
    ready: vi.fn(),
    failed: vi.fn(),
    overview: vi.fn(),
    view: vi.fn<(areas: readonly Box[]) => void>(),
  };
  const { signal } = new AbortController();
  bridge.on("ready", heard.ready, signal);
  bridge.on("failed", heard.failed, signal);
  bridge.on("overview", heard.overview, signal);
  bridge.on("view", heard.view, signal);
  let show: (map: KnownMap) => void = () => {};
  const scene = new MapScene(bridge, controller.signal, async (callback) => {
    show = callback;
    if (source instanceof Error) {
      throw source;
    }
    callback(source);
  });

  const keys = new Map<string, { isDown: boolean }>();
  const layers: FakeObject[] = [];
  const texts: FakeObject[] = [];
  const images: FakeObject[] = [];
  const textures = new Map<string, ReturnType<typeof fakeTexture>>();
  const input = Object.assign(new FakeEvents(), {
    enabled: true,
    keyboard: keyboard
      ? {
          enabled: true,
          resetKeys: vi.fn(),
          addKey: (code: string, _capture: boolean) => {
            const key = { isDown: false };
            keys.set(code, key);
            return key;
          },
        }
      : null,
  });
  const load = Object.assign(new FakeEvents(), { json: vi.fn(), svg: vi.fn() });
  const main = new FakeObject();
  const seam = new FakeObject();
  const scale = { width: 1280, height: 720 };
  const createCanvas = vi.fn((key: string) => {
    textures.set(key, fakeTexture());
    return textures.get(key) ?? null;
  });
  Object.assign(scene, {
    load,
    input,
    scale,
    cameras: { main, add: () => seam },
    textures: { createCanvas, get: (key: string) => textures.get(key) ?? fakeTexture() },
    add: {
      image: (_x: number, _y: number, key: string) => push(images, new FakeObject(key)),
      text: (_x: number, _y: number, text: string) => push(texts, new FakeObject(text)),
      spriteGPULayer: () => push(layers, new FakeObject()),
    },
  });
  const run = async () => {
    scene.preload();
    scene.create();
    await Promise.resolve();
    await Promise.resolve();
  };
  const pointer = (x: number, y: number, isDown = true) => ({ x, y, isDown });
  const frame = (delta = 10) => scene.update(0, delta);
  return {
    ...{ bridge, controller, heard, scene, keys, layers, texts, images, input, load, main, seam },
    ...{ scale, createCanvas, run, pointer, frame, show: (map: KnownMap) => show(map) },
  };
}

function push<T>(list: T[], item: T): T {
  list.push(item);
  return item;
}

beforeEach(() => {
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({
    drawImage: () => {},
  } as unknown as null);
  vi.spyOn(HTMLCanvasElement.prototype, "toDataURL").mockReturnValue("data:,small");
});
afterEach(() => {
  vi.restoreAllMocks();
});

describe("loading", () => {
  test("finds the files behind the logical names in the manifest", () => {
    const { scene, load } = start();
    scene.preload();
    expect(load.json).toHaveBeenCalledWith("manifest", "/assets/manifest.json");
    load.emit("filecomplete-json-manifest", "manifest", "json", { "tile.plains": "x/new.svg" });
    expect(load.svg).toHaveBeenCalledWith("tile.plains", "/assets/x/new.svg");
    expect(load.svg).toHaveBeenCalledTimes(TERRAINS.length + 1);
  });

  test("draws the map, then says that it is ready", async () => {
    const { heard, layers, run } = start();
    await run();
    expect(heard.ready).toHaveBeenCalledOnce();
    expect(heard.overview).toHaveBeenCalledWith("data:,small");
    expect(layers).toHaveLength(2 * CHUNK_COUNT);
    expect(layers.every(({ members }, i) => members.length === (i % 2 === 0 ? 225 : 0))).toBe(true);
  });

  test("reports a source that fails, once", async () => {
    const log = vi.spyOn(console, "error").mockImplementation(() => {});
    const error = new Error("offline");
    const { heard, load, run, show, frame } = start({ source: error });
    await run();
    load.emit("loaderror");
    show(plainMap("ocean"));
    frame();
    expect(log.mock.calls).toEqual([["The map could not load.", error]]);
    expect(heard.failed).toHaveBeenCalledOnce();
    expect(heard.ready).not.toHaveBeenCalled();
  });

  test("draws nothing when an asset is missing", () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    const { heard, load, scene, createCanvas } = start();
    scene.preload();
    load.emit("loaderror");
    scene.create();
    expect(heard.failed).toHaveBeenCalledOnce();
    expect(createCanvas).not.toHaveBeenCalled();
  });

  test("fails clearly when a texture exists already", () => {
    const { scene, createCanvas } = start();
    createCanvas.mockReturnValue(null);
    expect(() => scene.create()).toThrow("the texture sheet exists already");
  });

  test("stays silent after the abort", async () => {
    const { controller, heard, run, createCanvas, load, show } = start();
    controller.abort();
    await run();
    load.emit("loaderror");
    show(plainMap("ocean"));
    expect(createCanvas).not.toHaveBeenCalled();
    expect(heard.ready).not.toHaveBeenCalled();
    expect(heard.failed).not.toHaveBeenCalled();
  });
});

describe("drawing", () => {
  test("shows only the chunks on the screen, and none when zoomed out far", async () => {
    const { layers, run, frame, input, pointer } = start();
    await run();
    frame();
    const visible = () => layers.filter((layer) => layer.visible).length;
    expect(visible()).toBeGreaterThan(0);
    expect(visible()).toBeLessThan(40);
    for (let i = 0; i < 20; i++) {
      input.emit("wheel", pointer(640, 360), [], 0, 300);
    }
    frame();
    expect(visible()).toBe(0);
  });

  test("draws the world a second time at the seam", async () => {
    const { run, frame, bridge, main, seam } = start();
    await run();
    frame();
    expect(seam.visible).toBe(false);
    bridge.emit("centreOn", { x: 0, y: 0.5 });
    frame();
    expect(seam.visible).toBe(true);
    expect(main.centre.x).toBe(0);
    expect(seam.centre).toEqual({ x: WORLD_WIDTH, y: main.centre.y });
    expect(seam.zoom).toBe(main.zoom);
  });

  test("builds only the chunks with a change again", async () => {
    const { run, show, layers, heard } = start({ source: plainMap("unknown") });
    await run();
    const before = layers.map(({ members }) => members);
    const next = plainMap("unknown");
    next.terrain[hexIndex(5, 5)] = 1;
    show(next);
    const changed = layers.filter(({ members }, i) => members !== before[i]);
    expect(changed).toEqual([layers[0], layers[1]]);
    expect(layers[0]?.members[5 * 15 + 5]?.frame).toBe(1);
    expect(layers[0]?.members[0]?.frame).toBe(0);
    expect(heard.ready).toHaveBeenCalledOnce();
    expect(heard.overview).toHaveBeenCalledTimes(2);
  });

  test("draws the borders of provinces", async () => {
    const source = plainMap("plains");
    source.province.fill(0);
    source.province[hexIndex(5, 5)] = 1;
    const { run, layers } = start({ source });
    await run();
    expect(layers[1]?.members).toHaveLength(6);
  });
});

describe("towns", () => {
  const towns = Array.from({ length: 6 }, (_, i) => ({
    name: `T${i} (Now)`,
    row: 46,
    col: 180 + i,
  }));
  const far = { name: "Far", row: 46, col: 20 };

  test("are made a few at a time, and only on the screen", async () => {
    const { run, frame, texts, images } = start({
      source: { ...plainMap("plains"), towns: [far, ...towns] },
    });
    await run();
    frame();
    expect(texts).toHaveLength(4);
    frame();
    frame();
    expect(texts.map(({ label }) => label)).toEqual(towns.map((_, i) => `T${i}\n(Now)`));
    expect(images.filter(({ label }) => label === "town.idle")).toHaveLength(6);
  });

  test("lose their names, then their markers, when zoomed out", async () => {
    const { run, frame, texts, images, input, pointer } = start({
      source: { ...plainMap("plains"), towns: towns.slice(0, 1) },
    });
    await run();
    frame();
    frame();
    const marker = images.at(-1);
    expect([texts[0]?.visible, marker?.visible]).toEqual([true, true]);
    input.emit("wheel", pointer(640, 360), [], 0, 200);
    frame();
    expect([texts[0]?.visible, marker?.visible]).toEqual([false, true]);
    for (let i = 0; i < 4; i++) {
      input.emit("wheel", pointer(640, 360), [], 0, 300);
    }
    frame();
    expect(marker?.visible).toBe(false);
  });

  test("go away when a new map does not have them", async () => {
    const [stays, goes] = towns;
    if (!stays || !goes) {
      throw new Error("no towns");
    }
    const { run, frame, texts, show } = start({
      source: { ...plainMap("plains"), towns: [stays, goes] },
    });
    await run();
    frame();
    show({ ...plainMap("plains"), towns: [stays] });
    expect(texts.map(({ destroyed }) => destroyed)).toEqual([false, true]);
  });
});

describe("the camera", () => {
  test("follows a drag at the speed of the pointer", async () => {
    const { run, frame, input, pointer, main } = start();
    await run();
    input.emit("pointermove", pointer(300, 300));
    frame();
    expect(main.centre.x).toBe(START_VIEW.x);
    input.emit("pointerdown", pointer(300, 300));
    input.emit("pointermove", pointer(290, 300));
    input.emit("pointermove", pointer(285, 300));
    input.emit("pointermove", pointer(0, 0, false));
    frame();
    expect(main.centre.x).toBeCloseTo(START_VIEW.x + 15 / START_VIEW.zoom);
    expect(main.centre.y).toBeCloseTo(START_VIEW.y);
  });

  test("moves by arrow keys and letters, at one speed in every direction", async () => {
    const { run, frame, keys, main } = start();
    await run();
    const press = (code: string, isDown: boolean) =>
      Object.assign(keys.get(code) ?? {}, { isDown });
    press("RIGHT", true);
    frame(10);
    const step = main.centre.x - START_VIEW.x;
    expect(step).toBeCloseTo(9 / START_VIEW.zoom);
    press("RIGHT", false);
    press("A", true);
    press("W", true);
    frame(10);
    expect(main.centre.x).toBeCloseTo(START_VIEW.x + step - step * Math.SQRT1_2);
    expect(main.centre.y).toBeCloseTo(START_VIEW.y - step * Math.SQRT1_2);
    // After a pause, one long frame must not make the map jump.
    press("W", false);
    const { x } = main.centre;
    frame(9000);
    expect(x - main.centre.x).toBeCloseTo((0.9 * 50) / START_VIEW.zoom);
  });

  test("works without a keyboard", async () => {
    const { run, frame, main, bridge } = start({ keyboard: false });
    await run();
    bridge.emit("inputEnabled", false);
    frame();
    expect(main.centre.x).toBe(START_VIEW.x);
  });

  test("zooms at the wheel", async () => {
    const { run, frame, input, pointer, main } = start();
    await run();
    input.emit("wheel", pointer(640, 360), [], 0, -100);
    frame();
    expect(main.zoom).toBeGreaterThan(START_VIEW.zoom);
  });

  test("tells the minimap when the view or the screen changes", async () => {
    const { run, frame, heard, scale, bridge } = start();
    frame();
    expect(heard.view).not.toHaveBeenCalled();
    await run();
    frame();
    frame();
    expect(heard.view).toHaveBeenCalledOnce();
    scale.width = 640;
    frame();
    expect(heard.view).toHaveBeenCalledTimes(2);
    bridge.emit("centreOn", { x: 0.25, y: 0.5 });
    frame();
    const [area] = heard.view.mock.lastCall?.[0] ?? [];
    expect((area?.left ?? 0) + (area?.width ?? 0) / 2).toBeCloseTo(0.25);
  });

  test("ignores mouse and keys while a panel owns them, until the abort", async () => {
    const { run, input, bridge, controller, pointer, frame, main } = start();
    await run();
    input.emit("pointerdown", pointer(300, 300));
    bridge.emit("inputEnabled", false);
    expect([input.enabled, input.keyboard?.enabled]).toEqual([false, false]);
    expect(input.keyboard?.resetKeys).toHaveBeenCalledOnce();
    bridge.emit("inputEnabled", true);
    expect([input.enabled, input.keyboard?.enabled]).toEqual([true, true]);
    // The drag from before the panel is over.
    input.emit("pointermove", pointer(0, 0));
    frame();
    expect(main.centre.x).toBe(START_VIEW.x);

    controller.abort();
    bridge.emit("inputEnabled", false);
    expect(input.enabled).toBe(true);
  });
});

test("the camera starts on a hex", () => {
  expect(START_VIEW.x % (HEX_WIDTH / 2)).toBe(0);
  expect(hexCentre(182, 46)).toMatchObject({ x: START_VIEW.x, y: START_VIEW.y });
});
