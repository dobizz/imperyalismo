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
import { CHUNK_COUNT, changedChunks, chunkBorders, chunkBox, chunkTiles } from "./chunks";
import { HEX_HEIGHT, HEX_WIDTH, hexCentre, WORLD_HEIGHT, WORLD_TOP, WORLD_WIDTH } from "./hex";
import type { MapSource } from "./mapSource";
import {
  BORDER_FRAME,
  type Colour,
  drawSheet,
  OVERVIEW_HEIGHT,
  OVERVIEW_WIDTH,
  overviewHexes,
  paintOverview,
  SHEET_SCALE,
  SHEET_SIZE,
  sheetFrame,
} from "./tileSheet";
import { type KnownMap, TERRAINS, type Town } from "./worldMap";

/**
 * What lies above what. Units (P3-14) belong between towns and fog, and fog (P3-12) above units.
 * Objects have one place in the world, from 0 to WORLD_WIDTH. The seam camera shows the copies.
 */
export const DEPTH = { overview: 0, terrain: 10, borders: 20, towns: 30, units: 40, fog: 50 };

/** The camera at the start, over the Mediterranean, until the player's capital is known. */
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
/** Drawing a name takes long, so only a few are made in each frame. */
const NEW_TOWNS_PER_FRAME = 4;

interface Chunk {
  box: Box;
  tiles: GameObjects.SpriteGPULayer;
  borders: GameObjects.SpriteGPULayer;
}

interface TownObjects {
  marker: GameObjects.Image;
  name: GameObjects.Text;
}

const tileName = (terrain: (typeof TERRAINS)[number]): AssetName => `tile.${terrain}`;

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
  #overviewHexes: Uint16Array = new Uint16Array();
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
      this.load.svg("town.idle", assetUrl(files, "town.idle"));
    });
    this.load.json("manifest", MANIFEST_URL);
  }

  create(): void {
    // Phaser starts asynchronously, so React may have removed the game by now.
    if (this.#ended()) {
      return;
    }
    this.#createSheet();
    this.#seamCamera = this.cameras.add(0, 0, this.scale.width, this.scale.height);
    this.#listen();
    this.#source((map) => this.#show(map), this.#signal).catch((error) => this.#fail(error));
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

    for (const chunk of this.#chunks) {
      const visible = zoom >= TILES_FROM && isVisible(chunk.box, view, screen);
      chunk.tiles.setVisible(visible);
      chunk.borders.setVisible(visible);
    }
    this.#placeTowns(this.#map.towns, view, screen);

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
  #createSheet(): void {
    const sheet = this.#canvasTexture("sheet", SHEET_SIZE, SHEET_SIZE);
    const images = TERRAINS.map(
      (terrain) => this.textures.get(tileName(terrain)).getSourceImage() as CanvasImageSource,
    );
    this.#colours = drawSheet(sheet.context, images);
    for (let frame = 0; frame <= BORDER_FRAME; frame++) {
      const { x, y, width, height } = sheetFrame(frame);
      sheet.add(frame, 0, x, y, width, height);
    }
    sheet.refresh();

    // It stays under the tiles, so that their soft edges blend into the right colour.
    this.#overviewHexes = overviewHexes();
    this.#canvasTexture("overview", OVERVIEW_WIDTH, OVERVIEW_HEIGHT);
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

  /** Draws a map in place of the last one. Only what changed is built again. */
  #show(map: KnownMap): void {
    if (this.#ended()) {
      return;
    }
    const first = this.#map === undefined;
    if (first) {
      this.#createChunks();
    }
    for (const index of changedChunks(this.#map, map)) {
      this.#buildChunk(this.#chunks[index] as Chunk, map, index);
    }
    this.#map = map;
    for (const [town, { marker, name }] of this.#towns) {
      if (!map.towns.includes(town)) {
        marker.destroy();
        name.destroy();
        this.#towns.delete(town);
      }
    }

    const overview = this.textures.get("overview") as Phaser.Textures.CanvasTexture;
    const image = overview.context.createImageData(OVERVIEW_WIDTH, OVERVIEW_HEIGHT);
    paintOverview(image.data, this.#overviewHexes, map.terrain, this.#colours);
    overview.context.putImageData(image, 0, 0);
    overview.refresh();
    this.#bridge.emit("overview", smallCopy(overview.canvas));
    if (first) {
      this.#bridge.emit("ready");
    }
  }

  #createChunks(): void {
    for (let index = 0; index < CHUNK_COUNT; index++) {
      this.#chunks.push({
        box: chunkBox(index),
        tiles: this.add.spriteGPULayer("sheet", 0).setDepth(DEPTH.terrain),
        borders: this.add.spriteGPULayer("sheet", 0).setDepth(DEPTH.borders),
      });
    }
  }

  #buildChunk(chunk: Chunk, map: KnownMap, index: number): void {
    const scale = 1 / SHEET_SCALE;
    const fill = (
      layer: GameObjects.SpriteGPULayer,
      members: Partial<Types.GameObjects.SpriteGPULayer.Member>[],
    ) => {
      layer.resize(members.length, true);
      for (const member of members) {
        layer.addMember({ ...member, scaleX: scale, scaleY: scale });
      }
    };
    fill(
      chunk.tiles,
      chunkTiles(map, index).map(({ x, y, terrain }) => ({ x, y, frame: terrain })),
    );
    fill(
      chunk.borders,
      chunkBorders(map, index).map(({ x, y, angle }) => ({
        x,
        y,
        rotation: angle,
        frame: BORDER_FRAME,
        alpha: 0.65,
        tintTopLeft: 0x3a1f14,
        tintTopRight: 0x3a1f14,
        tintBottomLeft: 0x3a1f14,
        tintBottomRight: 0x3a1f14,
      })),
    );
  }

  /** Shows the towns on the screen, always at the same size. */
  #placeTowns(towns: readonly Town[], view: View, screen: Size): void {
    let created = 0;
    const visible = new Set<Town>();
    if (view.zoom >= TOWNS_FROM) {
      // Room for a name next to a town that is itself off the screen.
      const margin = 100 / view.zoom;
      for (const town of towns) {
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
