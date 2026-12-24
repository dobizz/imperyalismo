import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import type { Browser, Page } from "@playwright/test";
import { hexCentre, type Place } from "../../web/src/game/hex";
import { homeOf } from "../../web/src/game/home";
import { decodeMessage, encodeClientMessage, hexDistance } from "../../web/src/game/testView";
import { MAP_COLUMNS, TERRAINS } from "../../web/src/game/worldMap";
import { CommandResultCode } from "../../web/src/net/gen/imperyalismo/v1/server_pb";
import { applyDelta, fromSnapshot, type Unit, type View } from "../../web/src/net/view";
import { chooseName, collectErrors, expect, signIn, test } from "./fixtures";

// Three players in one match: Portugal moves a unit, Castile and Aragon can see part of its way, and
// Japan is on the other side of the world. The server of this test trains archers in a minute and marches
// them fast, see quickContent.ts.

const SECOND = 1000;
/** Three browsers draw maps at once, which a busy machine does slowly. */
const PATIENCE = 30 * SECOND;
const COAST = TERRAINS.indexOf("coast");
/** The zoom at which a match starts. */
const ZOOM = 0.75;
const program = fileURLToPath(new URL("../../server/bin/e2edb", import.meta.url));

/** What a player receives over the game socket, and the view that it adds up to. */
function follow(page: Page) {
  const seen = {
    view: undefined as View | undefined,
    /** Every state that each unit was in, as the messages say. */
    units: [] as Unit[],
    /** How many messages said something about a unit. */
    aboutUnits: 0,
  };
  page.on("websocket", (socket) =>
    socket.on("framereceived", ({ payload }) => {
      const message = decodeMessage(payload as Buffer);
      if (message.case === "viewSnapshot") {
        const { units, lastSeenUnits } = message.value;
        seen.aboutUnits += units.length + lastSeenUnits.length;
        seen.view = fromSnapshot(message.value);
      } else if (message.case === "viewDelta" && seen.view) {
        const { units, movedUnits, removedUnits, lastSeenUnits } = message.value;
        seen.aboutUnits +=
          units.length + movedUnits.length + removedUnits.length + lastSeenUnits.length;
        seen.view = applyDelta(seen.view, message.value);
      } else {
        return;
      }
      for (const unit of seen.view.units.values()) {
        if (seen.units.at(-1) !== unit) {
          seen.units.push(unit);
        }
      }
    }),
  );
  return seen;
}

/** Signs a player in on a page and lets them pick a nation later. */
async function player(page: Page, username: "alice" | "bob" | "carol", name: string) {
  await page.goto("/");
  await signIn(page, username);
  await chooseName(page, name);
  const { account } = await (await page.request.get("/api/account/export")).json();
  // The game would sell this. The test writes it into its own database, which the server reads.
  const database = (JSON.parse(process.env.E2E_DATABASE_URLS ?? "") as string[]).at(-1) ?? "";
  execFileSync(program, ["premium", database, account.id]);
}

async function another(browser: Browser, baseURL: string) {
  const context = await browser.newContext({ baseURL });
  const page = await context.newPage();
  const errors = collectErrors(page);
  return {
    page,
    async close() {
      await context.close();
      expect(errors, "the page reported errors").toEqual([]);
    },
  };
}

async function call(page: Page, origin: string, method: "post" | "put", path: string, data = {}) {
  const response = await page.request[method](path, { data, headers: { Origin: origin } });
  expect(response.ok(), await response.text()).toBe(true);
  return response.json();
}

/**
 * Recruits archers in the player's home with a socket of the test, because there is no screen for it yet.
 * It returns the home.
 */
async function recruit(page: Page, origin: string, match: string): Promise<Place> {
  const { ticket } = await call(page, origin, "post", `/api/matches/${match}/ticket`);
  const socket = new WebSocket(`${origin.replace("http", "ws")}/ws/matches/${match}`, {
    protocols: ["imperyalismo.v1", `ticket.${ticket}`],
    headers: { origin },
  } as unknown as string[]);
  socket.binaryType = "arraybuffer";
  try {
    return await new Promise<Place>((resolve, reject) => {
      let home: Place | undefined;
      socket.onerror = () => reject(new Error("the socket failed"));
      socket.onopen = () =>
        socket.send(encodeClientMessage({ case: "hello", value: { protocolVersion: 1 } }));
      socket.onmessage = ({ data }) => {
        const message = decodeMessage(new Uint8Array(data as ArrayBuffer));
        if (message.case === "viewSnapshot" && !home) {
          const view = fromSnapshot(message.value);
          const { col, row } = homeOf(view) ?? { col: 0, row: 0 };
          home = { column: col, row };
          const province = view.hexes[row]?.[col]?.province ?? "";
          socket.send(
            encodeClientMessage({
              case: "command",
              value: {
                clientCommandId: crypto.randomUUID(),
                intention: { case: "recruitUnit", value: { province, unit: "archers" } },
              },
            }),
          );
        } else if (message.case === "commandResult" && home) {
          if (message.value.code === CommandResultCode.ACCEPTED) {
            resolve(home);
          } else {
            reject(new Error(`recruiting was refused with ${message.value.code}`));
          }
        }
      };
    });
  } finally {
    socket.close();
  }
}

