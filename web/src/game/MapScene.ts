import { type Cameras, type GameObjects, Scene, type Types } from "phaser";
import { type AssetName, assetUrl, MANIFEST_URL, type Manifest } from "./assets";
import type { EventBridge } from "./bridge";
import {
  type Box,
  centreOn,
  isVisible,
  limitView,
  panBy,
  type Size,
  seamCopy,
  type View,
  visibleAreas,
  wheelFactor,
  zoomAt,
} from "./camera";
import {
  CHUNK_COUNT,
  changes,
  chunkBorders,
  chunkBox,
  chunkFog,
  chunkFrontiers,
  chunkTiles,
} from "./chunks";
import { SPRITES } from "./figures";
import { type Heraldry, nationColours, tint } from "./heraldry";
import { HEX_HEIGHT, HEX_WIDTH, hexCentre, WORLD_HEIGHT, WORLD_TOP, WORLD_WIDTH } from "./hex";
import type { MapDrawing, MapSource } from "./mapSource";
import {
  BORDER_FRAME,
  type Colour,
  drawSheet,
  FOG_FRAME,
  OVERVIEW_HEIGHT,
  OVERVIEW_WIDTH,
  overviewHexes,
  overviewLines,
  paintOverview,
  SHEET_SCALE,
  SHEET_SIZE,
  sheetFrame,
} from "./tileSheet";
import { UnitLayer } from "./UnitLayer";
import { drawUnitSheet, FRAME_COUNT, UNIT_SHEET, unitFrame } from "./unitSheet";
import { hexIndex, type KnownMap, MAP_ROWS, NO_OWNER, TERRAINS, type Town } from "./worldMap";

/**
 * What lies above what. Fog covers only the land. Towns and units in it are drawn fainter instead,
 * because stripes would make names and shapes hard to read.
 * Objects have one place in the world, from 0 to WORLD_WIDTH. The seam camera shows the copies.
 */
export const DEPTH = {
  overview: 0,
  terrain: 10,
  borders: 20,
  fog: 25,
  towns: 30,
  lastSeen: 35,
  units: 40,
};

/** The camera at the start, over the Mediterranean, if the map does not know the player's home. */
export const START_VIEW: View = { ...hexCentre(182, 46), zoom: 0.75 };

/**
 * Below this zoom, at 9 pixels for a hex, the overview replaces the tiles and borders. It costs one
 * rectangle instead of up to 54,000 tiles.
 */
const TILES_FROM = 0.14;
/** Below these zooms the towns and names would only clutter the map. */
const TOWNS_FROM = 0.3;
const NAMES_FROM = 0.7;

/** How fast the keys move the camera, in screen pixels per millisecond. */
const KEY_SPEED = 0.9;
/** The overview costs several milliseconds, so what changes is painted at most this often. */
const OVERVIEW_PAUSE = 1000;
/** How visible a town is that the player only remembers. */
const FADED = 0.6;
/** Drawing a name takes long, so only a few are made in each frame. */
const NEW_TOWNS_PER_FRAME = 4;

interface Chunk {
  readonly box: Box;
  /** Undefined until the chunk is on the screen for the first time. */
  layers?: Record<"tiles" | "borders" | "fog", GameObjects.SpriteGPULayer>;
  /** What must be built again before the chunk is shown. */
  landChanged: boolean;
  fogChanged: boolean;
}

type Member = Partial<Types.GameObjects.SpriteGPULayer.Member>;

interface TownObjects {
  marker: GameObjects.Image;
  name: GameObjects.Text;
}

const tileName = (terrain: (typeof TERRAINS)[number]): AssetName => `tile.${terrain}`;
const spriteName = (unit: (typeof SPRITES)[number]) => `unit.${unit}.idle` as const;

const inColour = (colour: number): Member => ({
  tintTopLeft: colour,
  tintTopRight: colour,
  tintBottomLeft: colour,
  tintBottomRight: colour,
});

