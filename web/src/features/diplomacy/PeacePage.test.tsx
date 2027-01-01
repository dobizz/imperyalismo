import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import {
  CommandResultCode,
  type PeaceConferenceSchema,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome } from "../../net/matchStore";
import type { View } from "../../net/view";
import type { SentCatalogue } from "../economy/catalogue";
import { FakeStore } from "../economy/testEconomy";
import { usePanels } from "../panel/usePanels";
import { newConferenceData } from "./catalogue";
import { DiplomacyPanel } from "./DiplomacyPanel";
import {
  diplomaticView,
  type Plain,
  type Sent,
  sentConference,
  sentDiplomacy,
} from "./testDiplomacy";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const nations = ["Japan", "Mali", "Ming"].map((name) => ({ key: name.toLowerCase(), name }));
const catalogue: SentCatalogue = {
  ...sentDiplomacy,
  conference: sentConference,
  nations: [
    { key: "mali", culture: "", capital: "niani", provinces: ["niani", "gao", "walata"] },
    { key: "ming", culture: "", capital: "beijing", provinces: ["beijing", "timbuktu"] },
  ],
};
let fake: FakeStore;
const serve = (sent: SentCatalogue) =>
  vi
    .mocked(request)
    .mockImplementation(async (_, path) => (path === "/api/nations" ? { nations } : sent));

