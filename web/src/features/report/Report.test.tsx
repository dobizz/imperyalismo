import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import {
  AwayEvent,
  type AwayImportance,
  type AwayReport,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { FakeStore } from "../economy/testEconomy";
import { governedView, sentGovernance } from "../governance/testGovernance";
import { Report } from "./Report";
import { targetOf } from "./target";
import { fullReport, HOUR, line, report } from "./testReport";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

let fake: FakeStore;
let bridge: EventBridge;
let input: boolean[];
let centred: number;
const show = vi.fn();

beforeEach(() => {
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations" ? { nations: [{ key: "bavaria", name: "Bavaria" }] } : sentGovernance,
  );
  fake = new FakeStore();
  bridge = new EventBridge();
  input = [];
  centred = 0;
  const { signal } = new AbortController();
  bridge.on("inputEnabled", (on) => input.push(on), signal);
  bridge.on("centreOn", () => centred++, signal);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const open = () =>
  render(<Report store={fake.store} bridge={bridge} panels={{ open: "", show }} />, {
    wrapper: StrictMode,
  });
const tell = (next: AwayReport | null) => act(async () => fake.set({ report: next }));
const dialog = () => screen.queryByRole("dialog", { name: "While you were away" });
const click = (name: string | RegExp) =>
  act(async () => fireEvent.click(screen.getByRole("button", { name })));

test("shows all of the report of 500 events", async () => {
  open();
  expect(document.body.textContent).toBe("");
  await tell(fullReport());
  const box = within(dialog() as HTMLElement);
  const lines = box.getAllByRole("listitem");
  expect(lines).toHaveLength(12);
  const critical = lines.filter((one) => one.textContent?.includes("Critical: "));
  expect(critical).toEqual(lines.slice(0, 5));
  // The style sheet marks them by this, in every language.
  expect(lines.filter((one) => one.dataset.level === "CRITICAL")).toEqual(critical);
  expect(critical[1]?.textContent).toBe(
    "!!Critical: 9 provinces lost: Graz (to Bavaria), Linz (to Bavaria), Brno (to Bavaria), and 6 moreAbout2 h ago",
  );
  expect(box.getByText("The match went on for 12 h.")).toBeTruthy();
  expect(box.getByText(/^And 6 times of unrest, .*, and 17 other events\.$/)).toBeTruthy();
});

test("takes the focus, gives it back, and can be opened again", async () => {
  open();
  const before = document.createElement("button");
  document.body.append(before);
  before.focus();
  await tell(fullReport());
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Continue" }));
  expect(input.at(-1)).toBe(false);
  await click("Continue");
  expect(dialog()).toBeNull();
  expect(document.activeElement).toBe(before);
  expect(input.at(-1)).toBe(true);
  before.remove();

  await click("While you were away");
  const heard = vi.fn();
  window.addEventListener("keydown", heard);
  fireEvent.keyDown(dialog() as HTMLElement, { key: "a" });
  expect(dialog()).not.toBeNull();
  fireEvent.keyDown(dialog() as HTMLElement, { key: "Escape" });
  window.removeEventListener("keydown", heard);
  expect(dialog()).toBeNull();
  expect(heard).toHaveBeenCalledTimes(1); // A panel does not hear of the Escape.
});

test("a report that came before does not open by itself", async () => {
  open();
  await tell(report({ again: true, lines: [line(AwayEvent.TOWN_LOST)] }));
  expect(dialog()).toBeNull();
  await click("While you were away");
  expect(dialog()).not.toBeNull();
  await tell(null);
  expect(document.body.textContent).toBe("");
});

test("says in one line that nothing happened", async () => {
  open();
  await tell(report({ toTick: 3 * HOUR }));
  expect(dialog()).toBeNull();
  expect(screen.getByRole("status").textContent).toBe(
    "Nothing happened while you were away (3 h).",
  );
});

test("a line leads to its place or its panel", async () => {
  fake.set({ view: governedView() });
  open();
  await tell(
    report({
      lines: [
        line(AwayEvent.TOWN_LOST, { subjects: [{ province: "graz" }] }),
        line(AwayEvent.RULE_FAILED, { rule: 4 }),
        line(AwayEvent.UNITS_RAISED),
        line(AwayEvent.PEACE_MADE, { importance: 9 as AwayImportance }),
      ],
    }),
  );
  expect(screen.queryByRole("button", { name: /recruited/ })).toBeNull();
  await click(/town lost/);
  expect(dialog()).toBeNull();
  expect(centred).toBe(1);
  await click("While you were away");
  await click(/Your rule 4/);
  expect(dialog()).toBeNull();
  expect(show).toHaveBeenCalledWith("orders");
});

test("knows where each kind of line leads", () => {
  const towns = new Map([["graz", 77]]);
  const lead = (
    event: AwayEvent,
    ...subjects: { province?: string; nation?: string; hex?: number }[]
  ) => targetOf(line(event, { subjects }), towns);
  expect(lead(AwayEvent.UNITS_LOST, { hex: 5, province: "graz" })).toEqual({ hex: 4 });
  expect(lead(AwayEvent.HUNGER, { province: "nowhere" }, { province: "graz" })).toEqual({
    hex: 77,
  });
  expect(lead(AwayEvent.PROPOSAL_WAITING, { nation: "mali" })).toEqual({ panel: "diplomacy" });
  expect(lead(AwayEvent.CONGRESS_DECIDED, { province: "graz" })).toEqual({ panel: "diplomacy" });
  expect(lead(AwayEvent.GOODS_SOLD)).toEqual({ panel: "market" });
  expect(lead(AwayEvent.CARGO_LOST, { nation: "mali" })).toEqual({ panel: "market" });
  expect(lead(AwayEvent.PORT_BLOCKADED, { province: "graz" })).toEqual({ hex: 77 });
  expect(lead(AwayEvent.HUNGER, { province: "nowhere" })).toBeUndefined();
});
