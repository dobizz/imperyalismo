import type { Page, WebSocketRoute } from "@playwright/test";
import type { Place } from "../../web/src/game/hex";
import {
  decodeClientMessage,
  encodeMessage,
  hexDistance,
  type SentHex,
  type SentSnapshot,
  sentHexes,
} from "../../web/src/game/testView";
import { TERRAIN_LETTERS } from "../../web/src/game/worldMap";
import type { Command } from "../../web/src/net/gen/imperyalismo/v1/client_pb";
import { CommandResultCode } from "../../web/src/net/gen/imperyalismo/v1/server_pb";
import type { Nation } from "./fixtures";
import { world } from "./pixels";

// The game server cannot make units for a player yet. So a test can play the server instead: it
// answers the socket of the real client, which needs no hook for that.

export const ID = "01890a5d-ac96-774b-bcce-b302099a8057";
/** Algiers, with land and sea around it. */
export const HOME: Place = { column: 172, row: 46 };

export type Level = "unexplored" | "explored" | "visible";
export interface Sight {
  /** How many steps from HOME the player has explored, and how many the player sees. */
  explored: number;
  visible: number;
}
export const SIGHT: Sight = { explored: 7, visible: 3 };

export function levelOf(place: Place, { explored, visible }: Sight): Level {
  const distance = hexDistance(place, HOME);
  return distance > explored ? "unexplored" : distance > visible ? "explored" : "visible";
}

/** The index of the terrain of a hex in the public geography. */
export const terrainAt = ({ column, row }: Place) =>
  TERRAIN_LETTERS.indexOf(world.terrain[row]?.[column] ?? "");
export const isLand = (place: Place) => terrainAt(place) < TERRAIN_LETTERS.indexOf("c");

/** What the player's nation, `ming`, knows. Its land ends at the column east of HOME. */
export function snapshot(
  changes: SentSnapshot = {},
  sight = SIGHT,
  hex: (place: Place) => Partial<SentHex> = () => ({}),
): SentSnapshot {
  return {
    sequence: 1,
    tick: 100,
    nation: "ming",
    hexes: sentHexes((place) => {
      const level = levelOf(place, sight);
      const nation = place.column <= HOME.column + 1 ? "ming" : "mali";
      return level === "unexplored"
        ? undefined
        : {
            terrain: terrainAt(place),
            province: isLand(place) ? `p${Math.floor(place.column / 4)}` : "sea",
            visible: level === "visible",
            owner: isLand(place) ? nation : "",
            ...hex(place),
          };
    }),
    towns: [HOME],
    ...changes,
  };
}

/**
 * Answers everything that the page of a match asks for. Call it before the page opens. The player has `ming`, and
 * nations have no names, unless the test says otherwise.
 */
export async function playServer(
  page: Page,
  first: () => SentSnapshot,
  { nation = "ming", nations = [] }: { nation?: string; nations?: Nation[] } = {},
) {
  const seat = (seat_no: number, nation: string) => ({ seat_no, nation, you: seat_no === 1 });
  await page.route(`**/api/matches/${ID}`, (route) =>
    route.fulfill({
      json: {
        id: ID,
        name: "Test match",
        status: "running",
        seats: [seat(1, nation), seat(2, "mali")],
      },
    }),
  );
  await page.route("**/api/nations", (route) => route.fulfill({ json: { nations } }));
  // The requests that wait while the connection is lost.
  let waiting: (() => Promise<void>)[] | undefined;
  await page.route("**/ticket", async (route) => {
    const answer = () => route.fulfill({ status: 201, json: { ticket: "t" } });
    if (waiting) {
      waiting.push(answer);
    } else {
      await answer();
    }
  });
  const open = new Set<WebSocketRoute>();
  let sockets = 0;
  let pings = 0;
  const commands: Command["intention"][] = [];
  await page.routeWebSocket(/\/ws\/matches\//, (socket) => {
    sockets++;
    open.add(socket);
    socket.onClose(() => open.delete(socket));
    // The first message is the greeting. Every command after it is accepted, and changes nothing.
    socket.onMessage((message) => {
      const sent = decodeClientMessage(Buffer.from(message));
      if (sent.case === "command") {
        commands.push(sent.value.intention);
        const result = { clientCommandId: sent.value.clientCommandId, tick: 101 };
        const code = CommandResultCode.ACCEPTED;
        socket.send(
          Buffer.from(encodeMessage({ case: "commandResult", value: { ...result, code } })),
        );
        return;
      }
      if (sent.case === "ping") {
        pings++;
        // The client gives up a connection that says nothing for 15 seconds, which a test on a slow machine takes.
        const { nonce } = sent.value;
        socket.send(Buffer.from(encodeMessage({ case: "pong", value: { nonce, tick: 101 } })));
        return;
      }
      if (sent.case !== "hello") {
        return;
      }
      socket.send(Buffer.from(encodeMessage({ case: "viewSnapshot", value: first() })));
    });
  });
  return {
    send(message: Parameters<typeof encodeMessage>[0]) {
      const bytes = Buffer.from(encodeMessage(message));
      for (const socket of open) {
        socket.send(bytes);
      }
    },
    /** The connection is lost, and stays lost until {@link reconnect}. */
    async disconnect() {
      waiting = [];
      await Promise.all([...open].map((socket) => socket.close()));
      open.clear();
    },
    async reconnect() {
      const answers = waiting ?? [];
      waiting = undefined;
      await Promise.all(answers.map((answer) => answer()));
    },
    /** How often the client has asked for a sign of life. */
    pings: () => pings,
    /** What the player has ordered so far. */
    commands,
    /** How many sockets were opened so far, and how many still are. */
    sockets: () => ({ all: sockets, open: open.size }),
  };
}
