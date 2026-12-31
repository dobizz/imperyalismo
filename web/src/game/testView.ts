/** Views as the server sends them, for tests here and for the browser tests. */
import { create, fromBinary, type MessageInitShape, toBinary } from "@bufbuild/protobuf";
import { ClientMessageSchema } from "../net/gen/imperyalismo/v1/client_pb";
import {
  type HexRunSchema,
  ServerMessageSchema,
  type Terrain,
  type UnitSchema,
  type ViewSnapshotSchema,
} from "../net/gen/imperyalismo/v1/server_pb";
import type { Place } from "./hex";
import { MAP_COLUMNS, MAP_ROWS } from "./worldMap";

export type SentSnapshot = MessageInitShape<typeof ViewSnapshotSchema>;
export type SentUnit = MessageInitShape<typeof UnitSchema>;

export function encodeMessage(message: MessageInitShape<typeof ServerMessageSchema>["message"]) {
  return toBinary(ServerMessageSchema, create(ServerMessageSchema, { message }));
}

export function decodeMessage(bytes: Uint8Array) {
  return fromBinary(ServerMessageSchema, bytes).message;
}

export const decodeClientMessage = (bytes: Uint8Array) =>
  fromBinary(ClientMessageSchema, bytes).message;

export function encodeClientMessage(
  message: MessageInitShape<typeof ClientMessageSchema>["message"],
) {
  return toBinary(ClientMessageSchema, create(ClientMessageSchema, { message }));
}

/** The number of steps between two hexes, the short way round the world. */
export function hexDistance(a: Place, b: Place): number {
  // Cube coordinates, as usual for hexes. Odd rows sit half a hex further east.
  const across = ({ column, row }: Place) => column - (row - (row % 2)) / 2;
  const rows = b.row - a.row;
  return Math.min(
    ...[-MAP_COLUMNS, 0, MAP_COLUMNS].map((shift) => {
      const columns = across(b) + shift - across(a);
      return Math.max(Math.abs(rows), Math.abs(columns), Math.abs(rows + columns));
    }),
  );
}

export interface SentHex {
  terrain: Terrain;
  province: string;
  visible: boolean;
  owner?: string;
}

/** Makes the runs of a snapshot from a function that says what the player knows of each hex. */
export function sentHexes(known: (place: Place) => SentHex | undefined) {
  const runs: MessageInitShape<typeof HexRunSchema>[] = [];
  for (let row = 0; row < MAP_ROWS; row++) {
    for (let column = 0; column < MAP_COLUMNS; column++) {
      const hex = known({ column, row });
      if (hex) {
        const { terrain, visible } = hex;
        runs.push({ ...hex, column, row, terrain: [terrain], lastSeenTick: visible ? 0 : 5 });
      }
    }
  }
  return runs;
}
