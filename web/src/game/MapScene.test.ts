import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { EventBridge, type GameEvents } from "./bridge";
import type { Box } from "./camera";
import { EFFECTS } from "./effects";
import type { FightEvent } from "./fights";
import { SPRITES } from "./figures";
import { HEX_WIDTH, hexCentre, ROW_STEP, WORLD_WIDTH } from "./hex";
import { DEPTH, MapScene, START_VIEW } from "./MapScene";
import type { MapDrawing, SeenUnits } from "./mapSource";
import { sound } from "./sound";
import { fakeGraphics } from "./testGraphics";
import { plainMap } from "./testMap";
import { letterFrame } from "./unitSheet";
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
  size = 0;
  fills = 0;
  tint = 0xffffff;
  alpha = 1;
  destroyed = false;
  constructor(
    readonly label = "",
    public frame?: number,
  ) {}
  setFrame(frame: number) {
    this.frame = frame;
    return this;
  }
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
  get memberCount() {
    return this.members.length;
  }
  resize(size: number) {
    this.size = size;
    this.removeMembers();
  }
  removeMembers() {
    this.members = [];
    this.fills++;
  }
  setTint(tint: number) {
    this.tint = tint;
    return this;
  }
  setAlpha(alpha: number) {
    this.alpha = alpha;
    return this;
  }
  addMember(member: { frame: number }) {
    this.members.push(member);
  }
  destroy() {
    this.destroyed = true;
  }
  setY = () => this;
  setRotation = () => this;
  setOrigin = () => this;
  setDepth = () => this;
  setText = () => this;
  setPosition = () => this;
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
  let drawing: MapDrawing = { showMap() {}, showUnits() {}, showFights() {}, holdUnits() {} };
  const scene = new MapScene(bridge, controller.signal, async (callback) => {
    drawing = callback;
    if (source instanceof Error) {
      throw source;
    }
    callback.showMap(source);
  });

  const keys = new Map<string, { isDown: boolean }>();
  /** Three for each chunk that was on the screen: tiles, borders and fog. */
  const layers: FakeObject[] = [];
  const unitLayers: FakeObject[] = [];
  const texts: FakeObject[] = [];
  const images: FakeObject[] = [];
  /** Of the nations, beside their towns and alone. */
  const letters: FakeObject[] = [];
  /** The marks of fights. */
  const marks: FakeObject[] = [];
  const textures = new Map<string, ReturnType<typeof fakeTexture>>();
  const orders = fakeGraphics();
  const sieges = fakeGraphics();
  const graphics = [orders, sieges];
  const input = Object.assign(new FakeEvents(), {
    mouse: { disableContextMenu: vi.fn() },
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
    cache: { json: { get: () => ({ gules: "#c0392b", azure: "#2559a7" }) } },
    textures: { createCanvas, get: (key: string) => textures.get(key) ?? fakeTexture() },
    add: {
      image: (_x: number, _y: number, key: string, frame?: number) =>
        push(
          key === "effects" ? marks : key === "units" ? letters : images,
          new FakeObject(key, frame),
        ),
      text: (_x: number, _y: number, text: string) => push(texts, new FakeObject(text)),
      graphics: () => graphics.shift()?.graphics,
      spriteGPULayer: (texture: string) => {
        const layer = new FakeObject(texture);
        return push(texture === "sheet" ? layers : unitLayers, layer);
      },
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
    ...{ scale, createCanvas, run, pointer, frame, unitLayers, orders, sieges, marks, letters },
    show: (map: KnownMap) => drawing.showMap(map),
    showUnits: (units: SeenUnits) => drawing.showUnits(units),
    showFights: (events: readonly FightEvent[]) => drawing.showFights(events),
    holdUnits: () => drawing.holdUnits(),
  };
}

function push<T>(list: T[], item: T): T {
  list.push(item);
  return item;
}

/** Writes on the minimap. */
const fillText = vi.fn();
beforeEach(() => {
  fillText.mockClear();
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({
    ...{ drawImage: () => {}, fillRect: () => {}, fillText },
  } as unknown as null);
  vi.spyOn(HTMLCanvasElement.prototype, "toDataURL").mockReturnValue("data:,small");
  // jsdom has no media queries.
  vi.stubGlobal("matchMedia", () => ({ matches: false }));
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("loading", () => {
  test("finds the files behind the logical names in the manifest", () => {
    const { scene, load } = start();
    scene.preload();
    expect(load.json).toHaveBeenCalledWith("manifest", "/assets/manifest.json");
    load.emit("filecomplete-json-manifest", "manifest", "json", { "tile.plains": "x/new.svg" });
    expect(load.svg).toHaveBeenCalledWith("tile.plains", "/assets/x/new.svg");
    expect(load.svg).toHaveBeenCalledTimes(TERRAINS.length + 2 + SPRITES.length + EFFECTS.length);
  });

  test("draws the map, then says that it is ready", async () => {
    const { heard, layers, run, frame } = start();
    await run();
    expect(heard.ready).toHaveBeenCalledOnce();
    expect(heard.overview).toHaveBeenCalledWith("data:,small");
    // Only what is on the screen is built.
    expect(layers).toHaveLength(0);
    frame();
    expect(layers.length).toBeGreaterThan(0);
    expect(layers.length).toBeLessThan(3 * 20);
    expect(layers.map(({ members }) => members.length)).toEqual(
      layers.map((_, i) => (i % 3 === 0 ? 225 : 0)),
    );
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

  test("draws nothing more after an abort while it runs", async () => {
    const { controller, heard, run, show, frame, layers } = start();
    await run();
    controller.abort();
    show(plainMap("plains"));
    frame();
    expect(layers).toEqual([]);
    expect(heard.overview).toHaveBeenCalledOnce();
  });
});

describe("drawing", () => {
  test("shows only the chunks on the screen, and none when zoomed out far", async () => {
    const { layers, run, frame, input, pointer } = start();
    await run();
    frame();
    const visible = () => layers.filter((layer) => layer.visible).length;
    expect(visible()).toBeGreaterThan(0);
    expect(visible()).toBeLessThan(20);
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
    const source = { ...plainMap("unknown"), home: { col: 7, row: 7 } };
    const { run, show, layers, heard, frame } = start({ source });
    await run();
    frame();
    const before = layers.map(({ members }) => members);
    const rebuilt = () => layers.filter(({ members }, i) => members !== before[i]);
    const next = plainMap("unknown");
    next.terrain[hexIndex(5, 5)] = 1;
    next.visible[hexIndex(5, 5)] = 1;
    // Nobody looks at this one, so it is not built.
    next.terrain[hexIndex(200, 100)] = 1;
    show(next);
    expect(rebuilt()).toEqual([]);
    frame();
    const [tiles, borders, fog] = layers;
    expect(rebuilt()).toEqual([tiles, borders]);
    expect(tiles?.members[5 * 15 + 5]?.frame).toBe(1);
    expect(tiles?.members[0]?.frame).toBe(0);
    expect(heard.ready).toHaveBeenCalledOnce();

    const hidden = { ...next, visible: plainMap("unknown").visible };
    show(hidden);
    frame();
    expect(rebuilt()).toEqual([tiles, borders, fog]);
    expect(tiles?.fills).toBe(2);
    expect(fog?.members).toHaveLength(1);
    expect(fog?.visible).toBe(true);
  });

  test("paints the overview again only when something changed, and once a second at most", async () => {
    const now = vi.spyOn(performance, "now").mockReturnValue(10_000);
    const { run, show, heard, frame } = start();
    await run();
    frame();
    now.mockReturnValue(20_000);
    show(plainMap("ocean"));
    frame();
    expect(heard.overview).toHaveBeenCalledTimes(1);
    for (let i = 0; i < 5; i++) {
      const next = plainMap("ocean");
      next.visible[hexIndex(5, 5 + i)] = 0;
      show(next);
      frame();
      now.mockReturnValue(20_000 + 190 * i);
    }
    expect(heard.overview).toHaveBeenCalledTimes(2);
    now.mockReturnValue(21_000);
    frame();
    frame();
    expect(heard.overview).toHaveBeenCalledTimes(3);
  });

  test("starts at the player's home", async () => {
    const home = { col: 300, row: 40 };
    const { run, frame, main, show } = start({ source: { ...plainMap("plains"), home } });
    await run();
    frame();
    expect(main.centre).toEqual(hexCentre(300, 40));
    // After that the camera belongs to the player.
    show({ ...plainMap("plains"), home: { col: 10, row: 40 } });
    frame();
    expect(main.centre).toEqual(hexCentre(300, 40));
  });

  test("draws frontiers in the colour of the owner", async () => {
    const source = { ...plainMap("plains"), home: { col: 7, row: 7 } };
    source.owner[hexIndex(5, 5)] = 1;
    const { run, frame, layers } = start({ source });
    await run();
    frame();
    expect(layers[1]?.members).toHaveLength(6);
    expect(layers[1]?.members[0]).toMatchObject({ tintTopLeft: 0xc0392b });
  });

  test("shows units, and lets them stand still when they are out of date", async () => {
    const now = vi.spyOn(performance, "now").mockReturnValue(10_000);
    const { run, frame, showUnits, holdUnits, unitLayers } = start();
    const live = () => unitLayers[1]?.members as unknown as { x: number }[];
    await run();
    const seen = (col: number, tick: number): SeenUnits => ({
      ...{ tick, nation: "ming", lastSeen: new Map(), towns: new Set(), fresh: false },
      ownerNumber: () => 1,
      units: new Map([[1n, { column: col, row: 46, owner: "ming", type: "archers" }]]),
    });
    showUnits(seen(182, 5));
    frame();
    expect(live()).toHaveLength(3);
    expect(live()[0]).toMatchObject({ x: START_VIEW.x, tintTopLeft: 0xc0392b });
    now.mockReturnValue(10_200);
    showUnits(seen(183, 6));
    now.mockReturnValue(10_500);
    frame();
    const x = live()[0]?.x;
    expect(x).toBeGreaterThan(START_VIEW.x);
    holdUnits();
    now.mockReturnValue(10_550);
    frame();
    expect(live()[0]?.x).toBe(x);
  });

  test("no mark of a fight can hide a unit", () => {
    expect(Math.max(DEPTH.damage, DEPTH.attacks)).toBeLessThan(DEPTH.units);
    expect(Math.min(DEPTH.damage, DEPTH.attacks)).toBeGreaterThan(DEPTH.towns);
  });

  test("marks what happens to units, with a sound", async () => {
    const now = vi.spyOn(performance, "now").mockReturnValue(10_000);
    const play = vi.spyOn(sound, "playEvent");
    const { run, frame, showUnits, showFights, marks } = start();
    await run();
    frame();
    const units = new Map([[1n, { column: 182, row: 46, owner: "ming", type: "archers" }]]);
    showUnits({
      ...{ tick: 5, nation: "ming", lastSeen: new Map(), towns: new Set(), fresh: false },
      ownerNumber: () => 1,
      units,
    });
    showFights([
      { kind: "damage", unit: 1n },
      { kind: "damage", unit: 2n },
    ]);
    const shown = () => marks.filter(({ visible }) => visible);
    expect(shown()).toHaveLength(0);
    frame();
    expect(shown()).toHaveLength(1);
    expect(play).toHaveBeenCalledExactlyOnceWith("sound.combat.hit", 1n, expect.anything());
    expect(play).toHaveReturnedWith(true);
    now.mockReturnValue(11_000);
    frame();
    expect(shown()).toHaveLength(0);
  });

  test("draws the borders of provinces", async () => {
    const source = { ...plainMap("plains"), home: { col: 7, row: 7 } };
    source.province.fill(0);
    source.province[hexIndex(5, 5)] = 1;
    const { run, layers, frame } = start({ source });
    await run();
    frame();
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

  test("have the colour of their owner, and are fainter in fog", async () => {
    const source = { ...plainMap("plains"), towns: towns.slice(0, 3) };
    source.owner[hexIndex(180, 46)] = 2;
    source.visible[hexIndex(181, 46)] = 0;
    const { run, frame, images, texts } = start({ source });
    await run();
    frame();
    const markers = images.filter(({ label }) => label === "town.idle");
    expect(markers.map(({ tint }) => tint)).toEqual([0x2559a7, 0xffffff, 0xffffff]);
    expect(markers.map(({ alpha }) => alpha)).toEqual([1, 0.6, 1]);
    expect(texts.map(({ alpha }) => alpha)).toEqual([1, 0.6, 1]);
  });

  test("have the letter of their owner, and far away each nation has one", async () => {
    const source = { ...plainMap("plains"), towns: towns.slice(0, 4) };
    for (const [i, owner] of [2, 2, 17].entries()) {
      source.owner[hexIndex(180 + i, 46)] = owner;
    }
    const { run, frame, letters, input, pointer, show } = start({ source });
    await run();
    frame();
    const seen = () =>
      letters.filter(({ visible, destroyed }) => visible && !destroyed).map(({ frame }) => frame);
    // Nobody without a seat has one.
    expect(seen()).toEqual([letterFrame(2), letterFrame(2)]);
    expect(fillText.mock.calls.map(([letter]) => letter)).toEqual(["B"]);
    for (let i = 0; i < 6; i++) {
      input.emit("wheel", pointer(640, 360), [], 0, 300);
    }
    frame();
    expect(seen()).toEqual([letterFrame(2)]);

    // Its land has a new owner, which the next overview shows.
    vi.spyOn(performance, "now").mockReturnValue(performance.now() + 5000);
    const next = { ...plainMap("plains"), towns: source.towns };
    next.owner[hexIndex(180, 46)] = 3;
    show(next);
    frame();
    frame();
    expect(seen()).toEqual([letterFrame(3)]);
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

  test("the keyboard zooms, and goes from hex to hex", async () => {
    const { run, frame, bridge, main } = start();
    await run();
    bridge.emit("step", { x: 1, y: -1 });
    frame();
    expect(main.centre.x).toBeCloseTo(START_VIEW.x + HEX_WIDTH);
    expect(main.centre.y).toBeCloseTo(START_VIEW.y - ROW_STEP);
    const { x } = main.centre;
    bridge.emit("zoom", 1.25);
    frame();
    expect(main.zoom).toBeCloseTo(1.25 * START_VIEW.zoom);
    expect(main.centre.x).toBeCloseTo(x);
    bridge.emit("inputEnabled", false);
    bridge.emit("zoom", 1.25);
    frame();
    expect(main.zoom).toBeCloseTo(1.25 * START_VIEW.zoom);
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

describe("orders", () => {
  /** A scene with one own unit in the middle of the screen, and what it says to React. */
  async function orders() {
    vi.spyOn(performance, "now").mockReturnValue(10_000);
    const made = start();
    const said = {
      clicked: vi.fn<(data: GameEvents["hexClicked"]) => void>(),
      hovered: vi.fn<(data: GameEvents["hexHovered"]) => void>(),
      boxed: vi.fn<(data: GameEvents["unitsBoxed"]) => void>(),
    };
    const { signal } = new AbortController();
    made.bridge.on("hexClicked", said.clicked, signal);
    made.bridge.on("hexHovered", said.hovered, signal);
    made.bridge.on("unitsBoxed", said.boxed, signal);
    await made.run();
    made.showUnits({
      ...{ tick: 5, nation: "ming", lastSeen: new Map(), towns: new Set(), fresh: false },
      ownerNumber: () => 1,
      units: new Map([[1n, { column: 182, row: 46, owner: "ming", type: "archers" }]]),
    });
    made.frame();
    const at = (x: number, y: number, more = {}) => ({ x, y, isDown: true, button: 0, ...more });
    return { ...made, said, at };
  }
  const HOME = hexIndex(182, 46);
  const shift = { event: { shiftKey: true } };

  test("a click says which hex and which own units are under the pointer", async () => {
    const { input, at, said } = await orders();
    expect(input.mouse.disableContextMenu).toHaveBeenCalled();
    input.emit("pointerdown", at(640, 360));
    input.emit("pointermove", at(642, 361)); // A click may shake a little.
    input.emit("pointerup", at(642, 361));
    expect(said.clicked).toHaveBeenLastCalledWith({
      ...{ hex: HOME, own: [1n] },
      ...{ second: false, add: false, touch: false },
    });
    input.emit("pointerdown", at(900, 360, { button: 2, ...shift }));
    input.emit("pointerup", at(900, 360, { wasTouch: true }));
    expect(said.clicked.mock.lastCall?.[0]).toMatchObject({
      ...{ own: [], second: true, add: true, touch: true },
    });
    expect(said.clicked.mock.lastCall?.[0].hex).not.toBe(HOME);
  });

  test("the keyboard points at the middle of the screen, and clicks there", async () => {
    const { frame, bridge, said } = await orders();
    bridge.emit("aiming", true);
    expect(said.hovered).toHaveBeenLastCalledWith({ hex: HOME, second: false });
    bridge.emit("clickMiddle", { add: true });
    expect(said.clicked).toHaveBeenLastCalledWith({
      ...{ hex: HOME, own: [1n], second: false, add: true, touch: false },
    });
    bridge.emit("step", { x: 1, y: 0 });
    frame();
    expect(said.hovered).toHaveBeenLastCalledWith({ hex: HOME + 1, second: false });
    bridge.emit("aiming", false);
    bridge.emit("step", { x: 1, y: 0 });
    frame();
    expect(said.hovered).toHaveBeenCalledTimes(2);
  });

  test("a drag moves the camera and is no click", async () => {
    const { input, at, said, frame, main } = await orders();
    input.emit("pointerdown", at(640, 360, { button: 2 }));
    input.emit("pointermove", at(540, 360));
    input.emit("pointerup", at(540, 360));
    frame();
    expect(main.centre.x).toBeGreaterThan(START_VIEW.x);
    expect(said.clicked).not.toHaveBeenCalled();
    // The second button shows where it points until the drag begins.
    expect(said.hovered.mock.calls.map(([data]) => data)).toEqual([
      { hex: HOME, second: true },
      { hex: undefined, second: false },
    ]);
    input.emit("pointerup", at(540, 360)); // Released without having gone down.
    expect(said.clicked).not.toHaveBeenCalled();
  });

  test("Shift or box mode makes a drag draw a box around units", async () => {
    const { input, at, said, frame, main, orders: drawn, bridge } = await orders();
    input.emit("pointerdown", at(600, 320, shift));
    input.emit("pointermove", at(700, 400, shift));
    frame();
    expect(drawn.calls("strokeRect")).toHaveLength(1);
    input.emit("pointerup", at(700, 400));
    frame();
    expect(drawn.calls("strokeRect")).toHaveLength(0);
    expect(said.boxed).toHaveBeenLastCalledWith({ ids: [1n], add: true });
    expect(main.centre.x).toBe(START_VIEW.x);

    bridge.emit("boxMode", true);
    input.emit("pointerdown", at(100, 100));
    input.emit("pointermove", at(50, 50));
    input.emit("pointerup", at(50, 50));
    expect(said.boxed).toHaveBeenLastCalledWith({ ids: [], add: false });
  });

  test("says which hex the mouse is over, once for each", async () => {
    const { input, at, said } = await orders();
    const hover = { isDown: false };
    input.emit("pointermove", at(640, 360, hover));
    input.emit("pointermove", at(641, 360, hover));
    expect(said.hovered).toHaveBeenCalledTimes(1);
    input.emit("gameout");
    expect(said.hovered).toHaveBeenLastCalledWith({ hex: undefined, second: false });
  });

  test("a press that ends outside the map, or while a panel is open, does nothing", async () => {
    const { input, at, said, bridge } = await orders();
    for (const end of [
      () => input.emit("pointerupoutside"),
      () => bridge.emit("inputEnabled", false),
    ]) {
      input.emit("pointerdown", at(640, 360));
      end();
      input.emit("pointerup", at(640, 360));
    }
    expect(said.clicked).not.toHaveBeenCalled();
    expect(said.boxed).not.toHaveBeenCalled();
  });

  test("draws rings around the selected units, and their ways", async () => {
    const { frame, bridge, orders: drawn } = await orders();
    expect(drawn.calls("strokeCircle")).toEqual([]);
    bridge.emit("selected", new Set([1n]));
    bridge.emit("ways", { preview: [[HOME, HOME + 1]], routes: [] });
    frame();
    expect(drawn.calls("strokeCircle")).toEqual([
      [START_VIEW.x, expect.any(Number), expect.any(Number)],
    ]);
    expect(drawn.calls("lineTo")).toHaveLength(1);
    bridge.emit("selected", new Set());
    bridge.emit("ways", { preview: [], routes: [] });
    frame();
    expect(drawn.calls("strokeCircle")).toEqual([]);
  });

  test("colours what it is asked to, between the tiles and the borders", async () => {
    const { bridge, run, layers, frame } = start();
    await run();
    frame();
    const before = layers.length;
    bridge.emit("overlay", [{ look: 2, hexes: [hexIndex(5, 5), hexIndex(6, 5)] }]);
    expect(layers).toHaveLength(before + 1);
    expect(layers.at(-1)?.members).toHaveLength(2);
    expect(layers.at(-1)?.visible).toBe(true);
    bridge.emit("overlay", []);
    expect(layers).toHaveLength(before + 1);
    expect(layers.at(-1)?.visible).toBe(false);
  });

  test("marks the sieges at their towns", async () => {
    const { bridge, run, sieges, frame } = start();
    await run();
    bridge.emit("sieges", [{ hex: HOME, own: true, done: 0.5, text: "1 min" }]);
    frame();
    expect(sieges.calls("arc")).toHaveLength(1);
  });
});
