import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import {
  CommandResultCode,
  EliminatedNationSchema,
  MinorNationSchema,
  SpyMission,
  SpyOutcome,
  WaitReason,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome } from "../../net/matchStore";
import type { View } from "../../net/view";
import { FakeStore } from "../economy/testEconomy";
import { usePanels } from "../panel/usePanels";
import { KnowledgePanel } from "./KnowledgePanel";
import { chances, knowledgeCatalogue, knowledgeView, unknown } from "./testKnowledge";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const nations = ["Japan", "Mali"].map((name) => ({ key: name.toLowerCase(), name }));
let fake: FakeStore;
let bridge: EventBridge;
let days: number | null;

beforeEach(() => {
  days = 7;
  vi.mocked(request).mockImplementation(async (_, path) => {
    if (path === "/api/nations") {
      return { nations };
    }
    return path === "/api/catalogue" ? knowledgeCatalogue : { duration_days: days, seats: [] };
  });
  fake = new FakeStore();
  bridge = new EventBridge();
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function Screen() {
  return <KnowledgePanel match="m" store={fake.store} bridge={bridge} panels={usePanels()} />;
}

const button = (name: string | RegExp) => screen.getByRole("button", { name });
/** Clicks as a browser does, where the button gets the focus. */
const click = async (name: string | RegExp) =>
  act(async () => {
    button(name).focus();
    fireEvent.click(button(name));
  });
const show = (view: View | null) => act(() => fake.set({ view }));
const answer = (outcome?: CommandOutcome) => act(async () => fake.answer(outcome));
const refusal = (code: number): CommandOutcome => ({ status: "rejected", code, tick: 1 });
const region = (name: string) => screen.getByRole("region", { name });
const select = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
const options = (label: string) =>
  [...(screen.getByLabelText(label) as HTMLSelectElement).options].map((option) => option.text);
/** The entry of a technology or a spy. */
const entry = (name: string) =>
  screen.getByRole("heading", { level: 4, name }).closest("li") as HTMLElement;
const alert = () => screen.getByRole("alert").textContent;

async function open(view = knowledgeView(), page?: string) {
  fake.set({ view });
  render(<Screen />, { wrapper: StrictMode });
  await click("Knowledge");
  await act(async () => {});
  if (page) {
    await click(page);
  }
}

test("there is a button once there is technology and espionage", async () => {
  render(<Screen />);
  expect(screen.queryByRole("button")).toBeNull();
  show({ ...knowledgeView(), espionage: null });
  expect(screen.queryByRole("button")).toBeNull();
  show(knowledgeView());
  expect(button("Knowledge").getAttribute("aria-expanded")).toBe("false");
});

test("takes the focus and the input of the map, and Escape gives them back", async () => {
  const input: boolean[] = [];
  bridge.on("inputEnabled", (enabled) => input.push(enabled), new AbortController().signal);
  await open();
  expect(document.activeElement).toBe(screen.getByRole("heading", { name: "Knowledge" }));
  expect(input.at(-1)).toBe(false);
  act(() => void fireEvent.keyDown(window, { key: "Escape" }));
  expect(document.activeElement).toBe(button("Knowledge"));
  expect(input.at(-1)).toBe(true);
});

test("locked: says what is missing, or which year it waits for", async () => {
  await open();
  screen.getByText("It is the year 1500.");
  select("Branch", "warfare");
  const musket = entry("Musket");
  expect(musket.textContent).toContain("Needs Gunpowder first");
  expect(musket.textContent).toContain("Needs: Gunpowder (not known).");
  expect(musket.textContent).toContain("Strength of infantry units +10%.");
  expect(entry("Gunpowder").textContent).toContain("Can be queued");
  expect(entry("Gunpowder").textContent).toContain("Leads to: Musket.");
  expect(entry("Gunpowder").textContent).toContain("Lets you recruit bombards.");
  // It can be queued all the same, and then it waits.
  expect(within(musket).getByRole("button", { name: "Queue Musket" })).toBeTruthy();
  select("Branch", "industry");
  expect(entry("Steam").textContent).toContain(
    "Not yet possible: it cannot be had before the year 1712",
  );
  expect(entry("Steam").textContent).toContain("Output of tea −5%.");
  expect(entry("Pottery").textContent).toContain("16300 BC");
});

test("discounted: shows the percentage and the price with it, and no full price", async () => {
  await open(
    knowledgeView({
      technology: {
        unknown: [unknown("gunpowder", { discountPercent: 20, money: 80_640n, paper: 13_440n })],
      },
    }),
  );
  select("Branch", "warfare");
  const text = entry("Gunpowder").textContent;
  expect(text).toContain("20% less, because neighbours and partners know it");
  expect(text).toContain("Price with discount80.64 ducats and 13.44 paper");
  expect(text).not.toContain("Full price");
  expect(text).toContain("Time3 h 24 min");
});

test("stolen: says that spies added to the work, and what is left", async () => {
  const theft = (number: number, outcome = SpyOutcome.SUCCESS) => ({
    number,
    outcome,
    mission: SpyMission.STEAL_TECHNOLOGY,
    nation: "japan",
    technology: "gunpowder",
    spy: 1,
  });
  await open(
    knowledgeView({
      technology: { unknown: [unknown("gunpowder", { done: 61 })] },
      espionage: { reports: [theft(1), theft(2, SpyOutcome.FAILURE)] },
    }),
  );
  select("Branch", "warfare");
  expect(entry("Gunpowder").textContent).toContain("Full price100.8 ducats and 16.8 paper");
  expect(entry("Gunpowder").textContent).toContain("2 h 23 min left of 3 h 24 min");
  expect(entry("Gunpowder").textContent).toContain(
    "Your spies stole part of the work on this (once",
  );
  show(
    knowledgeView({
      technology: { unknown: [unknown("gunpowder", { done: 122 })] },
      espionage: { reports: [theft(1), theft(2)] },
    }),
  );
  expect(entry("Gunpowder").textContent).toContain("(2 times in the latest reports)");
});

test("complete: a known technology has no price and cannot be queued", async () => {
  await open();
  select("Branch", "statecraft");
  const banking = entry("Banking");
  expect(banking.textContent).toContain("Known");
  expect(banking.textContent).toContain("Income from taxes +5%.");
  expect(banking.textContent).not.toContain("ducats");
  expect(within(banking).queryByRole("button")).toBeNull();
});

test("the queue says why each entry waits, and what is left to pay", async () => {
  const entries = [
    { technology: "gunpowder", done: 4, moneyLeft: 98_000n, paperLeft: 16_000n },
    { technology: "musket", wait: WaitReason.PREREQUISITE },
    { technology: "steam", wait: WaitReason.YEAR },
  ];
  await open(knowledgeView({ technology: { queue: entries } }));
  const queue = region("Research queue");
  const items = within(queue).getAllByRole("listitem");
  expect(items[0]?.textContent).toContain("Work goes on.");
  expect(items[0]?.textContent).toContain("Left to pay98 ducats and 16 paper");
  expect(items[1]?.textContent).toContain("Waits: your nation must know Gunpowder first.");
  expect(items[2]?.textContent).toContain("Waits: work cannot begin before the year 1712.");
  expect(queue.textContent).toContain("Cancelling pays nothing back.");
  select("Branch", "warfare");
  expect(entry("Gunpowder").textContent).toContain("Being researched");
  expect(entry("Musket").textContent).toContain("Queued, number 2");
});

test("queues, reorders and cancels, one order at a time for each technology", async () => {
  await open();
  select("Branch", "warfare");
  await click("Queue Gunpowder");
  await click("Queue Gunpowder");
  expect(fake.sent).toEqual([{ case: "queueResearch", value: { technology: "gunpowder" } }]);
  expect(region("Research queue").textContent).toContain("Gunpowder: sent, not yet in the queue.");
  await answer(refusal(CommandResultCode.NOT_ABLE));
  expect(alert()).toContain("the research queue is full");

  const entries = [{ technology: "gunpowder" }, { technology: "musket" }];
  show(knowledgeView({ technology: { queue: entries } }));
  fake.sent = [];
  await click("Research Gunpowder earlier"); // It is the first already.
  await click("Research Musket later");
  expect(fake.sent).toEqual([]);
  await click("Research Musket earlier");
  await click("Research Musket earlier");
  await click("Cancel Musket"); // Another order for it is under way.
  expect(fake.sent).toEqual([
    { case: "moveResearch", value: { technology: "musket", position: 0 } },
  ]);
  await answer(refusal(CommandResultCode.INVALID_TARGET));
  expect(alert()).toContain("The queue was not changed.");
  await click("Research Gunpowder later");
  await answer();
  await click("Cancel Musket");
  expect(fake.sent.at(-1)).toEqual({ case: "cancelResearch", value: { technology: "musket" } });
  await answer(refusal(CommandResultCode.INVALID_TARGET));
  expect(alert()).toContain("Nothing was cancelled.");
});

test("a refusal that comes after the panel closed is still told", async () => {
  await open();
  select("Branch", "warfare");
  await click("Queue Gunpowder");
  await click("Close");
  await answer(refusal(999));
  expect(alert()).toBe("The server refused the order.");
});

test("an endless match has its own pace, and without the data nothing is claimed", async () => {
  days = null;
  await open(knowledgeView({ tick: 43_200 }));
  screen.getByText("It is the year 1501.");
  cleanup();
  vi.mocked(request).mockReturnValue(new Promise(() => {}));
  await open();
  expect(screen.queryByText(/It is the year/)).toBeNull();
  expect(region("All technologies").textContent).toContain("The technologies are loading.");
  expect(region("Research queue").textContent).toContain("Nothing is being researched.");
});

test("says so while the year of the match is not known", async () => {
  vi.mocked(request).mockImplementation(async (_, path) => {
    if (path === "/api/catalogue") {
      return knowledgeCatalogue;
    }
    return new Promise(() => {});
  });
  await open();
  select("Branch", "warfare");
  expect(entry("Gunpowder").textContent).toContain("Not known yet");
  // Without the year nothing is offered to steal.
  await click("Spies");
  select("Mission", String(SpyMission.STEAL_TECHNOLOGY));
  expect(options("Technology")).toEqual(["Choose a technology"]);
  show(null);
  expect(screen.queryByRole("region")).toBeNull();
});

test("hires a spy, and explains a refusal", async () => {
  await open(knowledgeView({ espionage: { spies: [] } }), "Spies");
  expect(region("Your spies").textContent).toContain("0 of at most 4.");
  expect(region("Plan a mission").textContent).toContain("No spy is free.");
  expect(region("Reports").textContent).toContain("There are no reports yet.");
  await click("Hire a spy for 200 ducats");
  await click("Hire a spy for 200 ducats");
  expect(fake.sent).toEqual([{ case: "recruitSpy", value: {} }]);
  screen.getByText("Hiring…");
  await answer(refusal(CommandResultCode.NOT_ABLE));
  expect(alert()).toContain("No spy was hired.");
});

test("plans a theft with price, length and chances, and sends it", async () => {
  await open(undefined, "Spies");
  await click("Send spy 1");
  expect(document.activeElement).toBe(screen.getByLabelText("Mission"));
  select("Mission", String(SpyMission.STEAL_TECHNOLOGY));
  expect(options("Nation")).toEqual(["Choose a nation", "Japan", "Mali"]);
  // Musket needs gunpowder, and the steam engine does not exist yet.
  expect(options("Technology")).toEqual(["Choose a technology", "Gunpowder"]);
  const form = region("Plan a mission");
  expect(form.textContent).toContain("150 ducats, paid now and not paid back");
  expect(form.textContent).toContain("Length2 h");
  expect(form.textContent).toContain("Chance of success35%");
  expect(form.textContent).toContain("Chance of captureat least 25%");
  expect(form.textContent).toContain("It may still find nothing");
  expect(form.textContent).toContain("Nobody can know about the counter-spies");
  await click("Send on the mission"); // Nothing is chosen.
  expect(fake.sent).toEqual([]);
  select("Nation", "japan");
  select("Technology", "gunpowder");
  await click("Send on the mission");
  await click("Send on the mission");
  await click("Send spy 1"); // It waits for the answer.
  expect(fake.sent).toEqual([
    {
      case: "sendSpy",
      value: {
        spy: 1,
        mission: SpyMission.STEAL_TECHNOLOGY,
        nation: "japan",
        technology: "gunpowder",
      },
    },
  ]);
  await answer(refusal(CommandResultCode.NOT_ABLE));
  expect(alert()).toContain("The spy was not sent.");
  await click("Send on the mission");
  await answer();
  expect((screen.getByLabelText("Mission") as HTMLSelectElement).value).toBe("");
});

test("offers neither a minor nation nor its land to a spy", async () => {
  const minor = create(MinorNationSchema, { nation: "mali" });
  await open({ ...knowledgeView(), minorNations: new Map([["mali", minor]]) }, "Spies");
  select("Mission", String(SpyMission.SCOUT));
  expect(options("Province")).toEqual(["Choose a province", "Vienna (Japan)"]);
  select("Mission", String(SpyMission.STEAL_TECHNOLOGY));
  expect(options("Nation").slice(1)).toEqual(["Japan"]);
});

test("aims at provinces of others as they were last seen", async () => {
  await open(undefined, "Spies");
  select("Mission", String(SpyMission.SCOUT));
  expect(options("Province")).toEqual(["Choose a province", "Graz (Mali)", "Vienna (Japan)"]);
  expect(region("Plan a mission").textContent).toContain("shows the province");
  select("Province", "graz");
  await click("Send on the mission");
  expect(fake.sent).toEqual([
    { case: "sendSpy", value: { spy: 1, mission: SpyMission.SCOUT, province: "graz" } },
  ]);
  await answer(refusal(CommandResultCode.INVALID_TARGET));
  expect(alert()).toContain("cannot aim a mission there");
  select("Mission", String(SpyMission.SABOTAGE));
  expect(region("Plan a mission").textContent).toContain("stops one building");
  // Without a market there is nobody to steal from.
  show({ ...knowledgeView(), market: null });
  select("Mission", String(SpyMission.STEAL_TECHNOLOGY));
  expect(options("Nation")).toEqual(["Choose a nation"]);
  select("Mission", String(SpyMission.SABOTAGE));
  // Without a map there is nothing to aim at.
  show({ ...knowledgeView(), hexes: [] });
  expect(region("Plan a mission").textContent).toContain("You have seen no province");
});

test("a counter-spy costs nothing, and can be sent abroad", async () => {
  const spies = [
    { id: 2, skill: 3, chances },
    { id: 1, skill: 2, mission: SpyMission.COUNTER_SPY, chances },
  ];
  await open(knowledgeView({ espionage: { spies } }), "Spies");
  expect(entry("Spy 1").textContent).toContain("On duty at home as a counter-spy");
  expect(options("Mission")).not.toContain("Counter-spy at home");
  select("Spy", "2");
  select("Mission", String(SpyMission.COUNTER_SPY));
  expect(region("Plan a mission").textContent).toContain("costs nothing");
  expect(region("Plan a mission").textContent).not.toContain("Chance of success");
  await click("Send on the mission");
  expect(fake.sent).toEqual([
    { case: "sendSpy", value: { spy: 2, mission: SpyMission.COUNTER_SPY } },
  ]);
});

test("recalling and dismissing ask first", async () => {
  const spies = [{ id: 1, skill: 1, mission: SpyMission.COUNTER_SPY, chances }];
  await open(knowledgeView({ espionage: { spies } }), "Spies");
  await click("Recall spy 1");
  expect(document.activeElement).toBe(button("No, keep as it is"));
  await click("No, keep as it is");
  expect(fake.sent).toEqual([]);
  await click("Recall spy 1");
  screen.getByText("Recall spy 1? Nothing is paid back.");
  await click("Yes, recall");
  expect(fake.sent.at(-1)).toEqual({ case: "recallSpy", value: { spy: 1 } });
  screen.getByText("Waiting…");
  // While an answer is awaited, the buttons do nothing.
  await click("Dismiss spy 1");
  await click("Recall spy 1");
  expect(screen.queryByText(/for good\?/)).toBeNull();
  await answer(refusal(CommandResultCode.NOT_ABLE));
  expect(alert()).toContain("It is idle already.");
  await click("Dismiss spy 1");
  screen.getByText("Dismiss spy 1 for good? Nothing is paid back.");
  await click("Yes, dismiss");
  expect(fake.sent.at(-1)).toEqual({ case: "dismissSpy", value: { spy: 1 } });
  await answer(refusal(CommandResultCode.INVALID_TARGET));
  expect(alert()).toContain("The spy is gone already.");
});

test("says what each spy does and how long it takes", async () => {
  const away = (id: number, mission: number, endTick: number) => ({
    id,
    skill: 1,
    mission,
    endTick,
    nation: "japan",
    province: "vienna",
    technology: "gunpowder",
  });
  const spies = [
    away(1, SpyMission.SCOUT, 3_000),
    away(2, SpyMission.STEAL_TECHNOLOGY, 300),
    away(3, SpyMission.SABOTAGE, 36_000),
    away(4, 99, 300),
    { id: 5, skill: 1 },
  ];
  await open(knowledgeView({ espionage: { spies } }), "Spies");
  expect(entry("Spy 1").textContent).toContain("Scouting Vienna (Japan), 10 min left");
  expect(entry("Spy 2").textContent).toContain("Stealing Gunpowder from Japan, ends within");
  expect(entry("Spy 3").textContent).toContain("Sabotaging in Vienna (Japan), 2 h left");
  expect(entry("Spy 4").textContent).toContain("Busy");
  expect(entry("Spy 5").textContent).toContain("Idle");
});

test("tells the reports in words, newest first, also those it does not know", async () => {
  const { SCOUT, STEAL_TECHNOLOGY: STEAL, SABOTAGE } = SpyMission;
  const { SUCCESS, FAILURE, FOUND_NOTHING: NOTHING, CAUGHT } = SpyOutcome;
  const list: [SpyOutcome, number, object?][] = [
    [SUCCESS, SCOUT, { untilTick: 33_000 }],
    [SUCCESS, SCOUT, { untilTick: 300 }],
    [SUCCESS, STEAL],
    [SUCCESS, SABOTAGE],
    [SUCCESS, 99],
    [FAILURE, SCOUT, { captured: true }],
    [NOTHING, STEAL],
    [FAILURE, SABOTAGE],
    [99 as SpyOutcome, 99],
    [CAUGHT, SABOTAGE],
    [CAUGHT, 99],
  ];
  const reports = list.map(([outcome, mission, more], i) => ({
    number: i + 1,
    tick: i === 10 ? 30_000 : 0,
    outcome,
    mission,
    nation: "japan",
    spy: 1,
    province: "vienna",
    technology: "gunpowder",
    ...more,
  }));
  await open(knowledgeView({ tick: 30_000, espionage: { reports } }), "Spies");
  const told = within(region("Reports"))
    .getAllByRole("listitem")
    .map((item) => item.querySelector("p")?.textContent);
  expect(told.reverse()).toEqual([
    "Spy 1 scouted Vienna (Japan). It stays in sight for 10 min.",
    "Spy 1 scouted Vienna (Japan). It is out of sight again.",
    "Spy 1 stole part of the work on Gunpowder from Japan.",
    "Spy 1 stopped a building in Vienna (Japan).",
    "Spy 1 succeeded: it was to carry out a mission against Japan.",
    "Spy 1 failed to scout Vienna (Japan). The spy was caught and is lost.",
    "Spy 1 set out to steal Gunpowder from Japan, and found nothing to do it with.",
    "Spy 1 failed to sabotage a building in Vienna (Japan).",
    "The mission of spy 1 has ended. It was to carry out a mission against Japan.",
    "You caught a spy of Japan, sent for sabotage.",
    "You caught a spy of Japan.",
  ]);
  expect(region("Reports").textContent).toContain("Just now");
  expect(region("Reports").textContent).toContain("1 h 40 min ago");
});

test("offers no nation that has lost the game to a spy", async () => {
  const lost = create(EliminatedNationSchema, { nation: "mali" });
  await open({ ...knowledgeView(), eliminated: new Map([["mali", lost]]) }, "Spies");
  select("Mission", String(SpyMission.STEAL_TECHNOLOGY));
  expect(options("Nation").slice(1)).toEqual(["Japan"]);
});

// The server answers an order before it sends the view with its effect.
const later = (): CommandOutcome => ({
  status: "accepted",
  tick: (fake.getState().view?.tick ?? 0) + 1,
});
const next = (changes: Parameters<typeof knowledgeView>[0]) =>
  show({ ...knowledgeView(changes), tick: (fake.getState().view?.tick ?? 0) + 1 });

test("the first research is on its way until the view has it, and then a move of it", async () => {
  await open();
  select("Branch", "warfare");
  await click("Queue Gunpowder");
  await answer(later());
  const sent = "Gunpowder: sent, not yet in the queue.";
  expect(region("Research queue").textContent).toContain(sent);
  expect(region("Research queue").textContent).not.toContain("Nothing is being researched");
  await click("Queue Gunpowder");
  expect(fake.sent).toHaveLength(1);
  const queue = [{ technology: "gunpowder" }, { technology: "musket" }];
  next({ technology: { queue } });
  expect(region("Research queue").textContent).not.toContain(sent);
  await click("Research Musket earlier");
  await answer(later());
  await click("Cancel Musket");
  expect(fake.sent).toHaveLength(2);
  next({ technology: { queue: queue.toReversed() } });
  await click("Cancel Musket");
  expect(fake.sent).toHaveLength(3);
});

test("a spy is hired and recalled until the view shows it", async () => {
  await open(knowledgeView({ espionage: { spies: [] } }), "Spies");
  await click("Hire a spy for 200 ducats");
  await answer(later());
  screen.getByText("Hiring…");
  await click("Hire a spy for 200 ducats");
  expect(fake.sent).toHaveLength(1);
  const spy = { id: 1, skill: 1, mission: SpyMission.SCOUT, province: "graz", endTick: 90_000 };
  next({ espionage: { spies: [spy] } });
  expect(screen.queryByText("Hiring…")).toBeNull();
  await click("Recall spy 1");
  await click("Yes, recall");
  await answer(later());
  screen.getByText("Waiting…");
  await click("Dismiss spy 1");
  expect(screen.queryByText(/for good\?/)).toBeNull();
  next({ espionage: { spies: [{ id: 1, skill: 1 }] } });
  expect(screen.queryByText("Waiting…")).toBeNull();
});
