import type { Scene } from "phaser";
import { expect, test, vi } from "vitest";
import { attackSound, FightLayer } from "./FightLayer";
import type { FightEvent } from "./fights";
import type { Slot } from "./figures";
import { HEX_WIDTH, WORLD_WIDTH } from "./hex";

const DAMAGE = 2;
const ATTACK = 1;
const screen = { width: 1000, height: 600 };
const view = { x: 1000, y: 1000, zoom: 1 };

/** Records how an image is drawn, and counts how often anything is set. */
class FakeImage {
  visible = true;
  depth = 0;
  x = 0;
  y = 0;
  scale = 0;
  rotation = 0;
  alpha = 0;
  constructor(readonly frame: number) {}
  setDepth = (depth: number) => Object.assign(this, { depth });
  setVisible = (visible: boolean) => Object.assign(this, { visible });
  setPosition = (x: number, y: number) => Object.assign(this, { x, y });
  setScale = (scale: number) => Object.assign(this, { scale });
  setRotation = (rotation: number) => Object.assign(this, { rotation });
  setAlpha = (alpha: number) => Object.assign(this, { alpha });
}

function start(figures: Record<string, Slot>, still = false) {
  const images: FakeImage[] = [];
  const image = vi.fn((_x: number, _y: number, _texture: string, frame: number) => {
    const made = new FakeImage(frame);
    images.push(made);
    return made;
  });
  const play = vi.fn();
  const layer = new FightLayer(
    { add: { image } } as unknown as Scene,
    "effects",
    { damage: 1, attacks: 2 },
    {
      figure: (id) => figures[String(id)],
      place: ({ column }) => ({ ...here, x: here.x + column }),
      play,
      still: { matches: still },
    },
  );
  layer.draw(view, screen, 0);
  const shown = () => images.filter(({ visible }) => visible);
  return { layer, image, images, play, shown };
}

const here: Slot = { x: 1000, y: 1000, size: 46 };
const there: Slot = { x: 1000 + HEX_WIDTH, y: 1000, size: 46 };
const damage: FightEvent = { kind: "damage", unit: 1n };
const attack: FightEvent = { kind: "attack", unit: 1n, target: 2n, by: "ranged" };

test("marks damage and a rout around the figure and under it", () => {
  const { layer, shown, play } = start({ 1: here });
  layer.show([{ kind: "rout", unit: 1n }, damage], 10);
  expect(shown()).toEqual([]);
  layer.draw(view, screen, 16);
  expect(shown()).toMatchObject([
    { frame: 0, x: 1000, y: 1000, depth: 1 },
    { frame: DAMAGE, x: 1000, y: 1000, depth: 1 },
  ]);
  for (const { scale } of shown()) {
    expect(scale * 128).toBeGreaterThan(here.size);
  }
  expect(play.mock.calls).toEqual([
    ["sound.combat.rout", 1n],
    ["sound.combat.hit", 1n],
  ]);
  layer.draw(view, screen, 800);
  expect(shown()).toMatchObject([{ frame: 0 }]);
  layer.draw(view, screen, 2100);
  expect(shown()).toEqual([]);
});

test("marks where a unit was that is not on the map any more, without a sound", () => {
  const { layer, shown, play } = start({});
  layer.show([{ kind: "loss", unit: 1n, at: { column: 0, row: 4 } }], 10);
  layer.draw(view, screen, 16);
  expect(shown()).toMatchObject([{ frame: 3, x: 1000, y: 1000, depth: 1 }]);
  expect((shown()[0]?.scale ?? 0) * 128).toBeGreaterThan(here.size);
  expect(play).not.toHaveBeenCalled();
  layer.draw(view, screen, 3100);
  expect(shown()).toEqual([]);
});

test("an attack points from one unit to the other and shows between them", () => {
  const { layer, shown, play } = start({ 1: here, 2: there });
  layer.show([attack], 10);
  layer.draw(view, screen, 16);
  const [mark] = shown() as [FakeImage];
  expect(mark).toMatchObject({ frame: ATTACK, rotation: 0, depth: 2 });
  expect(play).toHaveBeenCalledExactlyOnceWith("sound.combat.shot", 1n);
  // The shape of a class fills two thirds of a figure.
  const reach = (0.66 * here.size) / 2;
  for (const now of [16, 360, 700]) {
    layer.draw(view, screen, now);
    const half = (mark.scale * 128) / 2;
    expect(mark.x - half).toBeGreaterThanOrEqual(here.x + reach);
    expect(mark.x + half).toBeLessThanOrEqual(there.x - reach);
  }
});

