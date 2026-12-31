import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import { CommandResultCode, PactKind } from "../../net/gen/imperyalismo/v1/server_pb";
import { FakeStore } from "../economy/testEconomy";
import { usePanels } from "../panel/usePanels";
import { DiplomacyPanel } from "./DiplomacyPanel";
import {
  diplomaticView,
  ducats,
  OTHER,
  paper,
  SENDER,
  type Sent,
  sentDiplomacy,
  term,
} from "./testDiplomacy";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const HOUR = 18_000;
const nations = ["Japan", "Mali", "Ming"].map((name) => ({ key: name.toLowerCase(), name }));
let fake: FakeStore;

beforeEach(() => {
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations" ? { nations } : sentDiplomacy,
  );
  fake = new FakeStore();
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const bridge = new EventBridge();
const Screen = () => <DiplomacyPanel store={fake.store} bridge={bridge} panels={usePanels()} />;
const button = (name: string | RegExp) => screen.getByRole("button", { name });
const click = async (name: string | RegExp) =>
  act(async () => {
    button(name).focus();
    fireEvent.click(button(name));
  });
const show = (changes: Sent) => act(async () => fake.set({ view: diplomaticView(changes) }));
const text = (name = "Diplomacy") => screen.getByRole("region", { name }).textContent;
const type = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });

async function open(changes: Sent, page?: string) {
  fake.set({ view: diplomaticView(changes) });
  render(<Screen />, { wrapper: StrictMode });
  await click("Diplomacy");
  if (page) {
    await click(page);
  }
}

const vassals = (nation: string, overlord: string) => ({
  vassals: [{ nation, overlord, sinceTick: 2 * HOUR, annexableTick: 74 * HOUR }],
});
const allegiance = (vassal: typeof SENDER | typeof OTHER) =>
  paper([{ case: "vassalage", value: { vassal, tributePercent: 20 } }], {
    ...{ signed: true, breakable: true, number: 4 },
  });
const pacts = [{ nation: "mali", kind: PactKind.NON_AGGRESSION, noticeTicks: 12 * HOUR }];

/** Ming is the overlord of Mali. */
const ruling: Sent = {
  tick: 5 * HOUR,
  vassalages: vassals("mali", "ming"),
  treaties: { treaties: [paper([ducats(OTHER, 1n)], { signed: true }), allegiance(OTHER)] },
  obligations: { pacts },
};
/** Ming is the vassal of Mali. */
const serving: Sent = {
  ...ruling,
  vassalages: vassals("ming", "mali"),
  treaties: { treaties: [allegiance(SENDER)] },
};

