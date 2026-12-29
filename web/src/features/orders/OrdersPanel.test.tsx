import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import {
  CommandResultCode,
  type OrdersPreview,
  PreviewResultCode,
  RuleAnswer,
  RuleOutcome,
  Stance,
  StandingOrdersSchema,
  Terrain,
  TreatyTermKind,
  UnitTermsSchema,
  WorkerLevel,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome } from "../../net/matchStore";
import type { View } from "../../net/view";
import { type Sent, sentDiplomacy } from "../diplomacy/testDiplomacy";
import { FakeStore } from "../economy/testEconomy";
import { usePanels } from "../panel/usePanels";
import { OrdersPanel } from "./OrdersPanel";
import {
  answer,
  buy,
  effect,
  ordersView,
  rule,
  type SentKind,
  type SentRule,
  train,
} from "./testOrders";
import { BUSY_PAUSE, TYPING_PAUSE } from "./usePreview";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const nations = ["Japan", "Mali", "Ming"].map((name) => ({ key: name.toLowerCase(), name }));
let fake: FakeStore;

beforeEach(() => {
  vi.useFakeTimers();
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations" ? { nations } : sentDiplomacy,
  );
  fake = new FakeStore();
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.clearAllMocks();
});

function Screen() {
  const panels = usePanels();
  return <OrdersPanel store={fake.store} bridge={bridge} panels={panels} />;
}
const bridge = new EventBridge();

const button = (name: string | RegExp) => screen.getByRole("button", { name });
/** Clicks as a browser does, where the button gets the focus. */
const click = async (name: string | RegExp) =>
  act(async () => {
    button(name).focus();
    fireEvent.click(button(name));
  });
const pass = (time = 0) => act(() => vi.advanceTimersByTimeAsync(time));
const show = (view: View) => act(() => fake.set({ view }));
const done = (outcome?: CommandOutcome) => act(async () => fake.answer(outcome));
const looked = (outcome: Parameters<FakeStore["answerLook"]>[0]) =>
  act(async () => fake.answerLook(outcome));
