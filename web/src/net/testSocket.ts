/** A game socket and messages for tests. */
import { create, fromBinary, type MessageInitShape, toBinary } from "@bufbuild/protobuf";
import { type ClientMessage, ClientMessageSchema } from "./gen/imperyalismo/v1/client_pb";
import { ServerMessageSchema, Terrain } from "./gen/imperyalismo/v1/server_pb";

export type FromServer = MessageInitShape<typeof ServerMessageSchema>["message"];

export class FakeSocket {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 3;
  /** Every socket that was made, oldest first. */
  static all: FakeSocket[] = [];

  readyState = FakeSocket.CONNECTING;
  binaryType = "blob";
  sent: ClientMessage["message"][] = [];
  onopen: (() => void) | null = null;
  onmessage: ((event: { data: unknown }) => void) | null = null;
  onclose: ((event: { code: number }) => void) | null = null;

  constructor(
    readonly url: string,
    readonly protocols: string[],
  ) {
    FakeSocket.all.push(this);
  }

  send(data: Uint8Array) {
    this.sent.push(fromBinary(ClientMessageSchema, data).message);
  }

  close() {
    this.readyState = FakeSocket.CLOSED;
  }

  open() {
    this.readyState = FakeSocket.OPEN;
    this.onopen?.();
  }

  receive(message: FromServer) {
    const data = toBinary(ServerMessageSchema, create(ServerMessageSchema, { message }));
    this.onmessage?.({ data: data.slice().buffer });
  }

  /** The other side ends the connection. */
  drop(code: number) {
    this.readyState = FakeSocket.CLOSED;
    this.onclose?.({ code });
  }

  /** The IDs of the commands that were sent, in order. */
  get commandIds(): string[] {
    return this.sent.flatMap((m) => (m.case === "command" ? [m.value.clientCommandId] : []));
  }

  get pings(): number {
    return this.sent.filter((m) => m.case === "ping").length;
  }
}

export function snapshot(sequence = 1, tick = 10): FromServer {
  return {
    case: "viewSnapshot",
    value: {
      sequence,
      tick,
      nation: "ming",
      hexes: [
        {
          column: 0,
          row: 0,
          province: "a",
          visible: true,
          owner: "ming",
          terrain: [Terrain.PLAINS],
        },
        {
          column: 1,
          row: 0,
          province: "b",
          lastSeenTick: 5,
          terrain: [Terrain.HILLS, Terrain.OCEAN],
        },
      ],
      towns: [{ column: 0, row: 0 }],
      units: [{ id: 7n, column: 0, row: 0, owner: "ming", type: "militia" }],
      lastSeenUnits: [{ column: 1, row: 0, owner: "mali", type: "cavalry" }],
    },
  };
}

export function delta(sequence: number, tick = 10 + sequence, changes: object = {}): FromServer {
  return { case: "viewDelta", value: { sequence, tick, ...changes } };
}
