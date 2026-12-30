import { expect, test, vi } from "vitest";
import { KINDS, SPRITES } from "./figures";
import { SEATS } from "./heraldry";
import {
  badgeFrame,
  drawUnitSheet,
  FRAME_COUNT,
  kindFrame,
  letterFrame,
  UNIT_SHEET,
  unitFrame,
} from "./unitSheet";

test("the frames are whole, on the sheet and apart", () => {
  const frames = Array.from({ length: FRAME_COUNT }, (_, frame) => unitFrame(frame));
  for (const [i, a] of frames.entries()) {
    expect(Object.values(a).every(Number.isInteger)).toBe(true);
    expect(Math.min(a.x, a.y)).toBeGreaterThanOrEqual(0);
    expect(a.x + a.width).toBeLessThanOrEqual(UNIT_SHEET.width);
    expect(a.y + a.height).toBeLessThanOrEqual(UNIT_SHEET.height);
    for (const b of frames.slice(i + 1)) {
      const gapX = Math.max(a.x, b.x) - Math.min(a.x + a.width, b.x + b.width);
      const gapY = Math.max(a.y, b.y) - Math.min(a.y + a.height, b.y + b.height);
      expect(Math.max(gapX, gapY)).toBeGreaterThanOrEqual(6);
    }
  }
});

test("every kind and number has a frame of its own, and large numbers share one", () => {
  const kinds = Array.from({ length: KINDS }, (_, kind) => kind);
  const frames = [
    ...kinds.flatMap((kind) => [kindFrame(kind, false), kindFrame(kind, true)]),
    ...Array.from({ length: 99 }, (_, i) => badgeFrame(i + 2)),
    ...Array.from({ length: SEATS }, (_, i) => letterFrame(i + 1)),
  ];
  expect(new Set(frames).size).toBe(frames.length);
  expect(Math.max(...frames)).toBe(FRAME_COUNT - 1);
  expect(badgeFrame(3000)).toBe(badgeFrame(100));
});

test("draws each sprite once for foreign units and once for the player's own", () => {
  const drawImage = vi.fn();
  const fillText = vi.fn();
  const context = new Proxy({ drawImage, fillText } as Record<string, unknown>, {
    get: (target, name: string) => target[name] ?? (() => {}),
    set: () => true,
  });
  const shield = document.createElement("img");
  const sprites = SPRITES.map(() => document.createElement("img"));
  drawUnitSheet(context as unknown as CanvasRenderingContext2D, shield, sprites);
  const drawn = drawImage.mock.calls.map(([image]) => image);
  for (const sprite of sprites) {
    expect(drawn.filter((image) => image === sprite)).toHaveLength(2);
  }
  const texts = fillText.mock.calls.map(([text]) => text);
  expect(texts).toHaveLength(99 + SEATS);
  expect([texts[0], texts[98], texts[99], texts.at(-1)]).toEqual(["2", "99+", "A", "P"]);
});