test("an attack goes the short way round the world", () => {
  const { layer, shown } = start({
    1: { ...here, x: 10 },
    2: { ...here, x: WORLD_WIDTH - 54, size: 30 },
  });
  const near = { ...view, x: 0 };
  layer.draw(near, screen, 5);
  layer.show([attack], 10);
  layer.draw(near, screen, 16);
  const [mark] = shown() as [FakeImage];
  expect(Math.abs(mark.rotation)).toBeCloseTo(Math.PI);
  expect(mark.x).toBeGreaterThan(WORLD_WIDTH - 64);
});

test("marks and plays nothing off the screen or for units that are not on the map", () => {
  const { layer, shown, play } = start({ 1: here, 3: { ...here, x: 3000 } });
  layer.show([attack, { ...damage, unit: 3n }, { ...damage, unit: 4n }], 10);
  layer.draw(view, screen, 16);
  expect(shown()).toEqual([]);
  expect(play).not.toHaveBeenCalled();
});

test("leaves out an attack that would be too small to read", () => {
  const { layer, shown } = start({ 1: here, 2: there });
  layer.show([attack, damage], 10);
  layer.draw({ ...view, zoom: 0.15 }, screen, 16);
  expect(shown()).toMatchObject([{ frame: DAMAGE }]);
});

test("forgets what happened while the page was hidden", () => {
  const { layer, shown, play } = start({ 1: here });
  layer.show([damage], 5000);
  layer.draw(view, screen, 5010);
  expect(shown()).toEqual([]);
  expect(play).not.toHaveBeenCalled();
});

test("a mark stays where it began", () => {
  const figures: Record<string, Slot> = { 1: here };
  const { layer, shown } = start(figures);
  layer.show([damage], 10);
  layer.draw(view, screen, 16);
  delete figures["1"];
  layer.draw(view, screen, 300);
  expect(shown()).toMatchObject([{ x: here.x, y: here.y }]);
});

test("without motion the marks neither move nor fade", () => {
  const { layer, shown } = start({ 1: here, 2: there }, true);
  layer.show([attack, damage], 10);
  layer.draw(view, screen, 16);
  const before = shown().map((mark) => ({ ...mark }));
  expect(before).toHaveLength(2);
  layer.draw(view, screen, 1200);
  expect(shown()).toMatchObject(before.map(({ x, y, scale, alpha }) => ({ x, y, scale, alpha })));
});

test("a long battle of 200 units makes no object after the start", () => {
  const figures: Record<string, Slot> = {};
  const events: FightEvent[] = [];
  for (let i = 0; i < 200; i++) {
    const x = 600 + (i % 20) * 40;
    figures[i] = { x, y: 800 + Math.floor(i / 20) * 40, size: 28 };
    events.push({ kind: "damage", unit: BigInt(i) });
    events.push({ kind: "attack", unit: BigInt(i), target: BigInt(i ^ 1), by: "infantry" });
    events.push({ kind: "rout", unit: BigInt(i) });
    events.push({ kind: "loss", unit: BigInt(i), at: { column: i, row: 0 } });
  }
  const { layer, image, images, shown } = start(figures);
  const made = image.mock.calls.length;
  const objects = [...images];
  let most = 0;
  for (let frame = 1; frame <= 60 * 20; frame++) {
    const now = (frame * 1000) / 60;
    if (frame % 60 === 1) {
      layer.show(events, now);
    }
    layer.draw(view, screen, now);
    most = Math.max(most, shown().length);
  }
  expect(image.mock.calls.length).toBe(made);
  expect(images).toEqual(objects);
  expect(made).toBe(480);
  // Every unit has its marks, but routs and losses have a limit that they reach here.
  expect(most).toBe(480);
});

test.each([
  ["infantry", "sound.combat.melee"],
  ["cavalry", "sound.combat.melee"],
  ["ranged", "sound.combat.shot"],
  ["artillery", "sound.combat.cannon"],
  ["navy", "sound.combat.cannon"],
])("%s sounds like %s", (name, expected) => {
  expect(attackSound(name)).toBe(expected);
});
