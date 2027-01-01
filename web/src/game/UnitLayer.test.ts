import type { Scene } from "phaser";
import { expect, test } from "vitest";
import type { Drawable } from "./figures";
import { HEX_WIDTH, hexCentre, WORLD_WIDTH } from "./hex";
import type { SeenUnits } from "./mapSource";
import { UnitLayer } from "./UnitLayer";
import {
  badgeFrame,
  DOT_FRAME,
  kindFrame,
  letterFrame,
  OWN_DOT_FRAME,
  PLATE_FRAME,
} from "./unitSheet";
import { hexIndex } from "./worldMap";

interface Member {
  frame: number;
  x: number;
  y: number;
  alpha: number;
  scaleX: number;
  tintTopLeft: number;
}

/** Holds members like a SpriteGPULayer, which drops those that it has no room for. */
class FakeLayer {
  members: Member[] = [];
  fills = 0;
  constructor(public size: number) {}
  get memberCount() {
    return this.members.length;
  }
  setDepth = () => this;
  resize(size: number, _clear: true) {
    this.size = size;
    this.members = [];
    this.fills++;
  }
  removeMembers(_index: number, count: number) {
    expect(count).toBe(this.members.length);
    this.members = [];
    this.fills++;
  }
  addMember(member: Member) {
    expect(this.members.length).toBeLessThan(this.size);
    this.members.push(member);
  }
}

const screen = { width: 1000, height: 600 };
const camera = { ...hexCentre(20, 20), zoom: 1 };
const unit = (column: number, row = 20, owner = "ming", type = "pikemen"): Drawable => ({
  ...{ column, row, owner, type },
});

function start() {
  const layers: FakeLayer[] = [];
  const scene = {
    add: {
      spriteGPULayer: (_texture: string, size: number) => {
        const layer = new FakeLayer(size);
        layers.push(layer);
        return layer;
      },
    },
  };
  const units = new UnitLayer(
    scene as unknown as Scene,
    "units",
    { units: 2, lastSeen: 1 },
    (owner) => owner,
  );
  const [remembered, live] = layers as [FakeLayer, FakeLayer];
  const seen: SeenUnits = {
    ...{ tick: 10, nation: "ming", units: new Map(), lastSeen: new Map(), towns: new Set() },
    ownerNumber: (nation) => (nation === "ming" ? 1 : 2),
    fresh: true,
  };
  let last = seen;
  const show = (changes: Partial<SeenUnits>, now: number) => {
    last = { ...last, fresh: false, ...changes };
    units.show(last, now);
  };
  show({ fresh: true }, 2000);
  const plates = () => live.members.filter(({ frame }) => frame === PLATE_FRAME);
  return { units, live, remembered, show, plates };
}

test("draws a plate in the colour of the owner, the shape of the class, the letter of the nation and the number", () => {
  const { units, live, show } = start();
  show(
    {
      units: new Map([
        [1n, unit(20)],
        [2n, unit(20)],
        [3n, unit(21, 20, "mali", "archers")],
      ]),
    },
    2200,
  );
  units.draw(camera, screen, 2200);
  expect(live.members.map(({ frame }) => frame)).toEqual([
    ...[PLATE_FRAME, kindFrame(0, true), letterFrame(1), badgeFrame(2)],
    ...[PLATE_FRAME, kindFrame(1, false), letterFrame(2)],
  ]);
  const [own, shape] = live.members;
  expect(own).toMatchObject({ ...hexCentre(20, 20), alpha: 1, tintTopLeft: 1 });
  expect(shape?.tintTopLeft).toBe(0xffffff);
  expect(live.members[4]?.tintTopLeft).toBe(2);
});

test("remembered units are faint, and stay where they were seen", () => {
  const { units, live, remembered, show } = start();
  const there = unit(22, 20, "mali");
  show({ lastSeen: new Map([[hexIndex(22, 20), [there, there]]]) }, 2200);
  units.draw(camera, screen, 2200);
  expect(live.members).toEqual([]);
  expect(remembered.members).toHaveLength(4);
  expect(remembered.members[0]).toMatchObject(hexCentre(22, 20));
  expect(remembered.members.every(({ alpha }) => alpha < 0.7)).toBe(true);
  // A live unit of the same kind next to it changes nothing about it.
  const before = remembered.members;
  show({ units: new Map([[1n, unit(23, 20, "mali")]]) }, 2400);
  units.draw(camera, screen, 2400);
  expect(remembered.members).toEqual(before);
});

