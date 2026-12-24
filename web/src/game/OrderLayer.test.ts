import type { Scene } from "phaser";
import { expect, test } from "vitest";
import { HEX_WIDTH, hexCentre, WORLD_WIDTH } from "./hex";
import { OrderLayer } from "./OrderLayer";
import { fakeGraphics } from "./testGraphics";
import { hexIndex, MAP_COLUMNS } from "./worldMap";

function layer() {
  const { graphics, drawn, calls } = fakeGraphics();
  const scene = { add: { graphics: () => graphics } } as unknown as Scene;
  return { orders: new OrderLayer(scene, 1), drawn, calls };
}

test("draws nothing until there is something, and clears what has gone", () => {
  const { orders, drawn, calls } = layer();
  drawn.length = 0;
  orders.draw([], 1);
  expect(drawn).toEqual([]);
  orders.draw([{ x: -10, y: 20, size: 40 }], 2);
  expect(calls("strokeCircle")).toEqual([[WORLD_WIDTH - 10, 20, 21]]);
  orders.draw([], 1);
  expect(calls("clear")).toHaveLength(1);
  expect(calls("strokeCircle")).toEqual([]);
  drawn.length = 0;
  orders.draw([], 1);
  expect(drawn).toEqual([]);
});

test("draws a way the short way round, on both sides of the seam", () => {
  const { orders, calls } = layer();
  const way = [hexIndex(MAP_COLUMNS - 1, 10), hexIndex(0, 10)];
  orders.showWays({ preview: [], routes: [way, []] });
  orders.draw([], 1);
  const from = hexCentre(MAP_COLUMNS - 1, 10);
  expect(calls("moveTo")).toEqual([
    [from.x, from.y],
    [from.x - WORLD_WIDTH, from.y],
  ]);
  expect(calls("lineTo")[0]).toEqual([from.x + HEX_WIDTH, from.y]);
  expect(calls("fillCircle")).toHaveLength(2);
  // And westward over the seam.
  orders.showWays({ preview: [way.toReversed()], routes: [] });
  orders.draw([], 1);
  expect(calls("moveTo")).toHaveLength(2);
  expect(calls("lineTo")[0]?.[0]).toBe(hexCentre(0, 10).x - HEX_WIDTH);
});

test("draws the box on both sides of the seam", () => {
  const { orders, calls } = layer();
  orders.showBox({ left: -50, top: 0, width: 100, height: 10 });
  orders.draw([], 1);
  expect(calls("strokeRect")).toEqual([
    [-50, 0, 100, 10],
    [WORLD_WIDTH - 50, 0, 100, 10],
  ]);
});