beforeEach(() => {
  serve(catalogue);
  fake = new FakeStore();
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const Screen = () => (
  <DiplomacyPanel store={fake.store} bridge={new EventBridge()} panels={usePanels()} />
);
const button = (name: string | RegExp) => screen.getByRole("button", { name });
const click = async (name: string | RegExp) =>
  act(async () => {
    button(name).focus();
    fireEvent.click(button(name));
  });
const tick = (name: RegExp) => fireEvent.click(screen.getByRole("checkbox", { name }));
const show = (view: View | null) => act(async () => fake.set({ view }));
const answer = (outcome?: CommandOutcome) => act(async () => fake.answer(outcome));
const text = (name: string) => screen.getByRole("region", { name }).textContent;

type SentConferences = Plain<typeof PeaceConferenceSchema>[];
/** Ming is at war with Mali, of which it knows four provinces. */
const atWar = (own: number, other: number, conferences: SentConferences = [], changes: Sent = {}) =>
  diplomaticView({
    warfare: { wars: [{ aggressor: "mali", defender: "ming" }] },
    peaceTalks: { points: [{ nation: "mali", own, other, openTick: 0 }], conferences },
    hexes: ["niani", "gao", "walata", "timbuktu"].map((province, row) => ({
      ...{ column: 0, row, province, owner: "mali", terrain: [1] },
    })),
    ...changes,
  });

async function open(view: View, nation = true) {
  fake.set({ view });
  render(<Screen />, { wrapper: StrictMode });
  await click("Diplomacy");
  if (nation) {
    await click("Mali");
  }
}

test("says what the points of both sides mean", async () => {
  await open(atWar(21, 20), false);
  expect(text("Nations")).toMatch("You are at war. War points: 21 to their 20.");
  await click("Mali");
  expect(text("The war")).toMatch("You are winning by 1 point.");
  expect(text("The war")).toMatch("10 for a town and 30 for the capital, and at most 100");
  await show(atWar(5, 20));
  expect(text("The war")).toMatch("Mali is winning by 15 points, and can demand that much of you.");
  await show(atWar(5, 5));
  expect(text("The war")).toMatch("Neither side is ahead.");
  await show(atWar(0, 0, [], { peaceTalks: {} as never }));
  expect(screen.queryByRole("region", { name: "The war" })).toBeNull();
});

test("opens a conference once the war has lasted and the player is ahead", async () => {
  const early = { points: [{ nation: "mali", own: 9, openTick: 900 }] };
  await open(atWar(0, 0, [], { peaceTalks: early }));
  expect(text("Peace conference")).toMatch("You can open one in 2 min.");
  expect(text("Peace conference")).toMatch(
    "You must be winning by at least 10 points to open one.",
  );
  await show(atWar(30, 20));
  await click("Open a peace conference");
  await click("Open a peace conference");
  expect(fake.sent).toEqual([{ case: "openConference", value: { nation: "mali" } }]);
  expect(text("Peace conference")).toMatch("Sent…");
  await answer({ status: "rejected", code: CommandResultCode.NOT_ABLE, tick: 1 });
  expect(screen.getByRole("alert").textContent).toMatch("The conference was not opened.");
});

const table = (...parties: NonNullable<SentConferences[number]["parties"]>) => [
  { nation: "mali", endTick: 7_500, parties },
];

test("makes demands, each with its cost, and shows what is left", async () => {
  const occupations = [{ province: "gao", nation: "mali", occupying: true }];
  await open(atWar(60, 0, table({ nation: "ming" }), { occupations }));
  expect(text("Peace conference")).toMatch("Mali has another 24 min to answer.");
  expect(text("Peace conference")).toMatch("You take part");
  expect(text("Peace conference")).toMatch("YouNothing but peace.");
  tick(/^niani 60 points/);
  expect(screen.getByText(/^This costs/).textContent).toBe(
    "This costs 60 of your 60 points, so 0 are left.",
  );
  tick(/^gao 10 points/); // Occupied.
  expect(screen.getByText(/^This costs/).textContent).toBe(
    "This costs 70 points, and you have 60.",
  );
  tick(/^niani/);
  tick(/^timbuktu 10 points/); // Its own once.
  expect(
    (screen.getByRole("checkbox", { name: /^walata 20 points/ }) as HTMLInputElement).disabled,
  ).toBe(true);
  expect(text("Peace conference")).toMatch("You can demand no more provinces than these.");
  expect(text("Peace conference")).toMatch("Your order counts: gao and timbuktu.");
  const money = screen.getByLabelText("How many ducats");
  fireEvent.change(money, { target: { value: "much" } });
  await click("Change your demands");
  expect(fake.sent).toEqual([]);
  expect(text("Peace conference")).toMatch("Write a number");
  fireEvent.change(money, { target: { value: "150" } });
  expect(screen.getByText(/^This costs/).textContent).toBe(
    "This costs 22 of your 60 points, so 38 are left.",
  );
  await click("Change your demands");
  await click("Change your demands");
  const value = { nation: "mali", provinces: ["gao", "timbuktu"], money: 150_000n };
  expect(fake.sent).toEqual([{ case: "setDemands", value }]);
  await answer();
  expect((money as HTMLInputElement).value).toBe("");
});

test("what the player changes while demands are on their way stays, and so does a refused draft", async () => {
  await open(atWar(60, 0, table({ nation: "ming" })));
  tick(/^gao/);
  await click("Change your demands");
  tick(/^walata/);
  await answer();
  expect(text("Peace conference")).toMatch("Your order counts: gao and walata.");
  await click("Change your demands");
  await answer({ status: "rejected", code: CommandResultCode.NOT_ABLE, tick: 1 });
  expect(text("Peace conference")).toMatch("Your order counts: gao and walata.");
});

test("shows the demands of all, and who may join", async () => {
  const gao = { province: "gao", cost: 20 };
  const japan = {
    ...{ nation: "japan", money: 5_000n, moneyCost: 1 },
    provinces: [
      { ...gao, granted: true },
      { province: "walata", cost: 20 },
    ],
  };
  await open(atWar(5, 9, table(japan)));
  const said = () => text("Peace conference");
  expect(said()).toMatch("You do not take part, so your war goes on");
  expect(said()).toMatch("Japangao (20 points)walata (20 points): would not be given");
  expect(said()).toMatch("5 ducats (1 point): would not be paid");
  expect(said()).toMatch("Only those who are winning against Mali can join.");
  await show(atWar(30, 9, table(japan), { hexes: [] }));
  expect(said()).toMatch("You know none of their provinces.");
  expect(button("Join with these demands")).toBeTruthy();
  const mine = {
    nation: "ming",
    money: 1_500n,
    moneyGranted: true,
    provinces: [{ ...gao, cost: 13 }],
  };
  await show(atWar(30, 9, table(japan, mine)));
  expect(said()).toMatch("gao (13 points): would go to Japan");
  expect(screen.getByRole("checkbox", { name: /^gao 13 points/ })).toHaveProperty("checked", true);
  expect((screen.getByLabelText("How many ducats") as HTMLInputElement).value).toBe("1.5");
  const winner = { ...mine, provinces: [{ ...gao, granted: true }] };
  await show(atWar(30, 9, table({ ...japan, provinces: [gao] }, winner)));
  expect(said()).toMatch("gao (20 points): would go to you");
  await click("All nations");
  expect(text("Nations")).toMatch("A peace conference on them is open.");
});

const onUs = (revision: number, money = 5_000n, changes: Sent = {}) =>
  atWar(
    0,
    50,
    [
      {
        ...{ nation: "ming", endTick: 7_500, revision },
        parties: [
          {
            ...{ nation: "mali", money, moneyCost: 1, moneyGranted: true },
            provinces: [
              { province: "beijing", cost: 60, granted: true },
              { province: "timbuktu", cost: 10, granted: true, grantedBySilence: true },
            ],
          },
          { nation: "japan", money: 7_000n, moneyCost: 1 },
        ],
      },
    ],
    changes,
  );
const ours = "Peace conference on you";

test("the losing side sees what each answer means, and is asked before it accepts", async () => {
  await open(onUs(7), false);
  expect(text(ours)).toMatch(
    "If you acceptYou lose beijing to Mali, timbuktu to Mali, and 5 ducats, and have peace with Mali and Japan at once.",
  );
  expect(text(ours)).toMatch(
    "If you refuseThe war goes on, and you lose nothing by it. Nobody can open another conference on you for 24 hours.",
  );
  expect(text(ours)).toMatch(
    "If you do nothingYou lose timbuktu to Mali, and have peace with Mali and Japan in 24 min.",
  );
  await click("Accept the demands");
  await click("Not now");
  expect(document.activeElement?.textContent).toBe(ours);
  await click("Accept the demands");
  await show(onUs(8));
  expect(screen.getByRole("alert").textContent).toBe("The demands have changed. Read them again.");
  await click("Accept the demands");
  expect(screen.queryByRole("alert")).toBeNull();
  await click("Yes, accept");
  expect(fake.sent).toEqual([{ case: "answerConference", value: { accept: true, revision: 8 } }]);
  await click("Refuse the demands");
  expect(screen.queryByRole("group", { name: "Refuse the conference?" })).toBeNull();
  await answer({ status: "rejected", code: CommandResultCode.INVALID_TARGET, tick: 1 });
  expect(screen.getByText(/^Nothing was answered/)).toBeTruthy();
  await show(onUs(8, 9_000_000n));
  expect(text(ours)).toMatch("You do not have the money to accept.");
});

test("refusing is asked about too, and stays so when the demands change", async () => {
  await open(onUs(7), false);
  await click("Refuse the demands");
  await show(onUs(8));
  await click("Yes, refuse");
  expect(fake.sent).toEqual([{ case: "answerConference", value: { accept: false, revision: 8 } }]);
});

test("works without the numbers of an older server", async () => {
  serve(sentDiplomacy);
  await open(onUs(7), false);
  expect(text(ours)).not.toMatch("Nobody can open another");
  const nothing = { nation: "ming", endTick: 7_500, parties: [{ nation: "mali" }] };
  await show({ ...atWar(0, 50, [nothing]), economy: null });
  expect(text(ours)).toMatch("You lose nothing, and have peace with Mali at once.");
  await click("Mali");
  expect(text("The war")).not.toMatch("for a town");
  expect(text("Peace conference")).toMatch("by at least 1 point to open one.");
  await show(atWar(50, 0, table({ nation: "ming" })));
  tick(/^gao/);
  expect(screen.queryByText(/^This costs/)).toBeNull();
  await show(null);
});

test("the numbers may come without nations", () => {
  const data = newConferenceData({ conference: sentConference });
  expect(data?.isCapital("niani")).toBe(false);
  expect(data?.hadAtStart("mali", "niani")).toBe(false);
});

// The server answers an order before it sends the view with its effect.
const LATE: CommandOutcome = { status: "accepted", tick: 301 };
const next = (view: View) => show({ ...view, tick: 301 });

test("a conference that was opened is on its way until the view has it", async () => {
  await open(atWar(30, 20));
  await click("Open a peace conference");
  await answer(LATE);
  expect(text("Peace conference")).toMatch("Sent…");
  await click("Open a peace conference");
  expect(fake.sent).toHaveLength(1);
  await next(atWar(30, 20, table({ nation: "ming" })));
  expect(text("Peace conference")).not.toMatch("Sent…");
});

test("demands do not fall back to the old ones before the view has the new ones", async () => {
  await open(atWar(60, 0, table({ nation: "ming" })));
  tick(/^gao/);
  await click("Change your demands");
  await answer(LATE);
  const gao = () => screen.getByRole("checkbox", { name: /^gao/ }) as HTMLInputElement;
  expect(gao().checked).toBe(true);
  expect(text("Peace conference")).toMatch("Sent…");
  await click("Change your demands");
  expect(fake.sent).toHaveLength(1);
  const provinces = [{ province: "gao", cost: 20, granted: true }];
  await next(atWar(60, 0, table({ nation: "ming", provinces })));
  expect(gao().checked).toBe(true);
  expect(text("Peace conference")).not.toMatch("Sent…");
  await show({ ...atWar(60, 0, table({ nation: "ming" })), tick: 302 });
  expect(gao().checked).toBe(false); // The form follows the view again.
});

test("a conference takes one answer until the view shows what it did", async () => {
  await open(onUs(7), false);
  await click("Refuse the demands");
  await click("Yes, refuse");
  await answer(LATE);
  await click("Accept the demands");
  expect(screen.queryByText("Yes, accept")).toBeNull();
  expect(text(ours)).toMatch("Sent…");
});
