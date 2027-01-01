import type { GameObjects, Scene, Types } from "phaser";
import { type Box, isVisible, type Size, type View, wrap } from "./camera";
import { ALONE, arrange, type Drawable, type Figure, type Slot } from "./figures";
import { seatLetter } from "./heraldry";
import { HEX_WIDTH, hexIndexAt, type Place, type Point, placeCentre, shortWay } from "./hex";
import type { SeenUnits } from "./mapSource";
import { Motion } from "./motion";
import {
  badgeFrame,
  DOT_FRAME,
  FIGURE_PIXELS,
  kindFrame,
  letterFrame,
  OWN_DOT_FRAME,
  PLATE_FRAME,
} from "./unitSheet";
import { hexIndex, NO_OWNER } from "./worldMap";

/** Below this zoom, at 20 pixels for a hex, each figure is only a dot. */
const FIGURES_FROM = 0.32;
/** The diameter of a dot in the world, and the least on the screen. */
const DOT = 0.7 * HEX_WIDTH;
const SMALLEST_DOT = 7;
/** The size of the number on a figure, on the scale of the figures. */
const BADGE_SIZE = 50;
/** Units that are remembered are as faint as this. */
const FADED = 0.55;
/** How fast a figure makes room for others on its hex: most of the way in this many milliseconds. */
const MAKE_ROOM = 90;
/**
 * The part of the world that is drawn, in screens. It is larger than the screen, so that moving the
 * camera a little changes nothing.
 */
const DRAWN_SCREENS = 1.5;

const dotSize = (zoom: number) => Math.max(DOT, SMALLEST_DOT / zoom);

type Layer = GameObjects.SpriteGPULayer;
/** A unit of the view with its ID, which says where it is drawn. */
type Live = Drawable & { readonly id: bigint };

/** Draws units: those in view where Motion says, and those seen last faded and standing still. */
export class UnitLayer {
  readonly #live: Layer;
  readonly #remembered: Layer;
  readonly #tint: (owner: number) => number;
  readonly #motion = new Motion<bigint>();
  #seen: SeenUnits | undefined;
  #figures: Figure<Live>[] = [];
  #memories: Figure[] = [];
  /** Where each unit stands on its hex just now, on its way to the slot of its figure. */
  #spots = new Map<bigint, Slot>();
  #lastFrame = 0;
  /** The figures must be put together again. */
  #regroup = false;
  /** What the layers hold is not what they should show. */
  #changed = false;
  #drawnFor: { view: View; screen: Size } | undefined;

  constructor(
    scene: Scene,
    texture: string,
    depth: { units: number; lastSeen: number },
    tint: (owner: number) => number,
  ) {
    this.#remembered = scene.add.spriteGPULayer(texture, 1).setDepth(depth.lastSeen);
    this.#live = scene.add.spriteGPULayer(texture, 1).setDepth(depth.units);
    this.#tint = tint;
  }

  show(seen: SeenUnits, now: number): void {
    const last = this.#seen;
    this.#seen = seen;
    this.#motion.receive(seen.units, seen.tick, now, seen.fresh);
    const townsChanged = seen.towns !== last?.towns;
    if (seen.fresh) {
      this.#spots.clear();
    }
    if (seen.fresh || townsChanged || seen.units !== last?.units) {
      this.#regroup = true;
    }
    if (townsChanged || seen.lastSeen !== last?.lastSeen) {
      this.#memories = arrange([...seen.lastSeen.values()].flat(), seen);
      this.#changed = true;
    }
  }

  hold(): void {
    this.#motion.hold();
  }