const type = (label: string | RegExp, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
const pick = (label: string | RegExp) => fireEvent.click(screen.getByLabelText(label));
const value = (label: string | RegExp) => (screen.getByLabelText(label) as HTMLInputElement).value;
const panel = () => screen.getByRole("region", { name: "Standing orders" });
const text = () => panel().textContent;
const entries = () => within(panel()).getAllByRole("listitem");
const theRule = () => screen.getByRole("region", { name: "The rule" }).textContent;
const refused = (code: CommandResultCode): CommandOutcome => ({
  status: "rejected",
  code,
  tick: 1,
});

const TRAIN = "Keep at least 5 artisans in Vienna.";
const BUY = "Buy up to 200 grain at 5 ducats or less each, while the stock is under 500.";

async function open(rules: SentRule[], page?: string, changes: Sent = {}) {
  fake.set({ view: ordersView(rules, changes) });
  render(<Screen />, { wrapper: StrictMode });
  await click("Standing orders");
  await pass();
  if (page) {
    await click(page);
  }
}

test("there is a button once the server sends standing orders and an economy", async () => {
  render(<Screen />);
  expect(screen.queryByRole("button")).toBeNull();
  show({ ...ordersView([]), standingOrders: null });
  expect(screen.queryByRole("button")).toBeNull();
  show({ ...ordersView([]), economy: null });
  expect(screen.queryByRole("button")).toBeNull();
  show(ordersView([]));
  await click("Standing orders");
  expect(text()).toContain("rules that your nation follows by itself");
  await click("Close");
  expect(document.activeElement).toBe(button("Standing orders"));
});

test("an empty list has examples that fill in the builder", async () => {
  await open([]);
  expect(fake.looks).toEqual([]); // There is nothing to look at.
  await click(TRAIN);
  expect(theRule()).toContain(TRAIN);
  await click("Rules");
  await click(BUY);
  expect(value("Good")).toBe("grain");
  await click("Rules");
  await click("Write a new rule");
  expect(theRule()).toContain("Fill in the rest");
});

test("without a province there is one example", async () => {
  await open([]);
  const view = ordersView([]);
  show({
    ...view,
    economy: { ...(view.economy as NonNullable<View["economy"]>), provinces: new Map() },
  });
  expect(entries()).toHaveLength(1);
});

test("the list shows each rule with its outcome and what it would do now", async () => {
  await open(
    [rule(3, train), rule(1, buy, { on: false, outcome: RuleOutcome.RESERVE })],
    undefined,
    {
      tick: 900,
    },
  );
  expect(fake.looks).toEqual([{}]);
  expect(screen.getByText("Working out what the rules would do now…")).toBeDefined();
  await click("Look again"); // Does nothing while it works.
  await pass();
  expect(fake.looks).toHaveLength(1);
  const workers = effect({
    case: "workers",
    value: { province: "vienna", level: WorkerLevel.ARTISAN, count: 2 },
  });
  const costs = [{ good: "", amount: 40_000n }];
  await looked(
    answer(
      [{ rule: 3, on: true, outcome: RuleOutcome.DONE, effects: [workers], costs }, { rule: 1 }],
      900,
    ),
  );
  expect(text()).toContain("cannot say what others do before the next run");
  const [first, second] = entries().map((entry) => entry.textContent);
  expect(first).toContain(`1. ${TRAIN}`);
  expect(first).toContain("On. Last run: there is nothing to do (for 2 min).");
  expect(first).toContain("Now: It would train 2 artisans in Vienna. That costs 40 ducats.");
  expect(second).toContain("Off. Last run: a reserve stops it");
  expect(second).toContain("Now: It is off, so it would do nothing.");
  expect(text()).toContain("The preview is up to date.");

  // Once the rules have run again, it is old. The player can ask again.
  show(ordersView([rule(3, train), rule(1, buy, { on: false })], { tick: 1500 }));
  expect(text()).toContain("This preview is 2 min old.");
  await pass(60_000);
  expect(fake.looks).toHaveLength(1);
  await click("Look again");
  await pass();
  expect(fake.looks).toHaveLength(2);
});

test("a change of the rules asks again by itself", async () => {
  await open([rule(3, train)]);
  await looked(answer([{ rule: 3 }]));
  show(ordersView([rule(3, train), rule(4, buy)]));
  await pass(TYPING_PAUSE);
  expect(fake.looks).toHaveLength(2);
});

test("rules are turned off, moved, changed and removed", async () => {
  await open([rule(3, train), rule(1, buy)]);
  await click(`Up: ${TRAIN}`); // It is the first already.
  await click(`Down: ${BUY}`);
  expect(fake.sent).toEqual([]);
  await click(`Turn off: ${TRAIN}`);
  expect(fake.sent.at(-1)).toMatchObject({
    case: "putRule",
    value: { rule: 3, on: false, kind: { case: "trainWorkers", value: { count: 5 } } },
  });
  expect(text()).toContain("Sent…");
  await click(`Down: ${TRAIN}`); // Waits for the answer.
  expect(fake.sent).toHaveLength(1);
  await done();
  await click(`Down: ${TRAIN}`);
  expect(fake.sent.at(-1)).toEqual({ case: "moveRule", value: { rule: 3, position: 1 } });
  await done();
  show(ordersView([rule(1, buy), rule(3, train, { on: false })]));
  expect(document.activeElement).toBe(button(`Down: ${TRAIN}`)); // The focus moves with the rule.
  await click(`Up: ${TRAIN}`);
  expect(fake.sent.at(-1)).toEqual({ case: "moveRule", value: { rule: 3, position: 0 } });
  await done(refused(CommandResultCode.INVALID_TARGET));
  expect(screen.getByRole("alert").textContent).toContain("was not moved");
  expect(button(`Turn on: ${TRAIN}`)).toBeDefined();

  await click(`Remove: ${TRAIN}`);
  await click("Keep it");
  expect(fake.sent).toHaveLength(3);
  await click(`Remove: ${TRAIN}`);
  await click("Remove it");
  expect(fake.sent.at(-1)).toEqual({ case: "removeRule", value: { rule: 3 } });
  await done();
  show(ordersView([rule(1, buy)]));
  await click(`Change: ${BUY}`);
  expect(screen.getByRole("heading", { name: "Change a rule" })).toBeDefined();
  await click("Leave it as it is");
  expect(text()).toContain("Your rules");
});

test("the focus goes to the heading when a rule is gone", async () => {
  await open([rule(3, train), rule(1, buy)]);
  act(() => button(`Remove: ${TRAIN}`).focus());
  show(ordersView([rule(1, buy)]));
  expect(document.activeElement).toBe(screen.getByRole("heading", { name: "Your rules" }));
});

test("a rule of a newer server can only be moved and removed", async () => {
  await open([{ rule: 9, on: true }]);
  expect(text()).toContain("does not know");
  await click(/^Change/);
  await click(/^Turn off/);
  expect(fake.sent).toEqual([]);
});

test("a problem shows also after the panel has closed", async () => {
  await open([rule(3, train)]);
  await click(`Turn off: ${TRAIN}`);
  await click("Close");
  await done(refused(CommandResultCode.INVALID_TARGET));
  expect(screen.getByRole("alert").textContent).toContain("The rule was not saved.");
});

const accepts: SentKind = {
  case: "answerProposals",
  value: { answer: RuleAnswer.ACCEPT, relation: 50, terms: [TreatyTermKind.ALLIANCE] },
};

test("rules that accept pacts and join calls together get a warning", async () => {
  const joins: SentKind = { case: "answerCalls", value: { answer: RuleAnswer.ACCEPT } };
  await open([rule(1, accepts), rule(2, joins, { on: false })]);
  expect(text()).not.toContain("with nobody asked");
  show(ordersView([rule(1, accepts), rule(2, joins)]));
  expect(text()).toContain("with nobody asked");
  await click("Write a rule");
  expect(theRule()).not.toContain("with nobody asked"); // It is about workers so far.
  type("What should it do?", "answerCalls");
  expect(theRule()).toContain("with nobody asked");
  pick("The rule is on");
  expect(theRule()).toContain("with nobody asked"); // The other rule still joins.
  show(ordersView([rule(1, accepts)]));
  expect(theRule()).not.toContain("with nobody asked");
});

test("the builder shows the sentence and the preview, and saves the rule", async () => {
  await open([rule(1, accepts)], "Write a rule");
  type("Province", "vienna");
  type("At least", "0");
  expect(text()).toContain("Write a whole number from 1 to 1000.");
  await act(async () => fireEvent.submit(button("Add the rule")));
  expect(fake.sent).toEqual([]);
  pick(/^Masters/);
  type("At least", "5");
  expect(theRule()).toContain("Keep at least 5 masters in Vienna.");
  const before = fake.looks.length;
  await pass(TYPING_PAUSE - 1);
  expect(fake.looks).toHaveLength(before);
  type("At least", "6"); // Typing goes on, so the pause starts again.
  await pass(TYPING_PAUSE - 1);
  expect(fake.looks).toHaveLength(before);
  await pass(1);
  const kind = {
    case: "trainWorkers",
    value: { province: "vienna", level: WorkerLevel.MASTER, count: 6 },
  };
  expect(fake.looks.at(-1)).toMatchObject({ draft: { rule: 0, on: true, kind } });
  await looked("not-sent"); // To the question of the list, which nobody waits for.
  await looked(
    answer([{ rule: 1 }, { rule: 0, draft: true, on: true, outcome: RuleOutcome.NO_WORKERS }]),
  );
  expect(theRule()).toContain("Now: It would do nothing: there is nobody left to train.");
  type("At least", "7");
  expect(theRule()).toContain("Before: It would do nothing");

  await click("Add the rule");
  expect(fake.sent.at(-1)).toMatchObject({
    case: "putRule",
    value: { rule: 0, on: true, kind: { value: { count: 7 } } },
  });
  expect(text()).toContain("Sent…");
  await click("Add the rule");
  expect(fake.sent).toHaveLength(1);
  await done(refused(CommandResultCode.NOT_ABLE));
  expect(screen.getByRole("alert").textContent).toContain("as many rules as it can have");
  await click("Add the rule");
  await done();
  expect(text()).toContain("Your rules");
  await click("Write a rule");
  expect(value("At least")).toBe("");
});

test("what is typed while the server answers stays", async () => {
  await open([], undefined);
  await click(TRAIN);
  await click("Add the rule");
  type("At least", "9");
  await click("Reserves");
  await done();
  expect(text()).toContain("Your rules never spend below");
  await click("Write a rule");
  expect(value("At least")).toBe("9");
});

/** The server accepts the oldest command at the tick after that of the view, which comes later. */
const accepted = (tick = 301) => done({ status: "accepted", tick });

test("the examples never show between the answer and the view with the first rule", async () => {
  await open([]);
  await click(TRAIN);
  await click("Add the rule");
  await accepted(302);
  expect(screen.getByRole("heading", { name: "New rule" })).toBeDefined();
  expect(text()).toContain("Sent…");
  await click("Add the rule");
  expect(fake.sent).toHaveLength(1);
  await click("Rules");
  const sent = "Your new rule has been sent.";
  expect(text()).toContain(sent);
  expect(text()).not.toContain("For example");
  show(ordersView([], { tick: 301 })); // It was on its way already.
  await pass();
  expect(text()).toContain(sent);
  show(ordersView([rule(1, train)], { tick: 302 }));
  await pass();
  expect(entries()).toHaveLength(1);
  expect(entries()[0]?.textContent).toContain(TRAIN);
  expect(text()).not.toContain(sent);
  await click("Write a rule");
  expect(value("At least")).toBe("");
});

test("the builder goes back to the list with the view that has the rule", async () => {
  await open([]);
  await click(TRAIN);
  await click("Add the rule");
  await accepted();
  show(ordersView([rule(1, train)], { tick: 301 }));
  await pass();
  expect(screen.getByRole("heading", { name: "Your rules" })).toBeDefined();
  expect(entries()).toHaveLength(1);
});

test("the examples come back if the server refuses the first rule", async () => {
  await open([]);
  await click(TRAIN);
  await click("Add the rule");
  await click("Rules");
  expect(text()).not.toContain("For example");
  await done(refused(CommandResultCode.NOT_ABLE));
  expect(text()).toContain("For example");
  expect(screen.getByRole("alert")).toBeDefined();
});

test.each<[string, () => Promise<void>, SentRule[]]>([
  ["paused", () => click(`Turn off: ${TRAIN}`), [rule(3, train, { on: false }), rule(1, buy)]],
  ["moved", () => click(`Down: ${TRAIN}`), [rule(1, buy), rule(3, train)]],
  [
    "removed",
    async () => {
      await click(`Remove: ${TRAIN}`);
      await click("Remove it");
    },
    [rule(1, buy)],
  ],
])("a rule that is %s stays busy until the view shows it", async (_, order, after) => {
  await open([rule(3, train), rule(1, buy)]);
  await order();
  await accepted();
  expect(text()).toContain("Sent…");
  await click(`Turn off: ${TRAIN}`); // Does nothing, because the list is out of date.
  await click(`Change: ${TRAIN}`);
  expect(fake.sent).toHaveLength(1);
  show(ordersView(after, { tick: 301 }));
  await pass();
  expect(text()).not.toContain("Sent…");
  expect(entries()).toHaveLength(after.length);
});

test("a changed rule shows in the list only as the view has it", async () => {
  await open([rule(3, train)]);
  await click(`Change: ${TRAIN}`);
  type("At least", "9");
  await click("Save the rule");
  await accepted();
  await click("Rules");
  expect(entries()[0]?.textContent).toContain("Sent…");
  const value = { province: "vienna", level: WorkerLevel.ARTISAN, count: 9 };
  show(ordersView([rule(3, { case: "trainWorkers", value })], { tick: 301 }));
  await pass();
  expect(entries()[0]?.textContent).toContain("Keep at least 9 artisans");
  expect(text()).not.toContain("Sent…");
});

test("the last rule stays until the view is without it", async () => {
  await open([rule(3, train)]);
  await click(`Remove: ${TRAIN}`);
  await click("Remove it");
  await accepted();
  expect(entries()).toHaveLength(1);
  expect(text()).toContain("Sent…");
  show(ordersView([], { tick: 301 }));
  await pass();
  expect(text()).toContain("For example");
});

test("the first reserve is not missing between the answer and the view", async () => {
  await open([], "Reserves");
  type("Ducats to keep", "5");
  await click("Set the reserve");
  await accepted();
  expect(text()).not.toContain("There is no reserve yet");
  expect(text()).toContain("Sent…");
  expect(value("Ducats to keep")).toBe("5");
  const standingOrders = create(StandingOrdersSchema, { reserves: [{ amount: 5_000n }] });
  show({ ...ordersView([], { tick: 301 }), standingOrders });
  await pass();
  expect(entries()[0]?.textContent).toContain("Keep 5 ducats.");
  expect(value("Ducats to keep")).toBe("");
  expect(text()).not.toContain("Sent…");
});

test("an answer without a tick waits for the next view", async () => {
  await open([rule(3, train)]);
  await click(`Turn off: ${TRAIN}`);
  await accepted(0);
  expect(text()).toContain("Sent…");
  show(ordersView([rule(3, train, { on: false })], { tick: 301 }));
  await pass();
  expect(text()).not.toContain("Sent…");
});

test("nothing waits for a view once the connection has ended", async () => {
  await open([rule(3, train)]);
  await click(`Turn off: ${TRAIN}`);
  await accepted();
  expect(text()).toContain("Sent…");
  await act(async () => fake.set({ connection: { phase: "ended", reason: "replaced" } }));
  await pass();
  expect(text()).not.toContain("Sent…");
});

test("a server that is busy is asked again, and then the player is told", async () => {
  await open([rule(3, train)]);
  await looked("unanswered");
  expect(text()).toContain("There is no preview, because there is no connection");
  await click("Look again");
  await pass();
  fake.looks = [{}];
  const busy = answer([], 0, PreviewResultCode.BUSY);
  for (const asked of [2, 3, 4]) {
    await looked(busy);
    await pass(BUSY_PAUSE);
    expect(fake.looks).toHaveLength(asked);
  }
  await looked(busy);
  expect(text()).toContain("busy with other previews");
  await act(async () => fake.set({ connection: { phase: "reconnecting" } }));
  await click("Look again");
  await pass();
  expect(fake.looks).toHaveLength(4); // Not without a connection.
});

test.each<[string, () => void, SentKind]>([
  [
    "sell",
    () => {
      type("Good", "tea");
      type("Most in one offer", "40");
      type(/^Price/, "1.5");
      type("While the stock is over", "0");
    },
    { case: "sell", value: { good: "tea", quantity: 40_000n, price: 1_500n, stock: 0n } },
  ],
  [
    "buy",
    () => {
      type("Good", "tea");
      type("Most in one offer", "40");
      type(/^Price/, "1.5");
      type("While the stock is under", "90");
    },
    { case: "buy", value: { good: "tea", quantity: 40_000n, price: 1_500n, stock: 90_000n } },
  ],
  [
    "recruit",
    () => {
      type("Province", "vienna");
      type("Unit", "arquebusiers");
      type("At least", "2");
    },
    {
      case: "recruit",
      value: { place: { case: "province", value: "vienna" }, unit: "arquebusiers", count: 2 },
    },
  ],
  [
    "recruit",
    () => {
      pick("In each border province");
      type("Unit", "archers");
      type("At least", "2");
    },
    {
      case: "recruit",
      value: { place: { case: "borders", value: true }, unit: "archers", count: 2 },
    },
  ],
  [
    "stance",
    () => {
      pick("Military units in one province or sea zone");
      type("Province or sea zone", "north_sea");
      pick("Hold");
    },
    {
      case: "stance",
      value: { scope: { units: { case: "province", value: "north_sea" } }, stance: Stance.HOLD },
    },
  ],
  [
    "fallBack",
    () => {
      pick("All warships");
      type(/^At how much/, "0");
    },
    {
      case: "fallBack",
      value: { scope: { units: { case: "branch", value: 2 } }, strengthPercent: 0 },
    },
  ],
  [
    "answerProposals",
    () => {
      pick("Decline");
      type("From", "mali");
      type(/^When our relation is at most/, "0");
      pick("Alliance");
      pick("Peace");
      pick("Alliance");
    },
    {
      case: "answerProposals",
      value: {
        nation: "mali",
        answer: RuleAnswer.REFUSE,
        relation: 0,
        terms: [TreatyTermKind.PEACE],
      },
    },
  ],
  [
    "answerCalls",
    () => {
      pick("Join the war");
      pick("All wars of the caller");
      type(/^When our relation is at least/, "−5");
    },
    { case: "answerCalls", value: { answer: RuleAnswer.ACCEPT, relation: -5, attacked: false } },
  ],
])("the builder makes a rule: %s", async (kind, fill, want) => {
  const unitTerms = [
    { unit: "archers" },
    { unit: "arquebusiers", locked: true },
    { unit: "junks", locked: true },
  ].map((terms) => create(UnitTermsSchema, terms));
  const view = ordersView([], {
    hexes: [
      { province: "north_sea", visible: true, terrain: [Terrain.OCEAN] },
      { column: 1, province: "vienna", visible: true, terrain: [Terrain.PLAINS] },
      { column: 2, visible: true, terrain: [Terrain.OCEAN] },
    ],
    minorNations: [{ nation: "japan" }],
  });
  fake.set({
    view: { ...view, economy: { ...(view.economy as NonNullable<View["economy"]>), unitTerms } },
  });
  render(<Screen />);
  await click("Standing orders");
  await click("Write a rule");
  type("What should it do?", kind);
  fill();
  if (kind === "answerProposals") {
    expect(screen.queryByRole("option", { name: "Japan" })).toBeNull(); // A minor nation.
  }
  if (want.case === "recruit" && want.value.unit === "arquebusiers") {
    expect(text()).toContain("cannot recruit it yet: it needs matchlock.");
    type("Unit", "junks");
    expect(text()).toContain("cannot recruit it yet. The rule waits");
    type("Unit", "arquebusiers");
  }
  pick("The rule is on");
  await click("Add the rule");
  expect(fake.sent.at(-1)).toMatchObject({ case: "putRule", value: { on: false, kind: want } });
});

test("a building rule has a list of buildings", async () => {
  await open([], "Write a rule");
  type("What should it do?", "build");
  type("Province", "vienna");
  type("Building", "crop_farm");
  type("Good to extract", "tea");
  type("Until the province has", "9");
  expect(text()).toContain("Write a whole number from 1 to 8."); // It has 8 places.
  type("Until the province has", "2");
  await click("Then another building");
  const second = () => within(screen.getByRole("group", { name: "Building 2" }));
  fireEvent.change(second().getByLabelText("Building"), { target: { value: "sawmill" } });
  expect(theRule()).toContain("Crop farm (tea) until there are 2, then Sawmill until there is 1.");
  await click("Leave out building 1");
  expect(theRule()).toContain("Build in Vienna: Sawmill until there is 1.");
  for (let i = 0; i < 9; i++) {
    await click("Then another building");
  }
  expect(screen.queryByRole("button", { name: "Then another building" })).toBeNull();
});

test("a rule for a lost province keeps its place in the form", async () => {
  const lost: SentKind = {
    case: "trainWorkers",
    value: { province: "lower_austria", level: WorkerLevel.ARTISAN, count: 1 },
  };
  await open([rule(3, lost, { outcome: RuleOutcome.PROVINCE_LOST })]);
  expect(text()).toContain("the province is lost");
  await click(/^Change/);
  expect(screen.getByRole("option", { name: "lower austria (gone)" })).toBeDefined();
  pick("The rule is on");
  await pass(TYPING_PAUSE);
  await looked("not-sent"); // The list asked first.
  await looked(answer([], 0, PreviewResultCode.INVALID_TARGET));
  expect(theRule()).toContain("This cannot be saved.");
  await click("Save the rule");
  expect(fake.sent.at(-1)).toMatchObject({ case: "putRule", value: { rule: 3, on: false } });
});

test("reserves are set, changed and removed, with what the rules would do then", async () => {
  await open([rule(3, train)], "Reserves");
  expect(text()).toContain("There is no reserve yet.");
  type("Reserve of", "tea");
  type("Amount to keep", "x");
  expect(text()).toContain("Write a number");
  await act(async () => fireEvent.submit(button("Set the reserve")));
  expect(fake.sent).toEqual([]);
  type("Amount to keep", "300");
  await pass(TYPING_PAUSE);
  expect(fake.looks.at(-1)).toEqual({ reserves: [{ good: "tea", amount: 300_000n }] });
  const preview = () => screen.getByRole("region", { name: "Preview" }).textContent;
  expect(preview()).toContain(TRAIN);
  await looked("not-sent"); // The list asked first.
  await looked(answer([{ rule: 3, on: true, outcome: RuleOutcome.RESERVE }]) as OrdersPreview);
  expect(preview()).toContain("Now: It would do nothing: a reserve stops it.");
  await click("Set the reserve");
  expect(fake.sent).toEqual([{ case: "setReserve", value: { good: "tea", amount: 300_000n } }]);
  await click("Set the reserve");
  expect(fake.sent).toHaveLength(1);
  await done();
  expect(value("Reserve of")).toBe("");

  const standingOrders = create(StandingOrdersSchema, {
    reserves: [
      { good: "tea", amount: 300_000n },
      { good: "", amount: 1_000_000n },
      { good: "grain", amount: 5_000n },
    ],
  });
  show({ ...ordersView([]), standingOrders });
  const [money, grain, tea] = entries().map((entry) => entry.textContent);
  expect(money).toContain("Keep 1,000 ducats.You have 1,000 ducats.");
  expect(grain).toContain("Keep 5 grain.You have 12.5 grain.");
  expect(tea).toContain("Keep 300 tea.You have 0 tea.");
  await click("Change the reserve of 1,000 ducats");
  expect(value("Ducats to keep")).toBe("1000");
  expect(text()).toContain("Now 1,000 ducats.");
  type("Ducats to keep", "2000");
  await click("Change the reserve");
  type("Ducats to keep", "3000"); // What is typed meanwhile stays.
  await done(refused(CommandResultCode.MALFORMED));
  expect(screen.getByRole("alert").textContent).toContain("The reserve was not changed.");
  await click("Remove the reserve of 300 tea");
  expect(fake.sent.at(-1)).toEqual({ case: "setReserve", value: { good: "tea", amount: 0n } });
  await click("Remove the reserve of 300 tea");
  expect(fake.sent).toHaveLength(3);
  await done();
  expect(value("Ducats to keep")).toBe("3000");
  await click("Change the reserve");
  type("Ducats to keep", "4000");
  await done();
  expect(value("Ducats to keep")).toBe("4000");
});