/** A hex of land well inside what the watcher sees, a few steps from home. */
function target(watcher: View, home: Place): Place {
  const visible = ({ column, row }: Place) => {
    const hex = watcher.hexes[row]?.[(column + MAP_COLUMNS) % MAP_COLUMNS];
    return !!hex?.visible && hex.terrain < COAST;
  };
  let best: (Place & { score: number }) | undefined;
  for (let row = home.row - 5; row <= home.row + 5; row++) {
    for (let column = home.column - 7; column <= home.column + 7; column++) {
      const steps = hexDistance(home, { column, row });
      if (steps >= 3 && steps <= 6 && visible({ column, row })) {
        const around = [-1, 0, 1].flatMap((up) =>
          [-1, 0, 1].filter((east) => visible({ column: column + east, row: row + up })),
        );
        const score = 10 * around.length - steps;
        if (!best || score > best.score) {
          best = { column, row, score };
        }
      }
    }
  }
  if (!best) {
    throw new Error("the watcher sees no land near the home of the mover");
  }
  return best;
}

test("a unit moves for its player, is seen by a neighbour and by nobody far away", async ({
  page,
  browser,
  baseURL: url,
}, testInfo) => {
  test.setTimeout(180 * SECOND);
  const baseURL = url ?? "";
  const neighbour = await another(browser, baseURL);
  const stranger = await another(browser, baseURL);
  const mover = follow(page);
  const watcher = follow(neighbour.page);
  const far = follow(stranger.page);
  await player(page, "alice", "Lapulapu");
  await player(neighbour.page, "bob", "Humabon");
  await player(stranger.page, "carol", "Sulayman");

  const { id } = await call(page, baseURL, "post", "/api/matches", {
    name: "Marching",
    duration_days: 7,
    max_seats: 3,
  });
  const nations = [
    [page, "portugal"],
    [neighbour.page, "castile_and_aragon"],
    [stranger.page, "japan"],
  ] as const;
  for (const [who, nation] of nations) {
    if (who !== page) {
      await call(who, baseURL, "post", `/api/matches/${id}/join`);
    }
    await call(who, baseURL, "put", `/api/matches/${id}/nation`, { nation });
  }
  await call(page, baseURL, "post", `/api/matches/${id}/start`);
  await expect
    .poll(async () => (await (await page.request.get(`/api/matches/${id}`)).json()).status, {
      timeout: 30 * SECOND,
    })
    .toBe("running");
  await Promise.all([neighbour.page.goto(`/match/${id}`), stranger.page.goto(`/match/${id}`)]);
  let home: Place | undefined;
  await expect(async () => {
    home = await recruit(page, baseURL, id);
  }).toPass({ timeout: 20 * SECOND });
  const from = home as Place;

  await page.goto(`/match/${id}`);
  await expect(page.getByLabel("Minimap")).toBeVisible({ timeout: PATIENCE });
  // Training ends with the first minute of the match.
  await expect.poll(() => mover.view?.units.size, { timeout: 90 * SECOND }).toBe(1);
  await expect
    .poll(() => watcher.view?.hexes[from.row]?.[from.column], { timeout: PATIENCE })
    .toBeTruthy();
  const to = target(watcher.view as View, from);

  // The map starts with the home in the middle of the screen.
  const screen = page.viewportSize() ?? { width: 0, height: 0 };
  const middle = { x: screen.width / 2, y: screen.height / 2 };
  const onScreen = ({ column, row }: Place) => {
    const [a, b] = [hexCentre(from.column, from.row), hexCentre(column, row)];
    return { x: middle.x + (b.x - a.x) * ZOOM, y: middle.y + (b.y - a.y) * ZOOM };
  };
  await page.mouse.click(middle.x, middle.y);
  await expect(page.getByText("1 unit selected")).toBeVisible({ timeout: PATIENCE });
  await page.getByRole("button", { name: "Move", exact: true }).click();
  const goal = onScreen(to);
  await page.mouse.move(goal.x, goal.y);
  await expect(page.getByText("No known way there.")).toHaveCount(0);
  await page.screenshot({ path: testInfo.outputPath("path-preview.png") });
  await page.keyboard.press("Escape");
  await page.mouse.click(goal.x, goal.y, { button: "right" });

  const [id1] = [...(mover.view as View).units.keys()];
  const at = (view: View | undefined) => {
    const [unit] = [...(view?.units.values() ?? [])];
    return unit && `${unit.column},${unit.row}${unit.step ? " marching" : ""}`;
  };
  await expect
    .poll(() => mover.view?.units.get(id1 as bigint)?.route?.length, { timeout: PATIENCE })
    .toBeGreaterThan(1);
  await page.screenshot({ path: testInfo.outputPath("marching.png") });
  const there = `${to.column},${to.row}`;
  await expect.poll(() => at(mover.view), { timeout: 45 * SECOND }).toBe(there);
  await expect.poll(() => at(watcher.view), { timeout: PATIENCE }).toBe(there);
  await page.screenshot({ path: testInfo.outputPath("arrived.png") });
  await neighbour.page.screenshot({ path: testInfo.outputPath("seen-by-neighbour.png") });

  // The neighbour saw it on its way, hex by hex, and never learned where it was going.
  const positions = new Set(watcher.units.map(({ column, row }) => `${column},${row}`));
  expect(positions.size).toBeGreaterThan(1);
  expect(watcher.units.some(({ step }) => step)).toBe(true);
  expect(watcher.units.filter(({ route }) => route)).toEqual([]);
  // The stranger has had the same time, and nothing about any unit ever reached that browser.
  const now = watcher.view?.tick ?? 0;
  await expect.poll(() => far.view?.tick, { timeout: PATIENCE }).toBeGreaterThanOrEqual(now);
  expect(far.aboutUnits).toBe(0);
  expect(watcher.aboutUnits).toBeGreaterThan(1);

  await neighbour.close();
  await stranger.close();
});