test("draws again only while something moves", () => {
  const { units, live, show, plates } = start();
  show({ units: new Map([[1n, unit(20)]]), tick: 11 }, 2200);
  units.draw(camera, screen, 2200);
  const fills = live.fills;
  units.draw(camera, screen, 2216);
  show({ tick: 12 }, 2400);
  units.draw({ ...camera, x: camera.x + 50 }, screen, 2400);
  expect(live.fills).toBe(fills);

  show({ tick: 13, units: new Map([[1n, unit(21)]]) }, 2600);
  const xs: number[] = [];
  for (let now = 2600; now < 3300; now += 16) {
    units.draw(camera, screen, now);
    xs.push(plates()[0]?.x ?? Number.NaN);
  }
  expect(xs.every((x, i) => i === 0 || x >= (xs[i - 1] ?? 0))).toBe(true);
  expect(new Set(xs).size).toBeGreaterThan(8);
  expect(xs.at(-1)).toBe(hexCentre(21, 20).x);
  const after = live.fills;
  units.draw(camera, screen, 3400);
  expect(live.fills).toBe(after);
});

test("stands still while the view is out of date", () => {
  const { units, show, plates } = start();
  show({ units: new Map([[1n, unit(20)]]), tick: 11 }, 2200);
  show({ units: new Map([[1n, unit(21)]]), tick: 12 }, 2400);
  units.draw(camera, screen, 2700);
  const [before] = plates();
  expect(before?.x).toBeGreaterThan(hexCentre(20, 20).x);
  units.hold();
  units.draw(camera, screen, 2800);
  units.draw(camera, screen, 9000);
  expect(plates()[0]).toEqual(before);
  show({ units: new Map([[1n, unit(24)]]), tick: 50, fresh: true }, 9100);
  units.draw(camera, screen, 9100);
  expect(plates()[0]?.x).toBe(hexCentre(24, 20).x);
});

test("figures make room for another little by little", () => {
  const { units, show, plates } = start();
  show({ units: new Map([[1n, unit(20)]]), tick: 11 }, 2200);
  units.draw(camera, screen, 2200);
  const alone = plates()[0];
  const both = new Map([
    [1n, unit(20)],
    [2n, unit(20, 20, "mali")],
  ]);
  show({ units: both, tick: 12 }, 2400);
  units.draw(camera, screen, 2416);
  const [first, second] = plates();
  expect(first?.x).toBeLessThan(alone?.x ?? 0);
  units.draw(camera, screen, 2432);
  expect(plates()[0]?.x).toBeLessThan(first?.x ?? 0);
  units.draw(camera, screen, 4000);
  units.draw(camera, screen, 4016);
  const [left, right] = plates();
  expect(left?.scaleX).toBe(right?.scaleX);
  expect((left?.x ?? 0) + (right?.x ?? 0)).toBeCloseTo(2 * hexCentre(20, 20).x);
  // The new one was in its place from the start.
  expect(second).toEqual(right);
});

test("holds what is near the screen, and more when the camera goes on", () => {
  const { units, live, show, plates } = start();
  const away = (screens: number) => Math.round((screens * screen.width) / HEX_WIDTH);
  show(
    {
      units: new Map([
        [1n, unit(20)],
        [2n, unit(20 + away(0.6))],
        [3n, unit(20 + away(2))],
      ]),
    },
    2200,
  );
  units.draw(camera, screen, 2200);
  expect(plates()).toHaveLength(2);
  const moved = { ...camera, x: camera.x + 2 * screen.width };
  units.draw(moved, screen, 2216);
  expect(plates().map(({ x }) => x)).toEqual([hexCentre(20 + away(2), 20).x]);
  const south = { ...moved, y: moved.y + 2 * screen.height };
  units.draw(south, screen, 2232);
  expect(plates()).toEqual([]);
  const { fills } = live;
  units.draw(south, { width: 1000, height: 700 }, 2248);
  units.draw(south, { width: 1100, height: 700 }, 2264);
  expect(live.fills).toBe(fills + 2);
});

test("shows units on both sides of the seam", () => {
  const { units, show, plates } = start();
  show(
    {
      units: new Map([
        [1n, unit(1)],
        [2n, unit(358)],
      ]),
    },
    2200,
  );
  units.draw({ ...camera, x: WORLD_WIDTH - 10 }, screen, 2200);
  expect(plates()).toHaveLength(2);
});

test("units become dots when they would be too small, but never vanish", () => {
  const { units, live, show } = start();
  show(
    {
      units: new Map([
        [1n, unit(20)],
        [2n, unit(21, 20, "mali")],
      ]),
    },
    2200,
  );
  units.draw({ ...camera, zoom: 0.2 }, screen, 2200);
  expect(live.members.map(({ frame }) => frame)).toEqual([OWN_DOT_FRAME, DOT_FRAME]);
  const near = live.members[0]?.scaleX ?? 0;
  units.draw({ ...camera, zoom: 0.05 }, screen, 2216);
  expect(live.members[0]?.scaleX).toBeGreaterThan(near);
});

