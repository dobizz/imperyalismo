import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge, type SiegeMark } from "../../game/bridge";
import { hexCentre, WORLD_HEIGHT, WORLD_TOP, WORLD_WIDTH } from "../../game/hex";
import type { OverlayArea } from "../../game/overlayLooks";
import { request } from "../../net/api";
import { UnitEnd } from "../../net/gen/imperyalismo/v1/server_pb";
import type { Unit, View } from "../../net/view";
import { EconomyPanel } from "../economy/EconomyPanel";
import { FakeStore } from "../economy/testEconomy";
import { governedView, hexOf, sentGovernance } from "../governance/testGovernance";
import { usePanels } from "../panel/usePanels";
import { Events } from "./Events";
import { occupation, siege } from "./testMilitary";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

let fake: FakeStore;
let bridge: EventBridge;
let marks: (readonly SiegeMark[])[];
let overlays: (readonly OverlayArea[])[];
let centre: { x: number; y: number } | undefined;

beforeEach(() => {
  vi.mocked(request).mockResolvedValue(sentGovernance);
  fake = new FakeStore();
  bridge = new EventBridge();
  marks = [];
  overlays = [];
  centre = undefined;
  const { signal } = new AbortController();
  bridge.on("sieges", (now) => marks.push(now), signal);
  bridge.on("overlay", (now) => overlays.push(now), signal);
  bridge.on("centreOn", (now) => (centre = now), signal);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const nationName = (key: string) => key.toUpperCase();
const view: View = { ...governedView(), tick: 100 };
const see = (changes: Partial<View> = {}) =>
  act(async () => fake.set({ view: { ...(fake.getState().view ?? view), ...changes } }));
const click = async (name: string | RegExp) =>
  act(async () => fireEvent.click(screen.getByRole("button", { name })));
const alerts = () => {
  const list = screen.queryByRole("region", { name: "Alerts" });
  return list
    ? within(list)
        .getAllByRole("listitem")
        .map((item) => item.textContent)
    : [];
};
const heard = () => screen.getByRole("status").textContent;

const Screen = () => (
  <>
    <EconomyPanel store={fake.store} bridge={bridge} panels={usePanels()} />
    <Events store={fake.store} bridge={bridge} nationName={nationName} />
  </>
);
const open = () => render(<Screen />, { wrapper: StrictMode });

const HEX = hexOf("graz");
const unit = (id: bigint, more: Partial<Unit> = {}): Unit => ({
  ...{ id, column: HEX % 360, row: Math.floor(HEX / 360) },
  ...{ owner: "austria", type: "archers", strength: 1000 },
  ...more,
});
const army = (...units: Unit[]) => ({ units: new Map(units.map((one) => [one.id, one])) });
const middleOf = (hex: number) => {
  const { x, y } = hexCentre(hex % 360, Math.floor(hex / 360));
  return { x: x / WORLD_WIDTH, y: (y - WORLD_TOP) / WORLD_HEIGHT };
};

test("shows nothing before there is a view, and only the switch while all is quiet", async () => {
  open();
  expect(screen.queryByRole("region")).toBeNull();
  await see();
  expect(screen.getAllByRole("region")).toHaveLength(1);
  expect(request).not.toHaveBeenCalled();
});

test("lists alerts newest first, reads each out once and takes the map there", async () => {
  await see(army(unit(1n), unit(2n)));
  open();
  await see(army(unit(1n, { strength: 900 }), unit(2n)));
  expect(alerts()).toEqual(["One of your units is under attack near Graz.×"]);
  expect(heard()).toBe("One of your units is under attack near Graz.");
  await see(army(unit(1n, { strength: 800 }), unit(2n, { strength: 800 })));
  expect(alerts()).toEqual(["2 of your units are under attack near Graz.×"]);
  expect(heard()).toBe("One of your units is under attack near Graz."); // It is the same fight.

  const war = { aggressor: "bavaria", defender: "austria", sinceTick: 1, withCause: false };
  await see({ warfare: { wars: [war], truces: [], causes: [] } as unknown as View["warfare"] });
  expect(alerts()).toEqual([
    "BAVARIA has declared war on you.×",
    "2 of your units are under attack near Graz.×",
  ]);
  expect(heard()).toBe("BAVARIA has declared war on you.");
  await click(/^2 of your units/);
  expect(centre?.x).toBeCloseTo(middleOf(HEX).x);
  expect(centre?.y).toBeCloseTo(middleOf(HEX).y);
  await click(/^Dismiss: 2 of/);
  expect(alerts()).toEqual(["BAVARIA has declared war on you.×"]);
  await see({ tick: 5_000 });
  expect(alerts()).toEqual([]);
});

test("an alert on a hex that nobody owns names no place", async () => {
  await see(army(unit(1n, { row: 100 }), unit(2n, { row: 10, column: 300 })));
  open();
  await see(army());
  expect(alerts()).toEqual(["You have lost a unit.×", "You have lost a unit.×"]);
});

test("says how a unit was lost, and nothing of one that went home", async () => {
  await see(army(unit(1n), unit(2n), unit(3n)));
  open();
  const lostUnits = new Map([
    [1n, UnitEnd.FELL],
    [2n, UnitEnd.DISBANDED],
  ]);
  await see({ ...army(unit(3n)), lostUnits });
  expect(alerts()).toEqual(["One of your units has fallen in a fight near Graz.×"]);
});

test("a unit that the player disbands is no loss, also when it goes later than the answer", async () => {
  await see(army(unit(1n)));
  open();
  act(() => {
    fake.send({ case: "stopUnits", value: { units: [1n] } });
    fake.send({ case: "disbandUnit", value: { unit: 1n } });
  });
  await act(async () => fake.answer());
  await act(async () => fake.answer());
  await see(army());
  expect(alerts()).toEqual([]);
});

test("a proposal that the player closes is no news", async () => {
  const proposal = (number: number) => ({ nation: "mali", number, proposed: true, clauses: [] });
  const treaties = [proposal(1), proposal(2)] as unknown as View["treaties"];
  await see({ treaties });
  open();
  act(() => void fake.send({ case: "closeTreatyProposal", value: { nation: "mali", number: 1 } }));
  await act(async () => fake.answer());
  await see({ treaties: treaties.slice(1) });
  expect(alerts()).toEqual([]);
});

test("lists sieges and occupations, and marks them on the map", async () => {
  open();
  await see();
  await see({
    sieges: new Map([
      ["a", siege({ province: "graz", besieger: "bavaria", progress: 300, pace: 100 })],
      ["b", siege({ province: "tirol", besieger: "austria" })],
    ]),
    occupations: new Map([
      [
        "linz",
        occupation({ province: "linz", nation: "bavaria", occupying: true, transferTick: 400 }),
      ],
    ]),
  });
  const list = screen.getByRole("region", { name: "Sieges, occupations and blockades" });
  expect(
    within(list)
      .getAllByRole("listitem")
      .map((item) => item.textContent),
  ).toEqual([
    "BAVARIA besieges Graz.50% done. The town falls in 1 min if nothing changes.",
    "You besiege tirol.0% done. The siege stands still.",
    "You occupy Linz.The province becomes yours in 1 min.",
  ]);
  const bar = screen.getByRole("progressbar", {
    name: "Progress: BAVARIA besieges Graz.",
  }) as HTMLProgressElement;
  expect(bar.value).toBe(0.5);
  expect(marks.at(-1)?.map(({ text }) => text)).toEqual(["1 min", "1 min"]);
  await click("You occupy Linz.");
  expect(centre?.x).toBeCloseTo(middleOf(hexOf("linz")).x);

  const told = marks.length;
  await see({ units: new Map() }); // It changes nothing here.
  expect(marks).toHaveLength(told);
  act(() => bridge.emit("ready"));
  expect(marks).toHaveLength(told + 1);
});

test("shows where supply reaches, and gives way to another overlay and back", async () => {
  await see({ supplyReach: { land: [HEX, 1], sea: [] } as unknown as View["supplyReach"] });
  open();
  await click("Supply");
  expect(overlays.at(-1)?.[0]?.hexes).toEqual([HEX]);
  expect(screen.getByRole("list", { name: "Legend" }).children).toHaveLength(3);
  await click("Supply");
  expect(overlays.at(-1)).toEqual([]);

  await click("Supply");
  await click("Economy");
  await click("Governance");
  await click("Load");
  const pressed = (name: string) =>
    screen.getByRole("button", { name }).getAttribute("aria-pressed");
  expect(pressed("Supply")).toBe("false");
  expect(overlays.at(-1)?.map(({ look }) => look)).toEqual([0]);
  expect(overlays.at(-1)?.[0]?.hexes).not.toEqual([HEX]);
  await click("Supply");
  expect(pressed("Load")).toBe("false");
  expect(overlays.at(-1)?.[0]?.hexes).toEqual([HEX]);
});

test("a message to the player is news, but not what was said before, to all or by the player", async () => {
  const entry = (id: number, sender: string, recipient: string, live = true) => ({
    ...{ id, sender, recipient, live, body: "secret", sentAt: new Date(0) },
  });
  const talk = (...messages: ReturnType<typeof entry>[]) =>
    act(async () => fake.set({ chat: { messages, muted: new Set() } }));
  open();
  await talk(entry(1, "bavaria", "austria", false));
  await see();
  await talk(entry(1, "bavaria", "austria", false), entry(2, "bavaria", ""));
  await talk(entry(3, "austria", "bavaria"));
  expect(alerts()).toEqual([]);
  await talk(entry(3, "austria", "bavaria"), entry(4, "bavaria", "austria"));
  expect(alerts()).toEqual(["BAVARIA has written to you.×"]);
  await talk(entry(4, "bavaria", "austria"), entry(5, "bavaria", "austria"));
  await talk();
  expect(alerts()).toEqual(["BAVARIA has written to you.×"]);
});

test("leaves what happened during a long absence to the report", async () => {
  await see(army(unit(1n), unit(2n)));
  open();
  await see({ ...army(unit(1n)), tick: view.tick + 3_000 });
  expect(alerts()).toEqual([]);
  await see({ ...army(), tick: view.tick + 3_001 });
  expect(alerts()).toHaveLength(1);
});
