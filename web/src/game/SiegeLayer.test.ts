import type { Scene } from "phaser";
import { expect, test, vi } from "vitest";
import { hexCentre } from "./hex";
import { SiegeLayer } from "./SiegeLayer";
import { fakeGraphics } from "./testGraphics";
import { hexIndex } from "./worldMap";

function start() {
  const { graphics, drawn, calls } = fakeGraphics();
  const texts: { words: string; visible: boolean; y: number }[] = [];
  const text = vi.fn(() => {
    const state = { words: "", visible: false, y: 0 };
    texts.push(state);
    const one = {
      setText: (words: string) => Object.assign(state, { words }) && one,
      setVisible: (visible: boolean) => Object.assign(state, { visible }) && one,
      setPosition: (_x: number, y: number) => Object.assign(state, { y }) && one,
      setScale: () => one,
      setOrigin: () => one,
      setDepth: () => one,
    };
    return one;
  });
  const scene = { add: { graphics: () => graphics, text } } as unknown as Scene;
  return { layer: new SiegeLayer(scene, 50), drawn, calls, texts };
}

const siege = { hex: hexIndex(3, 4), own: true, done: 0.5, text: "1 min" };
const occupation = { hex: hexIndex(8, 4), own: false, text: "2 min" };

test("fills a ring as a siege goes on, and closes that of an occupation", () => {
  const { layer, calls, texts } = start();
  const { x, y } = hexCentre(3, 4);
  layer.show([siege, occupation]);
  layer.draw(1);
  expect(calls("arc")).toEqual([[x, y, expect.any(Number), -Math.PI / 2, -Math.PI / 2 + Math.PI]]);
  expect(calls("strokeCircle")).toHaveLength(3); // Both tracks and the whole ring.
  expect(texts.map(({ words }) => words)).toEqual(["1 min", "2 min"]);

  layer.show([{ ...siege, done: 0 }]);
  layer.draw(1);
  expect(calls("arc")).toEqual([]);
  expect(texts.map(({ visible }) => visible)).toEqual([true, false]);
});

test("draws again only when something has changed", () => {
  const { layer, drawn, calls, texts } = start();
  layer.show([siege]);
  layer.draw(1);
  drawn.length = 0;
  layer.draw(1);
  expect(drawn).toEqual([]);
  // Far away the ring stays large enough to see.
  layer.draw(0.1);
  expect(calls("strokeCircle")[0]?.[2]).toBe(110);
  expect(texts).toHaveLength(1);
});