/** Returns the image for the minimap, at twice its size on the page for sharp screens. */
function smallCopy(overview: HTMLCanvasElement): string {
  const canvas = document.createElement("canvas");
  canvas.width = 600;
  canvas.height = Math.round((canvas.width * overview.height) / overview.width);
  const context = canvas.getContext("2d") as CanvasRenderingContext2D;
  context.imageSmoothingQuality = "high";
  context.drawImage(overview, 0, 0, canvas.width, canvas.height);
  return canvas.toDataURL();
}

/** The world map. It draws what its source shows and lets the player look around. */
export class MapScene extends Scene {
  readonly #bridge: EventBridge;
  readonly #signal: AbortSignal;
  readonly #source: MapSource;
  readonly #chunks: Chunk[] = [];
  readonly #towns = new Map<Town, TownObjects>();
  #map: KnownMap | undefined;
  #view = START_VIEW;
  /** The view and screen that the bridge last heard of. */
  #sent = "";
  #failed = false;
  #colours: Colour[] = [];
  #nationColour!: (owner: number) => Colour;
  #units!: UnitLayer;
  #overviewHexes: Uint16Array = new Uint16Array();
  #overviewPixels!: ImageData;
  /** The first and last row of hexes that the overview shows as they were. */
  #overviewRows: readonly [first: number, last: number] | undefined;
  #overviewPainted = Number.NEGATIVE_INFINITY;
  #seamCamera!: Cameras.Scene2D.Camera;
  #keys: Record<"left" | "right" | "up" | "down", { isDown: boolean }[]> | undefined;
  #drag: { x: number; y: number } | undefined;

  constructor(bridge: EventBridge, signal: AbortSignal, source: MapSource) {
    super("map");
    this.#bridge = bridge;
    this.#signal = signal;
    this.#source = source;
  }

  preload(): void {
    this.load.on("loaderror", () => this.#fail("an asset is missing"));
    this.load.on("filecomplete-json-manifest", (_key: string, _type: string, files: Manifest) => {
      for (const terrain of TERRAINS) {
        this.load.svg(tileName(terrain), assetUrl(files, tileName(terrain)));
      }
      for (const name of ["town.idle", "heraldry.shield", ...SPRITES.map(spriteName)] as const) {
        this.load.svg(name, assetUrl(files, name));
      }
      this.load.json("heraldry", assetUrl(files, "heraldry.colours"));
    });
    this.load.json("manifest", MANIFEST_URL);
  }

  create(): void {
    // Phaser starts asynchronously, so React may have removed the game by now.
    if (this.#ended()) {
      return;
    }
    this.#createTextures();
    this.#seamCamera = this.cameras.add(0, 0, this.scale.width, this.scale.height);
    this.#listen();
    const drawing: MapDrawing = {
      showMap: (map) => this.#show(map),
      showUnits: (units) => this.#units.show(units, performance.now()),
      holdUnits: () => this.#units.hold(),
    };
    this.#source(drawing, this.#signal).catch((error) => this.#fail(error));
  }

  override update(_time: number, delta: number): void {
    if (!this.#map || this.#ended()) {
      return;
    }
    this.#moveByKeys(Math.min(delta, 50));
    const screen = this.#screen();
    this.#view = limitView(this.#view, screen);
    const view = this.#view;
    const { x, y, zoom } = view;

    this.cameras.main.setZoom(zoom).centerOn(x, y);
    const copy = seamCopy(view, screen);
    this.#seamCamera.setVisible(copy !== 0);
    this.#seamCamera.setZoom(zoom).centerOn(x + copy, y);

    this.#placeChunks(this.#map, view, screen);
    this.#placeTowns(this.#map, view, screen);
    this.#units.draw(view, screen, performance.now());
    this.#updateOverview(this.#map, performance.now());

    const state = [x, y, zoom, screen.width, screen.height].join();
    if (state !== this.#sent) {
      this.#sent = state;
      this.#bridge.emit("view", visibleAreas(view, screen));
    }
  }

  #screen(): Size {
    return { width: this.scale.width, height: this.scale.height };
  }

