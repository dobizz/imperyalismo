import { create } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import { TERRAINS } from "../../game/worldMap";
import { ViewSnapshotSchema } from "../../net/gen/imperyalismo/v1/server_pb";
import { fromSnapshot } from "../../net/view";
import { hexesOf, LAND_LOOK, SEA_LOOK, SUPPLY_OVERLAY } from "./supply";

test("reads the stretches of hexes", () => {
  expect(hexesOf([3, 2, 4, 1])).toEqual([3, 4, 9]);
  expect(hexesOf([3])).toEqual([]);
});

test("colours what supply reaches of the hexes that the player knows", () => {
  const [plains, coast] = ["plains", "coast"].map((name) => TERRAINS.indexOf(name as "coast"));
  const view = fromSnapshot(
    create(ViewSnapshotSchema, {
      hexes: [{ column: 0, row: 0, terrain: [plains, plains, coast, coast] as number[] }],
      supplyReach: { land: [1, 5], sea: [0, 3] },
    }),
  );
  expect(SUPPLY_OVERLAY.areas(view)).toEqual([
    { look: LAND_LOOK, hexes: [1] },
    { look: SEA_LOOK, hexes: [2] },
  ]);
  expect(SUPPLY_OVERLAY.parts(view)).toEqual([view.hexes, view.supplyReach]);
  expect(SUPPLY_OVERLAY.areas({ ...view, supplyReach: null })).toEqual([]);
  expect(SUPPLY_OVERLAY.areas(null)).toEqual([]);
});
