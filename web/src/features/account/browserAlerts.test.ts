import { renderHook } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { request } from "../../net/api";
import { SolvencyStage } from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";
import { diplomaticView, paper } from "../diplomacy/testDiplomacy";
import { economy, FakeStore } from "../economy/testEconomy";
import { siege } from "../military/testMilitary";
import { AWAY_TICKS } from "../report/away";
import { choicesOf, permission, useBrowserAlerts, WINDOW } from "./browserAlerts";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

/** What the browser shows. */
let shown: { body?: string | undefined; tag?: string | undefined }[];
let last: FakeNotification | undefined;
class FakeNotification {
  static permission: NotificationPermission = "granted";
  static broken = false;
  onclick?: () => void;
  close = vi.fn();
  constructor(_title: string, { body, tag }: NotificationOptions) {
    if (FakeNotification.broken) {
      throw new TypeError("only for service workers");
    }
    shown.push({ body, tag });
    last = this;
  }
}

const everything = ["war", "siege", "insolvency", "proposal"];
let settings: Record<string, unknown>;
let hidden: boolean;
let store: FakeStore;

beforeEach(() => {
  vi.useFakeTimers();
  vi.stubGlobal("Notification", FakeNotification);
  FakeNotification.permission = "granted";
  FakeNotification.broken = false;
  shown = [];
  hidden = true;
  vi.spyOn(document, "hidden", "get").mockImplementation(() => hidden);
  settings = { browser: everything, email: [], quiet_seconds: 0 };
  vi.mocked(request).mockImplementation(async () => settings);
  store = new FakeStore();
  store.set({ view: see() });
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.mocked(request).mockReset();
});

const see = (changes: Parameters<typeof diplomaticView>[0] = {}): View => ({
  ...diplomaticView(changes),
  tick: 100,
});
const embassy: Parameters<typeof paper>[0] = [{ case: "embassy", value: { hours: 24 } }];
const besieged = (count: number, besieger = "mali") =>
  new Map(
    Array.from({ length: count }, (_, i) => [
      `town_${i}`,
      siege({ province: `town_${i}`, besieger }),
    ]),
  ) as unknown as View["sieges"];
/** Another siege begins. */
const happen = () => {
  const view = store.getState().view as View;
  store.set({ view: { ...view, tick: view.tick + 5, sieges: besieged(view.sieges.size + 1) } });
};
const pass = (milliseconds: number) => vi.advanceTimersByTimeAsync(milliseconds);
const follow = (match = "m1") => renderHook(() => useBrowserAlerts(store.store, match)).unmount;

test("only what the player can choose counts", () => {
  const before = see();
  const stage = (stage: SolvencyStage): View => {
    const own = economy();
    return { ...before, economy: { ...own, finances: { ...own.finances, stage } } };
  };
  const { SOLVENT, IN_DEBT, INSOLVENT, BANKRUPT } = SolvencyStage;
  expect(
    choicesOf(before, see({ warfare: { wars: [{ aggressor: "mali", defender: "ming" }] } })),
  ).toEqual(["war"]);
  expect(
    choicesOf(before, see({ warfare: { wars: [{ aggressor: "ming", defender: "mali" }] } })),
  ).toEqual([]);
  expect(choicesOf(before, see({ treaties: { treaties: [paper(embassy)] } }))).toEqual([
    "proposal",
  ]);
  expect(choicesOf(before, { ...before, sieges: besieged(2) })).toEqual(["siege", "siege"]);
  expect(choicesOf(before, { ...before, sieges: besieged(1, "ming") })).toEqual([]);
  expect(choicesOf(stage(SOLVENT), stage(IN_DEBT))).toEqual([]);
  expect(choicesOf(stage(IN_DEBT), stage(INSOLVENT))).toEqual(["insolvency"]);
  expect(choicesOf(stage(INSOLVENT), stage(BANKRUPT))).toEqual(["insolvency"]);
  expect(choicesOf(stage(BANKRUPT), stage(INSOLVENT))).toEqual([]);
});

test("50 events in a minute show one notification, and the next one starts another minute", async () => {
  follow();
  for (let i = 0; i < 50; i++) {
    happen();
    await pass(1_000);
  }
  await pass(WINDOW - 50_000 - 1);
  expect(shown).toEqual([]);
  await pass(1);
  expect(shown).toEqual([{ body: "Sieges of your towns: 50", tag: "m1" }]);
  happen();
  await pass(WINDOW - 1);
  expect(shown).toHaveLength(1);
  await pass(1);
  expect(shown[1]?.body).toBe("Sieges of your towns: 1");
  await pass(10 * WINDOW);
  expect(shown).toHaveLength(2);
  expect(request).toHaveBeenCalledTimes(2);

  const focus = vi.spyOn(window, "focus").mockImplementation(() => {});
  last?.onclick?.();
  expect(focus).toHaveBeenCalled();
  expect(last?.close).toHaveBeenCalled();
});

test.each([
  ["nothing is chosen", { browser: [] }],
  ["only the others are chosen", { browser: ["war", "insolvency", "proposal"] }],
])("shows nothing if %s when it would show it", async (_, changes) => {
  follow();
  happen();
  await pass(WINDOW - 1);
  settings = { ...settings, ...changes }; // At the last moment.
  await pass(10 * WINDOW);
  expect(shown).toEqual([]);
});

test("asks for nothing without the permission of the browser", async () => {
  follow();
  FakeNotification.permission = "default";
  happen();
  vi.stubGlobal("Notification", undefined);
  // @ts-expect-error: a browser without notifications has no such name.
  delete window.Notification;
  expect(permission()).toBe("unsupported");
  happen();
  await pass(10 * WINDOW);
  expect(request).not.toHaveBeenCalled();
});

test("waits until the quiet hours are over", async () => {
  follow();
  happen();
  settings.quiet_seconds = 3_600;
  await pass(WINDOW);
  happen();
  settings.quiet_seconds = 0;
  await pass(3_600_000 - 1);
  expect(shown).toEqual([]);
  await pass(1);
  expect(shown.map(({ body }) => body)).toEqual(["Sieges of your towns: 2"]);
});

test("forgets what waits when the player looks or leaves", async () => {
  const leave = follow();
  happen();
  document.dispatchEvent(new Event("visibilitychange")); // It is still hidden.
  hidden = false;
  document.dispatchEvent(new Event("visibilitychange"));
  happen();
  await pass(10 * WINDOW);
  expect(request).not.toHaveBeenCalled();
  hidden = true;
  happen();
  const answer = Promise.withResolvers<unknown>();
  vi.mocked(request).mockReturnValueOnce(answer.promise);
  await pass(WINDOW);
  leave();
  answer.resolve(settings);
  await pass(10 * WINDOW);
  expect(shown).toEqual([]);
});

test("shows nothing without an answer, after a long absence or where the browser refuses", async () => {
  follow();
  happen();
  vi.mocked(request).mockRejectedValueOnce(new TypeError("offline"));
  await pass(10 * WINDOW);
  const view = store.getState().view as View;
  store.set({ view: { ...view, tick: view.tick + AWAY_TICKS, sieges: besieged(9) } });
  await pass(10 * WINDOW);
  expect(request).toHaveBeenCalledTimes(1);
  FakeNotification.broken = true;
  happen();
  await pass(WINDOW);
  expect(request).toHaveBeenCalledTimes(2);
  expect(shown).toEqual([]);
});