test("several nations that share a place have no colour", () => {
  const { units, plates, show } = start();
  const types = ["pikemen", "archers", "lancers", "bombards", "galleys"];
  show({ units: new Map(types.map((type, i) => [BigInt(i), unit(20, 20, "mali", type)])) }, 2200);
  units.draw(camera, screen, 2200);
  expect(plates().map(({ tintTopLeft }) => tintTopLeft)).toEqual([2, 2, 2, 0xffffff]);
});

test("a town that is found makes the units on its hex step aside", () => {
  const { units, plates, show } = start();
  const lastSeen = new Map();
  show({ units: new Map([[1n, unit(20)]]), lastSeen }, 2200);
  units.draw(camera, screen, 2200);
  show({ towns: new Set([hexIndex(20, 20)]) }, 2400);
  units.draw(camera, screen, 2400);
  units.draw(camera, screen, 5000);
  expect(plates()[0]?.x).not.toBe(hexCentre(20, 20).x);
});

test("finds the own units under the pointer, in a box and by their IDs", () => {
  const { units, show } = start();
  show(
    {
      units: new Map([
        [1n, unit(20)],
        [2n, unit(20)],
        [3n, unit(21, 20, "mali")],
        [4n, unit(25)],
      ]),
    },
    2200,
  );
  units.draw(camera, screen, 2200);
  const here = hexCentre(20, 20);
  expect(units.pick(here, 1, 0)).toEqual([1n, 2n]);
  expect(units.pick({ x: here.x + WORLD_WIDTH, y: here.y }, 1, 0)).toEqual([1n, 2n]);
  expect(units.pick(hexCentre(21, 20), 1, 0)).toEqual([]); // Not the player's.
  // Beside the figure but on its hex, and then off the hex.
  expect(units.pick({ x: here.x, y: here.y + 30 }, 1, 0)).toEqual([1n, 2n]);
  expect(units.pick({ x: here.x, y: here.y + 45 }, 1, 0)).toEqual([]);
  expect(units.pick({ x: here.x, y: here.y + 45 }, 1, 50)).toEqual([1n, 2n]);
  // As dots when zoomed far out.
  expect(units.pick(here, 0.1, 0)).toEqual([1n, 2n]);

  const box = { left: here.x - 10, top: here.y - 10, width: 7 * HEX_WIDTH, height: 20 };
  expect(units.inBox(box, 1).sort()).toEqual([1n, 2n, 4n]);
  expect(units.inBox({ ...box, left: box.left - WORLD_WIDTH, width: 20 }, 1)).toEqual([1n, 2n]);
  expect(units.inBox({ ...box, top: here.y + 5 }, 1)).toEqual([]);

  expect(units.marks(new Set([2n, 3n]), 1)).toMatchObject([
    { x: here.x, y: here.y },
    { x: hexCentre(21, 20).x },
  ]);
});

test("draws no unit that is aboard a ship, and does not pick it", () => {
  const { units, show, plates } = start();
  const ship = unit(20, 20, "ming", "galleons");
  show(
    {
      units: new Map([
        [1n, ship],
        [2n, { ...unit(20), aboard: 1n }],
      ]),
    },
    2000,
  );
  units.draw(camera, screen, 2000);
  expect(plates()).toHaveLength(1);
  const centre = hexCentre(20, 20);
  expect(units.pick(centre, camera.zoom, 40)).toEqual([1n]);
  expect(units.pick({ x: centre.x + HEX_WIDTH / 2 - 1, y: centre.y }, camera.zoom, 0)).toEqual([
    1n,
  ]);
});

test("says where the figure of a unit is, also as a dot, and not for one that is not on the map", () => {
  const { units, show } = start();
  expect(units.has(1n)).toBe(false);
  show(
    {
      units: new Map([
        [1n, unit(20, 20, "ming", "galleons")],
        [2n, { ...unit(20), aboard: 1n }],
        [3n, unit(20, 20, "mali")],
      ]),
    },
    2000,
  );
  units.draw(camera, screen, 2000);
  const { x, y } = hexCentre(20, 20);
  expect(units.figure(1n, 1)).toEqual({ x: x - 15, y, size: 32 });
  expect(units.figure(3n, 1)).toEqual({ x: x + 15, y, size: 32 });
  expect(units.figure(1n, 0.1)).toEqual({ x, y, size: 70 });
  // A unit that is gone has no figure, but the place where it would be.
  expect(units.place({ column: 20, row: 20 }, 0.1)).toEqual({ x, y, size: 70 });
  expect(units.place({ column: 20, row: 20 }, 1)).toEqual({ x, y, size: 46 });
  expect([2n, 9n].map((id) => units.figure(id, 1))).toEqual([undefined, undefined]);
  expect([2n, 9n].map((id) => units.has(id))).toEqual([true, false]);
});
