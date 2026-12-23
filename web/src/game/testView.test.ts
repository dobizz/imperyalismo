import { fromBinary } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import { ServerMessageSchema } from "../net/gen/imperyalismo/v1/server_pb";
import { hexCentre } from "./hex";
import { decodeMessage, encodeClientMessage, encodeMessage, hexDistance } from "./testView";
import { MAP_COLUMNS } from "./worldMap";

test("counts the steps between hexes, also over the seam", () => {
  const from = { column: 0, row: 5 };
  expect(hexDistance(from, from)).toBe(0);
  expect(hexDistance(from, { column: 4, row: 5 })).toBe(4);
  expect(hexDistance(from, { column: MAP_COLUMNS - 1, row: 5 })).toBe(1);
  // Neighbours are those hexes whose middles are the width of a hex apart.
  for (const row of [4, 5, 6]) {
    for (const column of [9, 10, 11]) {
      const [a, b] = [hexCentre(10, 5), hexCentre(column, row)];
      const near = Math.hypot(a.x - b.x, a.y - b.y) < 65;
      expect(hexDistance({ column: 10, row: 5 }, { column, row }) <= 1).toBe(near);
    }
  }
});

test("a message has the bytes that the client reads", () => {
  const bytes = encodeMessage({ case: "pong", value: { nonce: 3, tick: 9 } });
  expect(fromBinary(ServerMessageSchema, bytes).message).toMatchObject({
    ...{ case: "pong", value: { nonce: 3, tick: 9 } },
  });
});

test("reads what it writes, and writes what a client sends", () => {
  const sent = encodeMessage({ case: "viewSnapshot", value: { nation: "ming" } });
  expect(decodeMessage(sent)).toMatchObject({ case: "viewSnapshot", value: { nation: "ming" } });
  expect(
    encodeClientMessage({ case: "hello", value: { protocolVersion: 1 } }).length,
  ).toBeGreaterThan(0);
});