  /** Whether nobody wants the map any more, or it could not load. */
  #ended(): boolean {
    return this.#signal.aborted || this.#failed;
  }

  #fail(reason: unknown): void {
    if (!this.#ended()) {
      this.#failed = true;
      console.error("The map could not load.", reason);
      this.#bridge.emit("failed");
    }
  }

  /** Makes the textures that every map shares. */
  #createTextures(): void {
    const image = (name: AssetName) =>
      this.textures.get(name).getSourceImage() as CanvasImageSource;
    const sheet = this.#canvasTexture("sheet", SHEET_SIZE, SHEET_SIZE);
    this.#colours = drawSheet(
      sheet.context,
      TERRAINS.map((terrain) => image(tileName(terrain))),
    );
    for (let frame = 0; frame <= FOG_FRAME; frame++) {
      const { x, y, width, height } = sheetFrame(frame);
      sheet.add(frame, 0, x, y, width, height);
    }
    sheet.refresh();

    this.#nationColour = nationColours(this.cache.json.get("heraldry") as Heraldry);
    const figures = this.#canvasTexture("units", UNIT_SHEET.width, UNIT_SHEET.height);
    drawUnitSheet(
      figures.context,
      image("heraldry.shield"),
      SPRITES.map((sprite) => image(spriteName(sprite))),
    );
    for (let frame = 0; frame < FRAME_COUNT; frame++) {
      const { x, y, width, height } = unitFrame(frame);
      figures.add(frame, 0, x, y, width, height);
    }
    figures.refresh();
    this.#units = new UnitLayer(this, "units", DEPTH, (owner) => tint(this.#nationColour(owner)));

    // It stays under the tiles, so that their soft edges blend into the right colour.
    this.#overviewHexes = overviewHexes();
    const overview = this.#canvasTexture("overview", OVERVIEW_WIDTH, OVERVIEW_HEIGHT);
    this.#overviewPixels = overview.context.createImageData(OVERVIEW_WIDTH, OVERVIEW_HEIGHT);
    this.add
      .image(0, WORLD_TOP, "overview")
      .setOrigin(0)
      .setDisplaySize(WORLD_WIDTH, WORLD_HEIGHT)
      .setDepth(DEPTH.overview);
  }

  #canvasTexture(key: string, width: number, height: number) {
    const texture = this.textures.createCanvas(key, width, height);
    if (!texture) {
      throw new Error(`the texture ${key} exists already`);
    }
    return texture;
  }

  /** Takes a map in place of the last one. Only what changed is drawn again, once it is visible. */
  #show(map: KnownMap): void {
    if (this.#ended()) {
      return;
    }
    const last = this.#map;
    this.#map = map;
    if (!last) {
      for (let index = 0; index < CHUNK_COUNT; index++) {
        this.#chunks.push({ box: chunkBox(index), landChanged: true, fogChanged: true });
      }
      if (map.home) {
        this.#view = { ...this.#view, ...hexCentre(map.home.col, map.home.row) };
      }
      this.#overviewRows = [0, MAP_ROWS - 1];
      this.#updateOverview(map, performance.now());
      this.#bridge.emit("ready");
      return;
    }

    const { land, fog, rows } = changes(last, map);
    for (const index of land) {
      (this.#chunks[index] as Chunk).landChanged = true;
    }
    for (const index of fog) {
      (this.#chunks[index] as Chunk).fogChanged = true;
    }
    if (rows) {
      const [first, end] = this.#overviewRows ?? rows;
      this.#overviewRows = [Math.min(first, rows[0]), Math.max(end, rows[1])];
    }
    if (map.towns !== last.towns) {
      const towns = new Set(map.towns);
      for (const [town, { marker, name }] of this.#towns) {
        if (!towns.has(town)) {
          marker.destroy();
          name.destroy();
          this.#towns.delete(town);
        }
      }
    }
  }

  /** Paints what changed in the overview, but not more often than it is worth. */
  #updateOverview(map: KnownMap, now: number): void {
    if (!this.#overviewRows || now - this.#overviewPainted < OVERVIEW_PAUSE) {
      return;
    }
    const lines = overviewLines(...this.#overviewRows);
    this.#overviewRows = undefined;
    this.#overviewPainted = now;
    const overview = this.textures.get("overview") as Phaser.Textures.CanvasTexture;
    const image = this.#overviewPixels;
    const { data } = image;
    paintOverview(data, this.#overviewHexes, map, this.#colours, this.#nationColour, lines);
    const [from, to] = lines;
    overview.context.putImageData(image, 0, 0, 0, from, OVERVIEW_WIDTH, to - from);
    overview.refresh();
    this.#bridge.emit("overview", smallCopy(overview.canvas));
  }

  /** Shows the chunks on the screen, and builds those of them that have changed. */
  #placeChunks(map: KnownMap, view: View, screen: Size): void {
    for (const [index, chunk] of this.#chunks.entries()) {
      const visible = view.zoom >= TILES_FROM && isVisible(chunk.box, view, screen);
      if (visible) {
        const layers = this.#buildChunk(chunk, map, index);
        for (const layer of Object.values(layers)) {
          layer.setVisible(layer.memberCount > 0);
        }
      } else if (chunk.layers) {
        for (const layer of Object.values(chunk.layers)) {
          layer.setVisible(false);
        }
      }
    }
  }

  #buildChunk(chunk: Chunk, map: KnownMap, index: number): NonNullable<Chunk["layers"]> {
    const layer = (depth: number) => this.add.spriteGPULayer("sheet", 0).setDepth(depth);
    chunk.layers ??= {
      tiles: layer(DEPTH.terrain),
      borders: layer(DEPTH.borders),
      fog: layer(DEPTH.fog),
    };
    const { tiles, borders, fog } = chunk.layers;
    const scale = 1 / SHEET_SCALE;
    const fill = (layer: GameObjects.SpriteGPULayer, members: Member[]) => {
      layer.resize(members.length, true);
      for (const member of members) {
        layer.addMember({ scaleX: scale, scaleY: scale, ...member });
      }
    };
    if (chunk.landChanged) {
      chunk.landChanged = false;
      fill(
        tiles,
        chunkTiles(map, index).map(({ x, y, terrain }) => ({ x, y, frame: terrain })),
      );
      fill(borders, [
        ...chunkFrontiers(map, index).map(({ x, y, angle, owner }) => ({
          ...{ x, y, rotation: angle, frame: BORDER_FRAME, alpha: 0.9 },
          // Wider than a border, and shorter because it lies inside the hex.
          ...{ scaleX: 1.6 * scale, scaleY: 0.88 * scale },
          ...inColour(tint(this.#nationColour(owner))),
        })),
        ...chunkBorders(map, index).map(({ x, y, angle }) => ({
          ...{ x, y, rotation: angle, frame: BORDER_FRAME, alpha: 0.65 },
          ...inColour(0x3a1f14),
        })),
      ]);
    }
    if (chunk.fogChanged) {
      chunk.fogChanged = false;
      fill(
        fog,
        chunkFog(map, index).map(({ x, y }) => ({ x, y, frame: FOG_FRAME })),
      );
    }
    return chunk.layers;
  }

  /** Shows the towns on the screen, always at the same size. */
  #placeTowns(map: KnownMap, view: View, screen: Size): void {
    let created = 0;
    const visible = new Set<Town>();
    if (view.zoom >= TOWNS_FROM) {
      // Room for a name next to a town that is itself off the screen.
      const margin = 100 / view.zoom;
      for (const town of map.towns) {
        const { x, y } = hexCentre(town.col, town.row);
        const box = { left: x - margin, top: y - margin, width: 2 * margin, height: 2 * margin };
        if (isVisible(box, view, screen)) {
          visible.add(town);
        }
      }
    }
    for (const [town, { marker, name }] of this.#towns) {
      const shown = visible.has(town);
      marker.setVisible(shown);
      name.setVisible(shown && view.zoom >= NAMES_FROM);
    }
    for (const town of visible) {
      let objects = this.#towns.get(town);
      if (!objects) {
        if (created++ >= NEW_TOWNS_PER_FRAME) {
          continue;
        }
        objects = this.#createTown(town);
        this.#towns.set(town, objects);
      }
      const { y } = hexCentre(town.col, town.row);
      const hex = hexIndex(town.col, town.row);
      const owner = map.owner[hex] as number;
      const alpha = map.visible[hex] ? 1 : FADED;
      objects.marker
        .setTint(owner === NO_OWNER ? 0xffffff : tint(this.#nationColour(owner)))
        .setAlpha(alpha);
      objects.name.setAlpha(alpha);
      objects.marker.setScale(Math.min(0.25 / view.zoom, HEX_WIDTH / 128));
      objects.name.setScale(1 / view.zoom).setY(y + Math.min(14 / view.zoom, HEX_HEIGHT / 2));
    }
  }

  #createTown(town: Town): TownObjects {
    const { x, y } = hexCentre(town.col, town.row);
    return {
      marker: this.add.image(x, y, "town.idle").setDepth(DEPTH.towns),
      name: this.add
        .text(x, y, town.name.replace(" (", "\n("), {
          fontFamily: "Georgia, 'Times New Roman', serif",
          fontSize: 13,
          align: "center",
          color: "#1c1b22",
          stroke: "#f6eedb",
          strokeThickness: 3,
        })
        .setOrigin(0.5, 0)
        .setDepth(DEPTH.towns),
    };
  }

  #listen(): void {
    const { input } = this;
    input.on("pointerdown", ({ x, y }: Phaser.Input.Pointer) => {
      this.#drag = { x, y };
    });
    input.on("pointermove", ({ x, y, isDown }: Phaser.Input.Pointer) => {
      if (this.#drag && isDown) {
        this.#view = panBy(this.#view, this.#drag.x - x, this.#drag.y - y, this.#screen());
        this.#drag = { x, y };
      }
    });
    input.on(
      "wheel",
      ({ x, y }: Phaser.Input.Pointer, _over: unknown, _dx: number, deltaY: number) => {
        this.#view = zoomAt(this.#view, wheelFactor(deltaY), { x, y }, this.#screen());
      },
    );

    const { keyboard } = input;
    if (keyboard) {
      // Without capture, or these keys would stop working in the text fields of React.
      const key = (code: string) => keyboard.addKey(code, false);
      this.#keys = {
        left: [key("LEFT"), key("A")],
        right: [key("RIGHT"), key("D")],
        up: [key("UP"), key("W")],
        down: [key("DOWN"), key("S")],
      };
    }
    this.#bridge.on(
      "inputEnabled",
      (enabled) => {
        input.enabled = enabled;
        this.#drag = undefined;
        if (keyboard) {
          keyboard.enabled = enabled;
          keyboard.resetKeys();
        }
      },
      this.#signal,
    );
    this.#bridge.on(
      "centreOn",
      (place) => {
        this.#view = centreOn(this.#view, place, this.#screen());
      },
      this.#signal,
    );
  }

  #moveByKeys(milliseconds: number): void {
    const keys = this.#keys;
    if (!keys) {
      return;
    }
    const pressed = (name: keyof typeof keys) => Number(keys[name].some((key) => key.isDown));
    const dx = pressed("right") - pressed("left");
    const dy = pressed("down") - pressed("up");
    if (dx !== 0 || dy !== 0) {
      const distance = (KEY_SPEED * milliseconds) / Math.hypot(dx, dy);
      this.#view = panBy(this.#view, dx * distance, dy * distance, this.#screen());
    }
  }
}
