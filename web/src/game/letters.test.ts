import { expect, test } from "vitest";
import { hexCentre, WORLD_WIDTH } from "./hex";
import { letterPlaces, withRoom } from "./letters";
import { plainMap } from "./testMap";
import { hexIndex } from "./worldMap";

test("a nation has its letter at the town in the middle of its towns, also over the seam", () => {
  const map = plainMap("plains");
  const place = (owner: number, col: number, row = 20) => {
    map.owner[hexIndex(col, row)] = owner;
    return { name: "", col, row };
  };
  const towns = [
    place(1, 358),
    place(1, 1),
    place(1, 4),
    place(2, 50),
    place(17, 60),
    place(0, 70),
  ];
  const places = letterPlaces({ ...map, towns });
  expect([...places.keys()]).toEqual([1, 2]);
  expect(places.get(1)).toEqual(hexCentre(1, 20));
  expect(places.get(2)).toEqual(hexCentre(50, 20));
});

test("letters that would cover another one are left out, the later seats first", () => {
  const places = new Map([
    [3, { x: 105, y: 100 }],
    [1, { x: 100, y: 100 }],
    [2, { x: 100, y: 125 }],
    [4, { x: WORLD_WIDTH - 5, y: 125 }],
    [5, { x: 5, y: 125 }],
  ]);
  expect([...withRoom(places, 20).keys()]).toEqual([1, 2, 4]);
  expect(withRoom(places, 1).size).toBe(5);
});