test("the list marks vassals, overlords and nations that are no more", async () => {
  const entry = (name: string) => button(name).closest("li")?.textContent;
  await open(ruling);
  expect(entry("Mali")).toMatch(/^Mali Your vassal AboutRelation/);
  expect(entry("Mali")).not.toMatch("pact"); // The vassalage says it.
  await show(serving);
  expect(entry("Mali")).toMatch("Mali Overlord of your nation");
  await show({ vassalages: vassals("mali", "japan") });
  expect(entry("Mali")).toMatch("Mali Vassal of Japan");
  expect(entry("Japan")).toMatch("Japan Overlord of Mali");
  const gone = (nation: string, by: string) => ({
    ...{ nation, by, tick: 80 * HOUR, vassalSinceTick: 2 * HOUR },
  });
  await show({
    tick: 83 * HOUR,
    vassalages: { annexed: [gone("japan", "ming"), gone("mali", "japan")] },
  });
  expect(entry("Japan")).toMatch("Japan Part of your nation");
  expect(entry("Mali")).toMatch("Mali Part of Japan");
  await click("Mali");
  expect(text("Mali")).toMatch("Mali has been a part of Japan for 3 h, after 78 h as a vassal.");
  expect(screen.queryByRole("button", { name: "Declare war" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Propose a treaty" })).toBeNull();
  await click("All nations");
  await click("Japan");
  expect(text("Japan")).toMatch("Japan has been a part of your nation");
  await click("Write a treaty");
  const offered = [...(screen.getByLabelText("With") as HTMLSelectElement).options];
  expect(offered.map(({ text }) => text)).toEqual(["Choose a nation"]);

  await show({ tick: 83 * HOUR, vassalages: { annexed: [gone("ming", "mali")] } });
  await click("Nations");
  await click("All nations");
  expect(text("Nations")).toMatch("Your nation has been a part of Mali for 3 h");
  await click("Japan");
  expect(screen.queryByRole("button", { name: "Declare war" })).toBeNull();
});

test("an overlord sees the terms and can release its vassal after a question", async () => {
  await open(ruling);
  await click("Mali");
  expect(text("Mali")).toMatch("Your vassal.");
  const said = text("Vassalage");
  expect(said).toMatch("Mali is your vassal");
  expect(said).toMatch("For3 h");
  expect(said).toMatch("Tribute20% of their taxes every hour");
  expect(said).toMatch("possible in 69 h, by a treaty that both sign");
  expect(said).toMatch("You are called when somebody declares war on them.");
  await click("Release");
  expect(document.activeElement).toBe(button("Keep the vassal"));
  expect(text("Vassalage")).toMatch("It costs neither of you relation or reputation.");
  await click("Keep the vassal");
  expect(document.activeElement?.textContent).toBe("Mali is your vassal");
  await click("Release");
  await click("Yes, release them");
  expect(fake.sent).toEqual([{ case: "releaseVassal", value: { nation: "mali" } }]);
  await click("Release"); // It waits for the answer.
  expect(screen.queryByText("Release Mali?")).toBeNull();
  await act(async () =>
    fake.answer({ status: "rejected", code: CommandResultCode.INVALID_TARGET, tick: 1 }),
  );
  expect(screen.getByRole("alert").textContent).toMatch("Nobody was released.");
  await show({ ...ruling, tick: 74 * HOUR, treaties: {} });
  expect(text("Vassalage")).toMatch("possible now, by a treaty that both sign");
  expect(text("Vassalage")).not.toMatch("Tribute");
  await show(ruling);
  await click(/^Break/);
  expect(text()).toMatch("You can release them on their page instead, which costs nothing.");
});

test("a vassal can break away at the price of a broken treaty, and declares no other war", async () => {
  await open(serving);
  await click("Mali");
  const said = text("Vassalage");
  expect(said).toMatch("Mali is your overlord");
  expect(said).toMatch("Tribute20% of your taxes every hour");
  expect(said).toMatch("You cannot declare war on others");
  expect(button("Declare war")).toBeTruthy();
  await click("Break away");
  expect(screen.getByRole("group", { name: "Break away from Mali?" }).textContent).toMatch(
    "You are no longer their vassal: you pay no more tribute",
  );
  expect(text("Vassalage")).toMatch("It costs −60 relation with Mali and −20 reputation");
  await click("Keep it");
  await click("Break away");
  await click("Yes, break it");
  expect(fake.sent).toEqual([{ case: "breakTreaty", value: { nation: "mali", number: 4 } }]);
  expect(button("Break away").getAttribute("aria-disabled")).toBe("true");
  await show({ ...serving, treaties: {} });
  expect(screen.queryByRole("button", { name: "Break away" })).toBeNull();
  await click("All nations");
  await click("Japan");
  expect(text("Japan")).toMatch("As the vassal of Mali you cannot declare war on Japan.");
  expect(screen.queryByRole("button", { name: "Declare war" })).toBeNull();
});

test("the question before a war says whom it provokes, and what notice breaks", async () => {
  await open({ vassalages: vassals("mali", "japan") });
  await click("Mali");
  await click("Declare war");
  const dialog = () => screen.getByRole("alertdialog").textContent;
  expect(dialog()).toMatch("Mali is the vassal of Japan, who is called to protect it.");
  await show(ruling);
  expect(dialog()).toMatch("Mali is your vassal. So this only gives notice");
  expect(dialog()).toMatch("The notice breaks the vassalage at once. That costs");
  expect(dialog()).not.toMatch("without blame");
  await show(serving);
  expect(dialog()).toMatch("Mali is your overlord. So this only gives notice");
});

test("signing asks in plain words before one submits or ends", async () => {
  const offer = (value: Parameters<typeof paper>[0][number], number: number) =>
    paper([value], { number });
  const treaties = [
    offer({ case: "vassalage", value: { vassal: SENDER, tributePercent: 10 } }, 1),
    offer({ case: "annexation", value: { vassal: SENDER } }, 2),
    offer({ case: "annexation", value: { vassal: OTHER } }, 3),
    offer({ case: "vassalage", value: { vassal: OTHER, tributePercent: 10 } }, 4),
  ];
  await open({ treaties: { treaties } }, "Proposals");
  await click(/^Accept proposal 1/);
  let question = screen.getByRole("group", { name: "Become the vassal of Mali?" });
  expect(question.textContent).toMatch("You pay them tribute every hour.");
  expect(document.activeElement).toBe(button("No, stay free"));
  await click("No, stay free");
  await click(/^Accept proposal 2/);
  question = screen.getByRole("group", { name: "End your nation and give all of it to Mali?" });
  expect(question.textContent).toMatch(
    "Your nation ends. All its provinces, goods, money and units go to Mali",
  );
  expect(document.activeElement).toBe(button("No, keep my nation"));
  await click("No, keep my nation");
  expect(fake.sent).toEqual([]);
  await click(/^Accept proposal 2/);
  await click("Yes, end my nation");
  expect(fake.sent).toEqual([{ case: "acceptTreaty", value: { nation: "mali", number: 2 } }]);
  await click(/^Accept proposal 3/);
  question = screen.getByRole("group", { name: "Sign this with Mali?" });
  expect(question.textContent).toMatch("The debts of Mali become yours too.");
  await click("Not now");
  await click(/^Accept proposal 4/);
  question = screen.getByRole("group", { name: "Sign this with Mali?" });
  expect(question.textContent).not.toMatch("debts");
});

test("the builder asks before it sends the end of the own nation, not that of another", async () => {
  await open(serving);
  await click("Write a treaty");
  type("Kind of term: You get", "annexation");
  await click("Add to: You get");
  expect(text("What it means")).toMatch("The debts of the other nation become yours too.");
  await click("Start again");
  type("With", "mali");
  type("Kind of term: You give", "annexation");
  await click("Add to: You give");
  const question = () => screen.queryByRole("group", { name: /^End your nation/ });
  await click("Send proposal");
  expect(question()?.textContent).toMatch("You are not asked again.");
  expect(document.activeElement).toBe(button("No, keep my nation"));
  await click("No, keep my nation");
  expect(question()).toBeNull();
  await click("Send proposal");
  type("With", "japan"); // The question was about Mali.
  expect(question()).toBeNull();
  type("With", "mali");
  expect(fake.sent).toEqual([]);
  await click("Send proposal");
  await click("Yes, end my nation");
  const terms = [term({ case: "annexation", value: { vassal: SENDER } })];
  expect(fake.sent).toEqual([{ case: "proposeTreaty", value: { nation: "mali", terms } }]);
  await act(async () => fake.answer());
  await click("Write a treaty");
  type("With", "mali");
  type("Kind of term: You get", "annexation");
  await click("Add to: You get");
  expect(text("What it means")).toMatch("The debts of Mali become yours too.");
  await click("Send proposal");
  expect(fake.sent).toHaveLength(2);
});

test("refusing the call of a vassal frees it", async () => {
  const calls = [
    { nation: "mali", enemy: "japan", received: true, binding: true, untilTick: 9 * HOUR },
  ];
  await open({ ...ruling, obligations: { pacts, calls } }, "Calls");
  const list = within(screen.getByRole("region", { name: "Calls to arms" }));
  expect(list.getByText(/^This call binds you/).textContent).toMatch(
    "Refusing frees them at once: they are no longer your vassal.",
  );
});
