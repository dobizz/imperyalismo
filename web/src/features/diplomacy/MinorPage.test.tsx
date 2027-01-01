import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import {
  CommandResultCode,
  DiplomaticCause,
  MinorFate,
  SolvencyStage,
  SuitorRank,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome } from "../../net/matchStore";
import type { View } from "../../net/view";
import { economy, FakeStore } from "../economy/testEconomy";
import { usePanels } from "../panel/usePanels";
import { DiplomacyPanel } from "./DiplomacyPanel";
import { diplomaticView, type Sent, sentConference, sentDiplomacy } from "./testDiplomacy";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const names = { nations: ["Japan", "Mali", "Ming"], minor: ["Brunei", "Kilwa", "Scotland"] };
const named = (list: string[]) => list.map((name) => ({ key: name.toLowerCase(), name }));
let fake: FakeStore;

const load = (catalogue: unknown = { ...sentDiplomacy, conference: sentConference }) =>
  vi
    .mocked(request)
    .mockImplementation(async (_, path) =>
      path === "/api/nations"
        ? { nations: named(names.nations), minor: named(names.minor) }
        : catalogue,
    );
beforeEach(() => {
  load();
  fake = new FakeStore();
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const bridge = new EventBridge();
const Screen = () => <DiplomacyPanel store={fake.store} bridge={bridge} panels={usePanels()} />;
const button = (name: string) => screen.getByRole("button", { name });
const missing = (name: string) => expect(screen.queryByRole("button", { name })).toBeNull();
const click = (name: string) =>
  act(async () => {
    button(name).focus();
    fireEvent.click(button(name));
  });
const part = (name: string) => screen.getByRole("region", { name });
const type = (value: string) =>
  fireEvent.change(screen.getByLabelText(/^Ducats an hour/), { target: { value } });
const answer = (outcome?: CommandOutcome) => act(async () => fake.answer(outcome));

const { AHEAD, BEHIND, EQUAL } = SuitorRank;
type SentMinors = NonNullable<Sent["minorNations"]>;

function see(minorNations: SentMinors, changes: Sent = {}): View {
  const relations = ["ming", "mali", ...minorNations.map(({ nation = "" }) => nation)];
  return diplomaticView({
    relations: relations.map((nation) => ({ nation, reputation: 70 })),
    minorNations,
    ...changes,
  });
}
async function open(view: View, nation?: string) {
  fake.set({ view });
  render(<Screen />);
  await click("Diplomacy");
  if (nation) {
    await click(nation);
  }
}
const kilwa = (changes: SentMinors[number] = {}): SentMinors => [
  { nation: "kilwa", rank: EQUAL, ...changes },
];

test("minor nations are a group of their own, in order of their names", async () => {
  await open(
    see(
      [
        { nation: "scotland", favour: 40, rank: AHEAD, subsidy: 150 },
        { nation: "brunei", fate: MinorFate.JOINED_OTHER },
        { nation: "kilwa", favour: 3, rank: BEHIND },
      ],
      { warfare: { wars: [{ aggressor: "ming", defender: "kilwa" }] } },
    ),
  );
  const list = within(part("Minor nations")).getAllByRole("listitem");
  expect(list.map(({ textContent }) => textContent)).toEqual([
    "Brunei Minor nation AboutIt has joined another nation.",
    "Kilwa Minor nation AboutFavour: 3 of 100. You are behind: another nation has more favour. You are at war.",
    "Scotland Minor nation AboutFavour: 40 of 100. You are ahead: no other nation has as much favour. You pay 150 ducats an hour.",
  ]);
  expect(part("Nations").textContent).toContain("Mali");
  expect(part("Nations").textContent).not.toContain("Scotland");
});

test("they are no choice for treaties and messages", async () => {
  fake.set({ chat: { messages: [], muted: new Set() } });
  await open(see(kilwa()));
  for (const page of ["Write a treaty", "Messages"]) {
    await click(page);
    expect(screen.getAllByRole("option", { name: /Mali/ })).not.toHaveLength(0);
    expect(screen.queryByRole("option", { name: /Kilwa/ })).toBeNull();
  }
});

test("without any there is no group", async () => {
  await open(see([]));
  expect(screen.queryByRole("region", { name: "Minor nations" })).toBeNull();
});

test("one shows its favour and what it means, and nothing that does not apply", async () => {
  const view = see(kilwa({ favour: 45, change: -1, rank: EQUAL }), {
    relations: [
      { nation: "ming", reputation: 70 },
      {
        ...{ nation: "kilwa", relation: 5 },
        causes: [{ cause: DiplomaticCause.TRADE_COMPLETED, points: 5 }],
      },
    ],
  });
  await open(view, "Kilwa");
  expect(part("Kilwa").textContent).toContain("Relation: Neutral (+5).");
  expect(part("Kilwa").textContent).toContain("Trade: +5");
  const favour = part("Favour").textContent;
  expect(favour).toContain("Favour for you: 45 of 100. In the last hour: −1.");
  expect(favour).toContain("You are equal: another nation has as much favour, and none has more.");
  expect(favour).toContain("At 100 it joins your nation with its land");
  expect(screen.queryByRole("list", { name: "Why it would not join you" })).toBeNull();
  for (const name of ["Propose a treaty", "Make peace", "Stop the subsidy"]) {
    missing(name);
  }
  expect(screen.queryByRole("region", { name: "Embassy" })).toBeNull();
  await click("All nations");
  expect(part("Minor nations")).toBeDefined();
});

test("says why it would not join", async () => {
  const view = see(kilwa(), {
    relations: [
      { nation: "ming", reputation: 39 },
      { nation: "kilwa", relation: -20 },
    ],
    warfare: { wars: [{ aggressor: "ming", defender: "kilwa" }] },
  });
  const { finances } = economy();
  const bankrupt = economy({ finances: { ...finances, stage: SolvencyStage.BANKRUPT } });
  await open({ ...view, economy: bankrupt }, "Kilwa");
  const reasons = within(screen.getByRole("list", { name: "Why it would not join you" }));
  expect(reasons.getAllByRole("listitem").map(({ textContent }) => textContent)).toEqual([
    "You are at war with it.",
    "Your nation is bankrupt.",
    "Your reputation is below 40.",
    "Your relation with it is negative.",
  ]);
  expect(part("Favour").textContent).toContain("No nation has its favour yet.");
});

test("a subsidy is set with what it costs, and stopped", async () => {
  await open(see(kilwa()), "Kilwa");
  expect(part("Subsidy").textContent).toContain("You pay nothing.");
  expect(part("Subsidy").textContent).toContain("Every 50 ducats bring a point of favour");
  await click("Set the subsidy"); // Nothing is typed yet.
  type("much");
  expect(part("Subsidy").textContent).toContain("Write a whole number, such as 100.");
  await click("Set the subsidy");
  expect(fake.sent).toEqual([]);
  type("120");
  expect(part("Subsidy").textContent).toContain(
    "That costs 2,880 ducats a day and brings +2 favour an hour. It ends by itself",
  );
  await click("Set the subsidy");
  await click("Set the subsidy"); // The first is on its way.
  const order = (ducats: number) => ({
    case: "subsidizeMinorNation",
    value: { nation: "kilwa", ducats },
  });
  expect(fake.sent).toEqual([order(120)]);
  expect(part("Subsidy").textContent).toContain("Sent…");
  await answer();
  await act(async () => fake.set({ view: see(kilwa({ subsidy: 120 })) }));
  expect(part("Subsidy").textContent).toContain(
    "You pay 120 ducats an hour, which is 2,880 ducats a day.",
  );
  await click("Stop the subsidy");
  expect(fake.sent.at(-1)).toEqual(order(0));
});

test("a refused subsidy stays as it was typed", async () => {
  await open(see(kilwa({ unpaid: true })), "Kilwa");
  expect(part("Subsidy").textContent).toContain(
    "Your last subsidy ended because you could not pay it.",
  );
  type("500");
  expect(part("Subsidy").textContent).toContain("That costs 12,000 ducats a day. It ends");
  await click("Set the subsidy");
  await answer({ status: "rejected", code: CommandResultCode.MALFORMED, tick: 1 });
  expect(screen.getByRole("alert").textContent).toContain("more than a nation can pay");
  expect((screen.getByLabelText(/^Ducats an hour/) as HTMLInputElement).value).toBe("500");
});

test("war is declared as on any other nation", async () => {
  await open(see(kilwa()), "Kilwa");
  await click("Declare war");
  expect(screen.getByRole("alertdialog").textContent).toContain("Declare war on Kilwa?");
});

test("in a war there is plain peace, and no subsidy", async () => {
  const view = see(kilwa(), {
    warfare: { wars: [{ aggressor: "ming", defender: "kilwa" }] },
    peaceTalks: { points: [{ nation: "kilwa", own: 12, other: 2 }] },
  });
  await open(view, "Kilwa");
  missing("Declare war");
  expect(screen.queryByRole("region", { name: "Subsidy" })).toBeNull();
  expect(part("The war").textContent).toContain("You are winning by 10 points.");
  await click("Make peace");
  await click("Make peace"); // The first is on its way.
  expect(fake.sent).toHaveLength(1);
  expect(fake.sent[0]).toMatchObject({
    case: "proposeTreaty",
    value: { nation: "kilwa", terms: [{ term: { case: "peace" } }] },
  });
});

test("a truce shows in the group and on its own page", async () => {
  await open(see(kilwa(), { warfare: { truces: [{ nation: "kilwa", untilTick: 18_300 }] } }));
  expect(part("Minor nations").textContent).toContain("Truce for another 1 h.");
  await click("Kilwa");
  expect(part("Kilwa").textContent).toContain("Truce for another 1 h.");
});

test("one that is no more has only its end to show", async () => {
  await open(see(kilwa({ fate: MinorFate.JOINED_VIEWER, rank: 0 })), "Kilwa");
  expect(part("Kilwa").textContent).toContain("It has joined your nation.");
  missing("Declare war");
  for (const name of ["Favour", "Subsidy"]) {
    expect(screen.queryByRole("region", { name })).toBeNull();
  }
});

test("without the numbers of the game it still shows what the view says", async () => {
  load({ ...sentDiplomacy, minor: undefined });
  const view = see(kilwa({ favour: 7, rank: 0 }), { relations: [{ nation: "mali" }] });
  await open(view, "Kilwa");
  expect(part("Favour").textContent).toBe("FavourFavour for you: 7. In the last hour: 0.");
  type("60");
  expect(part("Subsidy").textContent).toContain("That costs 1,440 ducats a day. It ends");
});

test("a nation whose player lost with land left is a minor nation", async () => {
  await open(see([{ nation: "mali" }], { eliminated: [{ nation: "mali", tick: 5 }] }));
  const minors = screen.getByRole("region", { name: "Minor nations" });
  expect(minors.textContent).toContain("Minor nation, since its player lost the game");
  expect(screen.getByRole("region", { name: "Nations" }).textContent).not.toContain("Mali");
  await click("Mali");
  expect(screen.getByRole("region", { name: "Mali" }).textContent).toContain(
    "Minor nation, since its player lost the game",
  );
  expect(screen.queryByRole("button", { name: "Propose a treaty" })).toBeNull();
});

test("nothing is left to do with a nation that lost without land", async () => {
  await open(see([], { eliminated: [{ nation: "mali", tick: 5 }] }));
  expect(screen.getByRole("region", { name: "Nations" }).textContent).toContain(
    "Mali Has lost the game",
  );
  await click("Mali");
  for (const name of ["Propose a treaty", "Declare war", "Messages"]) {
    const region = within(screen.getByRole("region", { name: "Mali" }));
    expect(region.queryByRole("button", { name })).toBeNull();
  }
  await click("Write a treaty");
  expect([...(screen.getByLabelText("With") as HTMLSelectElement).options]).toHaveLength(1);
});

// The server answers an order before it sends the view with its effect.
test("the field of a subsidy does not jump back before the view has the new one", async () => {
  await open(see(kilwa()), "Kilwa");
  type("120");
  await click("Set the subsidy");
  await answer({ status: "accepted", tick: 301 });
  const field = () => (screen.getByLabelText(/^Ducats an hour/) as HTMLInputElement).value;
  expect(field()).toBe("120");
  expect(part("Subsidy").textContent).toContain("Sent…");
  await click("Set the subsidy");
  expect(fake.sent).toHaveLength(1);
  const after = (subsidy: number, tick: number) =>
    act(async () => fake.set({ view: { ...see(kilwa({ subsidy })), tick } }));
  await after(120, 301);
  expect(field()).toBe("120");
  expect(part("Subsidy").textContent).not.toContain("Sent…");
  await after(0, 302);
  expect(field()).toBe(""); // The field follows the view again.
});