  /** Draws the next frame. It costs next to nothing if no unit moves and the camera stays near. */
  draw(view: View, screen: Size, now: number): void {
    const passed = Math.max(0, now - this.#lastFrame);
    this.#lastFrame = now;
    const wasMoving = this.#motion.moving;
    if (this.#motion.advance(now) || this.#regroup) {
      this.#group();
    }
    if (this.#makeRoom(passed) || wasMoving || this.#changed || this.#cameraLeft(view, screen)) {
      this.#changed = false;
      this.#drawnFor = { view, screen };
      const near = this.#near();
      fill(this.#live, this.#members(this.#figures, near, view.zoom, 1));
      fill(this.#remembered, this.#members(this.#memories, near, view.zoom, FADED));
    }
  }

  /**
   * The player's own units of the figure at a place in the world, or else those that stand on the hex
   * there, whose figure makes room for a town. `reach` is how far from its middle a small figure can
   * still be hit.
   */
  pick(place: Point, zoom: number, reach: number): bigint[] {
    let nearest = Number.POSITIVE_INFINITY;
    let picked: Live[] = [];
    for (const { units, x, y, size } of this.#spread(zoom)) {
      const distance = Math.hypot(shortWay(x, place.x), place.y - y);
      if (units.some(({ owner }) => owner === this.#seen?.nation) && distance < nearest) {
        if (distance <= Math.max(size / 2, reach)) {
          nearest = distance;
          picked = units;
        }
      }
    }
    if (picked.length > 0) {
      return this.#own(picked);
    }
    const hex = hexIndexAt(wrap(place.x), place.y);
    const there: Live[] = [];
    this.#seen?.units.forEach((unit, id) => {
      if (!unit.aboard && hexIndex(unit.column, unit.row) === hex) {
        there.push({ id, ...unit });
      }
    });
    return this.#own(there);
  }

  /** Whether the newest view has a unit. */
  has(id: bigint): boolean {
    return this.#seen?.units.has(id) ?? false;
  }

  /** Where the figure of a unit is drawn now, and how large. Missing for one that is not on the map. */
  figure(id: bigint, zoom: number): Slot | undefined {
    const spot = this.#spots.get(id);
    if (!spot) {
      return undefined;
    }
    const { x, y } = this.#motion.position(id);
    return zoom < FIGURES_FROM
      ? { x, y, size: dotSize(zoom) }
      : { x: x + spot.x, y: y + spot.y, size: spot.size };
  }

  /** Where the figure of a unit would be drawn that is alone on a hex. */
  place(hex: Place, zoom: number): Slot {
    return { ...placeCentre(hex), size: zoom < FIGURES_FROM ? dotSize(zoom) : ALONE.size };
  }

  /** The player's own units whose figure has its middle in a box, which may reach over the seam. */
  inBox(box: Box, zoom: number): bigint[] {
    return this.#spread(zoom).flatMap(({ units, x, y }) =>
      wrap(x - box.left) <= box.width && y >= box.top && y <= box.top + box.height
        ? this.#own(units)
        : [],
    );
  }

  /** Where the figures are that have one of these units, and how large they are. */
  marks(ids: ReadonlySet<bigint>, zoom: number): { x: number; y: number; size: number }[] {
    return this.#spread(zoom).filter(({ units }) => units.some(({ id }) => ids.has(id)));
  }

  #own(units: readonly Live[]): bigint[] {
    return units.flatMap(({ id, owner }) => (owner === this.#seen?.nation ? [id] : []));
  }

  /** Each figure in view where it is drawn now. */
  #spread(zoom: number) {
    return this.#figures.map(({ units }) => {
      const [{ id }] = units as [Live];
      const place = this.#motion.position(id);
      if (zoom < FIGURES_FROM) {
        return { units, ...place, size: dotSize(zoom) };
      }
      const { x, y, size } = this.#spots.get(id) as Slot;
      return { units, x: place.x + x, y: place.y + y, size };
    });
  }

  #group(): void {
    this.#regroup = false;
    this.#changed = true;
    const seen = this.#seen as SeenUnits;
    const units: Live[] = [];
    for (const [id, { column, row, owner, type, aboard }] of seen.units) {
      if (!aboard) {
        // A passenger is not on the map.
        units.push({ id, column, row, owner, type });
      }
    }
    this.#figures = arrange(units, seen, ({ id }) => this.#motion.way(id));
    const spots = new Map<bigint, Slot>();
    for (const { units, slot } of this.#figures) {
      const [first] = units as [Live];
      const spot = { ...(this.#spots.get(first.id) ?? slot) };
      for (const { id } of units) {
        spots.set(id, spot);
      }
    }
    this.#spots = spots;
  }

  /** Moves figures towards their slots. Returns whether one has moved. */
  #makeRoom(passed: number): boolean {
    let moved = false;
    const part = 1 - Math.exp(-passed / MAKE_ROOM);
    for (const { units, slot } of this.#figures) {
      const spot = this.#spots.get((units as [Live])[0].id) as Slot;
      const { x, y, size } = spot;
      if (x !== slot.x || y !== slot.y || size !== slot.size) {
        moved = true;
        const near = Math.abs(x - slot.x) + Math.abs(y - slot.y) + Math.abs(size - slot.size) < 0.5;
        spot.x = near ? slot.x : x + (slot.x - x) * part;
        spot.y = near ? slot.y : y + (slot.y - y) * part;
        spot.size = near ? slot.size : size + (slot.size - size) * part;
      }
    }
    return moved;
  }

  /** Whether the camera shows something that the layers do not hold, or at another scale. */
  #cameraLeft(view: View, screen: Size): boolean {
    const last = this.#drawnFor;
    if (
      !last ||
      last.view.zoom !== view.zoom ||
      last.screen.width !== screen.width ||
      last.screen.height !== screen.height
    ) {
      return true;
    }
    const spare = (DRAWN_SCREENS - 1) / 2 / view.zoom;
    return (
      Math.abs(view.x - last.view.x) > spare * screen.width ||
      Math.abs(view.y - last.view.y) > spare * screen.height
    );
  }

  /** Returns a check whether something at a place in the world must be in the layers. */
  #near(): (place: Point) => boolean {
    const { view, screen } = this.#drawnFor as { view: View; screen: Size };
    const larger = {
      width: DRAWN_SCREENS * screen.width,
      height: DRAWN_SCREENS * screen.height,
    };
    return ({ x, y }) =>
      isVisible(
        { left: x - HEX_WIDTH, top: y - HEX_WIDTH, width: 2 * HEX_WIDTH, height: 2 * HEX_WIDTH },
        view,
        larger,
      );
  }

  *#members(
    figures: readonly (Figure | Figure<Live>)[],
    near: (place: Point) => boolean,
    zoom: number,
    alpha: number,
  ): Generator<Partial<Types.GameObjects.SpriteGPULayer.Member>> {
    for (const { kind, owner, own, units, slot } of figures) {
      const [first] = units as [Drawable | Live];
      const isLive = "id" in first;
      const place = isLive ? this.#motion.position(first.id) : placeCentre(first);
      if (!near(place)) {
        continue;
      }
      const tint = owner === NO_OWNER ? 0xffffff : this.#tint(owner);
      if (zoom < FIGURES_FROM) {
        const size = dotSize(zoom);
        yield sprite(own ? OWN_DOT_FRAME : DOT_FRAME, place, size, alpha, tint);
        continue;
      }
      const { x, y, size } = isLive ? (this.#spots.get(first.id) as Slot) : slot;
      const middle = { x: place.x + x, y: place.y + y };
      yield sprite(PLATE_FRAME, middle, size, alpha, tint);
      yield sprite(kindFrame(kind, own), middle, size, alpha);
      if (seatLetter(owner)) {
        const corner = { x: middle.x - size * 0.34, y: middle.y - size * 0.36 };
        yield sprite(letterFrame(owner), corner, BADGE_SIZE, alpha);
      }
      if (units.length > 1) {
        const corner = { x: middle.x + size * 0.32, y: middle.y + size * 0.36 };
        yield sprite(badgeFrame(units.length), corner, BADGE_SIZE, alpha);
      }
    }
  }
}

function sprite(
  frame: number,
  { x, y }: Point,
  size: number,
  alpha: number,
  tint = 0xffffff,
): Partial<Types.GameObjects.SpriteGPULayer.Member> {
  const scale = size / FIGURE_PIXELS;
  return {
    ...{ frame, x, y, alpha, scaleX: scale, scaleY: scale },
    ...{ tintTopLeft: tint, tintTopRight: tint, tintBottomLeft: tint, tintBottomRight: tint },
  };
}

/** Replaces what a layer holds. It keeps its memory, because units come and go all the time. */
function fill(
  layer: Layer,
  members: Iterable<Partial<Types.GameObjects.SpriteGPULayer.Member>>,
): void {
  const all = [...members];
  if (all.length > layer.size) {
    layer.resize(Math.ceil(all.length * 1.5), true);
  } else {
    layer.removeMembers(0, layer.memberCount);
  }
  for (const member of all) {
    layer.addMember(member);
  }
}
