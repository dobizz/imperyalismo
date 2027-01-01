import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { Profiler, StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import {
  CommandResultCode,
  DiplomaticCause,
  PactKind,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome } from "../../net/matchStore";
import type { View } from "../../net/view";
import { FakeStore } from "../economy/testEconomy";
import { usePanels } from "../panel/usePanels";
import { DiplomacyPanel } from "./DiplomacyPanel";
import {
  diplomaticView,
  ducats,
  goods,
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

const nations = ["Japan", "Mali", "Ming"].map((name) => ({ key: name.toLowerCase(), name }));
let fake: FakeStore;
let bridge: EventBridge;
let input: boolean[];

beforeEach(() => {
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations" ? { nations } : sentDiplomacy,
  );
  fake = new FakeStore();
  bridge = new EventBridge();
  input = [];
  bridge.on("inputEnabled", (on) => input.push(on), new AbortController().signal);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const Screen = () => <DiplomacyPanel store={fake.store} bridge={bridge} panels={usePanels()} />;
const button = (name: string | RegExp) => screen.getByRole("button", { name });
const click = async (name: string | RegExp) =>
  act(async () => {
    button(name).focus();
    fireEvent.click(button(name));
  });
const type = (label: string | RegExp, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
const show = (view: View | null) => act(async () => fake.set({ view }));
const answer = (outcome?: CommandOutcome) => act(async () => fake.answer(outcome));
const refusal = (code: CommandResultCode): CommandOutcome => ({
  status: "rejected",
  code,
  tick: 1,
});
const part = (name: string) => screen.getByRole("region", { name });
const text = (name = "Diplomacy") => part(name).textContent;

async function open(changes: Sent = {}, page?: string) {
  fake.set({ view: diplomaticView(changes) });
  render(<Screen />, { wrapper: StrictMode });
  await click("Diplomacy");
  if (page) {
    await click(page);
  }
}
const treaties = (...list: ReturnType<typeof paper>[]) => ({ treaties: { treaties: list } });
const war: Sent = { warfare: { wars: [{ aggressor: "mali", defender: "ming" }] } };

test("there is a button once relations are known, and it closes what it opens", async () => {
  render(<Screen />);
  expect(screen.queryByRole("button")).toBeNull();
  await show(diplomaticView({ relations: [] }));
  expect(screen.queryByRole("button")).toBeNull();
  await show(diplomaticView());
  await click("Diplomacy");
  expect(input.at(-1)).toBe(false);
  await click("Close");
  expect(document.activeElement).toBe(button("Diplomacy"));
  expect(input.at(-1)).toBe(true);
});

test("is drawn again only when something in it changes, or once a minute", async () => {
  const view = diplomaticView();
  fake.set({ view });
  const drawn = vi.fn();
  render(
    <Profiler id="panel" onRender={drawn}>
      <Screen />
    </Profiler>,
  );
  await click("Diplomacy");
  drawn.mockClear();
  await show({ ...view, tick: 301 });
  expect(drawn).not.toHaveBeenCalled();
  await show({ ...view, tick: 600 });
  expect(drawn).toHaveBeenCalled();
});

test("the overview says how every nation stands", async () => {
  await open({
    relations: [
      {
        nation: "ming",
        reputation: 60,
        reputationCauses: [{ cause: DiplomaticCause.CALL_REFUSED, points: -10 }],
      },
      { nation: "mali", relation: 25, reputation: 50 },
      { nation: "japan", relation: -120, reputation: 80 },
      { nation: "ethiopia", reputation: 70 },
      { nation: "venice", reputation: 70 },
    ],
    ...treaties(
      paper([]),
      paper([], { number: 2, proposed: true }),
      paper([], { number: 3, proposed: true }),
    ),
    warfare: {
      wars: [
        { aggressor: "japan", defender: "ming" },
        { aggressor: "mali", defender: "venice" },
      ],
      truces: [{ nation: "mali", untilTick: 18_300 }],
    },
    obligations: {
      pacts: [{ nation: "mali", kind: PactKind.ALLIANCE }],
      notices: [
        { nation: "ethiopia", startTick: 600 },
        { nation: "venice", given: true, startTick: 900 },
      ],
      calls: [{ nation: "mali", enemy: "venice", received: true, untilTick: 900 }],
    },
  });
  expect(text("Nations")).toMatch("Your reputation: Ordinary (60)");
  expect(text("Nations")).toMatch("Call to arms refused: −10");
  const entry = (name: string) => button(name).closest("li")?.textContent;
  expect(entry("Mali")).toBe(
    "Mali AboutRelation: Friendly (+25). Reputation: Doubtful (50).Alliance. Truce for another 1 h.They call you to war. They wait for your answer to a proposal. You have sent them 2 proposals.",
  );
  expect(entry("Japan")).toMatch("Hostile (−120). Reputation: Trusted (80).You are at war.");
  expect(entry("ethiopia")).toMatch("They have given notice: war starts in 1 min.");
  expect(entry("venice")).toMatch("You have given notice: war starts in 2 min.");
});

test("a nation in full shows causes, treaties and embassy figures", async () => {
  await open({
    ...treaties(
      paper([{ case: "embassy", value: { hours: 24 } }], { signed: true, breakable: true }),
    ),
    embassies: [
      {
        ...{ nation: "mali", tick: 0, provinces: 5, population: 90_000n, money: 400_000n },
        ...{ income: 20_000n, soldiers: 8, warships: 3 },
      },
    ],
    obligations: { calls: [{ nation: "mali", enemy: "japan", untilTick: 900 }] },
  });
  await click("Mali");
  expect(text("Mali")).toMatch("Trade agreement: +25");
  expect(text("Mali")).toMatch("Treaty broken: −20");
  expect(document.activeElement?.textContent).toBe("Mali");
  expect(text("Treaties in force")).toMatch("Both of youembassies for 24 hours");
  expect(text("Open proposals")).toMatch("There is no open proposal between you.");
  expect(text("Embassy")).toMatch("taken 1 min ago");
  expect(text("Embassy")).toMatch(
    "Population90Money400 ducatsIncome20 ducats an hourSoldiers8 units",
  );
  expect(text("Calls to arms")).toMatch(
    "You have called Mali against Japan. They have another 2 min",
  );
  await show(diplomaticView({ embassies: [{ nation: "mali", tick: 300 }] }));
  expect(text("Embassy")).toMatch("taken just now");
  await click("All nations");
  await click("Japan");
  expect(text("Embassy")).toMatch("You see no figures of Japan.");
});

test("asks before a war with the usual dialog, and keeps the map off", async () => {
  await open();
  const pacts = [{ nation: "mali", kind: PactKind.DEFENSIVE }];
  await show(diplomaticView({ obligations: { pacts } }));
  await click("Mali");
  expect(text("Mali")).toMatch("Defensive pact.");
  await show(diplomaticView());
  await click("Declare war");
  const dialog = screen.getByRole("alertdialog", { name: "Declare war on Mali?" });
  await click("Stay at peace");
  expect(screen.queryByRole("alertdialog")).toBeNull();
  expect(input.at(-1)).toBe(false);
  await click("Declare war");
  const declare = () =>
    act(
      async () =>
        void fireEvent.click(
          within(screen.getByRole("alertdialog")).getByRole("button", { name: /^Declar/ }),
        ),
    );
  await declare();
  expect(fake.sent).toEqual([{ case: "declareWar", value: { nation: "mali" } }]);
  await answer(refusal(CommandResultCode.NOT_ABLE));
  expect(screen.getAllByRole("alert").map((one) => one.textContent)).toEqual([
    expect.stringMatching("a truce holds"),
  ]);
  await declare();
  await answer();
  expect(dialog.isConnected).toBe(false);
  await show(diplomaticView(war));
  expect(screen.queryByRole("button", { name: "Declare war" })).toBeNull();
});

const swap = paper([goods(SENDER, "grain", 5_000n), ducats(OTHER, 9_000n, 2)]);

test("a proposal says what one gives and gets, also before it is signed", async () => {
  await open(treaties(swap), "Proposals");
  expect(text("To you")).toMatch(
    "Mali proposesYou give5 grain at onceYou get9 ducats after 2 hoursYou can answer for another 59 min.",
  );
  expect(text("From you")).toMatch("0 of at most 10.You have no open proposals.");
  await click("Accept proposal 1 with Mali");
  expect(document.activeElement).toBe(button("Not now"));
  const question = screen.getByRole("group", { name: "Sign this with Mali?" });
  expect(question.textContent).toMatch("Your signature takes 5 grain from you at once.");
  expect(question.textContent).not.toMatch("more than you have");
  await click("Not now");
  expect(document.activeElement?.textContent).toBe("Mali proposes");
  await click(/^Accept/);
  await click("Yes, sign");
  expect(fake.sent).toEqual([{ case: "acceptTreaty", value: { nation: "mali", number: 1 } }]);
  expect(button(/^Accept/).getAttribute("aria-disabled")).toBe("true");
  await click(/^Accept/);
  expect(screen.queryByText("Sign this with Mali?")).toBeNull();
  await answer(refusal(CommandResultCode.INVALID_TARGET));
  expect(screen.getByRole("alert").textContent).toMatch("The proposal is gone.");
});

test("says so when one has too little, or gives nothing", async () => {
  await open(
    treaties(paper([goods(SENDER, "tea", 1n)]), paper([ducats(OTHER, 1n)], { nation: "japan" })),
    "Proposals",
  );
  await click("Accept proposal 1 with Mali");
  expect(text("To you")).toMatch("That is more than you have.");
  await click("Accept proposal 1 with Japan");
  expect(text("To you")).toMatch("Your signature takes nothing from you at once.");
});

test("proposals are declined and withdrawn", async () => {
  await open(treaties(swap, paper([], { number: 2, proposed: true })), "Proposals");
  await click(/^Decline/);
  await answer();
  await click("Withdraw proposal 2 with Mali");
  expect(text("From you")).toMatch("You propose to MaliYou givenothingYou getnothingOpen for");
  expect(fake.sent).toEqual([
    { case: "closeTreatyProposal", value: { nation: "mali", number: 1 } },
    { case: "closeTreatyProposal", value: { nation: "mali", number: 2 } },
  ]);
});

test("a treaty in force says what is done and what is due, and breaking it asks first", async () => {
  await open({
    ...treaties({
      ...paper([], { signed: true, breakable: true }),
      clauses: [
        { term: { term: ducats(SENDER, 1_000n) }, done: true },
        { term: { term: ducats(OTHER, 1_000n, 2) }, dueTick: 36_000 },
        { term: { term: { case: "embassy", value: { hours: 24 } } }, dueTick: 432_300 },
        { term: { term: { case: "loan", value: { lender: SENDER, amount: 5n } } } },
        { term: { term: { case: "subsidy", value: { payer: SENDER } } } },
      ],
    }),
    contracts: [
      {
        nation: "mali",
        number: 1,
        term: 3,
        loan: true,
        left: 9_000n,
        instalments: 3,
        dueTick: 18_000,
      },
    ],
  });
  await click("Mali");
  const said = text("Treaties in force");
  expect(said).toMatch("1 ducat at once · done");
  expect(said).toMatch("1 ducat after 2 hours · paid in 1 h 59 min");
  expect(said).toMatch("embassies for 24 hours · ends in 24 h");
  expect(said).toMatch(" · 9 ducats left, in 3 instalments, the next in 59 min");
  await click("Break treaty 1 with Mali");
  expect(text()).toMatch("It costs −60 relation with Mali and −20 reputation");
  await click("Keep it");
  await click(/^Break/);
  await click("Yes, break it");
  expect(fake.sent).toEqual([{ case: "breakTreaty", value: { nation: "mali", number: 1 } }]);
});

test("a call says what refusing costs, and what joining means", async () => {
  const call = { nation: "mali", enemy: "japan", received: true, untilTick: 900 };
  await open({ obligations: { calls: [{ ...call, binding: true }] } }, "Calls");
  expect(text("Calls to arms")).toMatch(
    "Refusing ends your defensive pact or alliance with them. It costs −50 relation with Mali and −15 reputation.",
  );
  await click("Join the call of Mali against Japan");
  expect(text()).toMatch("You are at war with Japan at once.");
  expect(text()).toMatch("An honoured call brings +30 relation with Mali and +5 reputation.");
  await click("Not now");
  await click(/^Join/);
  await click("Yes, join the war");
  const value = { caller: "mali", enemy: "japan", join: true };
  expect(fake.sent).toEqual([{ case: "answerCall", value }]);
  await click(/^Join/);
  expect(screen.queryByText(/^Join the war/)).toBeNull();
  await answer(refusal(CommandResultCode.NOT_ABLE));
  expect(text()).toMatch("You cannot join that war now.");
  await show(
    diplomaticView({
      obligations: { calls: [call], pacts: [{ nation: "japan", kind: PactKind.ALLIANCE }] },
    }),
  );
  await click(/^Refuse/);
  expect(text()).toMatch("This call does not bind you, so refusing costs and ends nothing.");
  await click("Not now");
  await click(/^Join/);
  expect(text()).toMatch("You have a pact with Japan, so this gives them notice");
  await show(
    diplomaticView({
      obligations: { calls: [call], pacts: [{ nation: "japan", untilTick: 900 }] },
    }),
  );
  expect(text()).toMatch("You have a pact with Japan, or left one a short while ago, so");
});

test("lists notices of war", async () => {
  await open({}, "Calls");
  expect(text("Notices of war")).toMatch("Nobody has given notice of war.");
  const notices = [
    { nation: "mali", startTick: 900 },
    { nation: "japan", given: true, startTick: 900 },
  ];
  await show(diplomaticView({ obligations: { notices } }));
  expect(text("Notices of war")).toMatch(
    "Mali has given you notice. The war starts by itself in 2 min",
  );
  expect(text("Notices of war")).toMatch("You have given Japan notice.");
});

const group = (name: string) => screen.getByRole("group", { name });
const add = async (column: string, kind?: string) => {
  if (kind) {
    type(`Kind of term: ${column}`, kind);
  }
  await click(`Add to: ${column}`);
};

test("the builder explains the proposal and sends its terms", async () => {
  await open();
  await click("Mali");
  await click("Propose a treaty");
  expect((screen.getByLabelText("With") as HTMLSelectElement).value).toBe("mali");
  await click("Send proposal");
  expect(screen.getByRole("alert").textContent).toBe("Add at least one term.");
  await add("You give");
  expect(document.activeElement).toBe(screen.getByLabelText("What"));
  expect(text()).toMatch("You have 1,000 ducats.");
  await click("Send proposal");
  expect(screen.getByRole("alert").textContent).toMatch("Something is missing.");
  expect(screen.getByLabelText("How many ducats").getAttribute("aria-invalid")).toBe("true");
  type("What", "timber");
  expect(text()).toMatch("You have 100 timber.");
  type("What", "tea");
  expect(text()).toMatch("You have 0 tea.");
  type("How much", "5");
  expect(text("What it means")).toMatch(
    "If Mali sign thisYou give5 tea at onceYou getnothingSending it sets aside 5 tea at once.",
  );
  expect(text("What it means")).toMatch("It stays open for 24 hours.That is more than you have.");
  await add("You get", "technology");
  const offered = [...(screen.getByLabelText("Technology") as HTMLSelectElement).options];
  expect(offered.map(({ text }) => text)).toEqual(["Choose a technology", "Printing (from 1450)"]);
  type("Technology", "printing");
  await add("Both of you", "embargo");
  // Three terms are the most that the test server takes.
  expect(screen.queryByRole("button", { name: /^Add/ })).toBeNull();
  expect(text()).toMatch("A treaty has at most 3 terms.");
  type("No trade with", "japan");
  await click("Send proposal");
  const terms = [
    goods(SENDER, "tea", 5_000n),
    { case: "technology" as const, value: { giver: OTHER, technology: "printing" } },
    {
      case: "embargo" as const,
      value: { sender: true, other: true, nation: "japan", hours: 24 },
    },
  ].map(term);
  expect(fake.sent).toEqual([{ case: "proposeTreaty", value: { nation: "mali", terms } }]);
  await click("Send proposal"); // It waits for the answer to the first.
  expect(fake.sent).toHaveLength(1);
  await answer();
  expect(button("Proposals").getAttribute("aria-pressed")).toBe("true");
  await click("Write a treaty");
  expect((screen.getByLabelText("With") as HTMLSelectElement).value).toBe("");
});

test("the builder has the fields of every kind", async () => {
  await open({ technology: { known: ["printing", "paper"] } }, "Write a treaty");
  await add("You give", "technology");
  const offered = [...(screen.getByLabelText("Technology") as HTMLSelectElement).options];
  expect(offered.map(({ text }) => text)).toEqual([
    "Choose a technology",
    "Paper (from 1400)",
    "Printing (from 1450)",
  ]);
  await click("Remove technology");
  await add("You give", "loan");
  type("How many ducats are lent", "10");
  type("How many are paid back in all", "12");
  type("Every how many hours", "24");
  type("How many times", "3");
  expect(text("What it means")).toMatch("If they sign this");
  expect(text("What it means")).toMatch(
    "a loan of 10 ducats, paid back as 12 ducats in 3 instalments",
  );
  await add("You get", "subsidy");
  await click("Send proposal");
  expect(text()).toMatch("Choose a nation.");
  await click("Start again");
  for (const kind of ["embassy", "tradeAgreement", "peace"]) {
    await add("Both of you", kind);
  }
  expect(group("Both of you: Peace").textContent).toMatch("ends with the signature");
  expect(text("What it means")).toMatch("Sending it sets nothing aside.");
  await click("Start again");
  for (const kind of ["nonAggressionPact", "defensivePact", "alliance"]) {
    await add("Both of you", kind);
    expect(screen.getByLabelText("For how many hours")).toBeTruthy();
    await click(/^Remove/);
  }
  await add("You get", "loan");
  expect(
    screen.getByLabelText("How many ducats are lent").getAttribute("aria-describedby"),
  ).toBeNull();
});

test("a counter-proposal starts from the terms that it answers, and a draft survives", async () => {
  await open(treaties(swap), "Proposals");
  await click(/^Counter/);
  expect(text()).toMatch("Answer Mali with other terms");
  expect(text()).toMatch("Sending this ends their proposal.");
  type("How much", "3");
  await click("Close");
  await click("Diplomacy");
  await click("Send answer");
  const terms = [goods(SENDER, "grain", 3_000n), ducats(OTHER, 9_000n, 2)].map(term);
  expect(fake.sent).toEqual([
    { case: "counterTreaty", value: { nation: "mali", number: 1, terms } },
  ]);
  await click("Close");
  await answer(refusal(CommandResultCode.INVALID_TARGET));
  expect(screen.getByRole("alert").textContent).toMatch("The proposal is gone.");
  await show(diplomaticView());
  await click("Diplomacy");
  expect(text()).toMatch("Their proposal is gone.");
  await click("Nations");
  await click("Mali");
  await click("Propose a treaty");
  expect(text()).not.toMatch("You give5");
  await add("You give");
  await click("Nations");
  await click("Propose a treaty");
  expect(group("You give: Money or goods")).toBeTruthy(); // The draft for the same nation stays.
});

test("what the player changes while the server decides is kept", async () => {
  await open({}, "Write a treaty");
  type("With", "mali");
  await add("You get");
  type("How many ducats", "5");
  await click("Send proposal");
  type("How many ducats", "6");
  await click("Nations");
  await answer();
  expect(button("Nations").getAttribute("aria-pressed")).toBe("true");
  await click("Write a treaty");
  expect((screen.getByLabelText("How many ducats") as HTMLInputElement).value).toBe("6");
});

test("without the catalogue and the economy it still works", async () => {
  vi.mocked(request).mockRejectedValue(new Error("offline"));
  fake.set({
    view: {
      ...diplomaticView({
        ...treaties(swap, paper([], { number: 2, signed: true, breakable: true })),
        obligations: { calls: [{ nation: "mali", enemy: "japan", received: true, binding: true }] },
      }),
      economy: null,
      technology: null,
    },
  });
  render(<Screen />, { wrapper: StrictMode });
  await click("Diplomacy");
  expect(text("Nations")).toMatch("Relation: +25. Reputation: 50.");
  await click("mali");
  await click(/^Break/);
  expect(text()).toMatch("gets a cause for war. What you still owe");
  await click("Calls");
  expect(text()).toMatch("This call binds you. Refusing ends your defensive pact");
  await click(/^Join/);
  expect(text()).not.toMatch("An honoured call");
  await click("Proposals");
  await click(/^Accept/);
  await click("Write a treaty");
  await add("You give");
  await add("You give", "loan");
  await add("You get", "technology");
  expect(screen.getByLabelText("Technology").children).toHaveLength(1);
  type("How many ducats", "5");
  expect(text("What it means")).not.toMatch("It stays open");
});

// The server answers an order before it sends the view with its effect.
const LATE: CommandOutcome = { status: "accepted", tick: 302 };
const at = (tick: number, changes: Sent = {}) => show({ ...diplomaticView(changes), tick });

test("the first proposal is on its way until the view has it", async () => {
  await open({}, "Write a treaty");
  type("With", "mali");
  await add("You get");
  type("How many ducats", "5");
  await click("Send proposal");
  await click("Proposals");
  const sent = "Your proposal to Mali has been sent.";
  expect(text("From you")).toMatch(sent);
  expect(text("From you")).not.toMatch("You have no open proposals.");
  await answer(LATE);
  expect(text("From you")).toMatch(sent);
  await at(301); // It was on its way already.
  expect(text("From you")).toMatch(sent);
  await click("Close");
  await click("Diplomacy");
  expect(text("From you")).toMatch(sent);
  await at(302, treaties(paper([ducats(OTHER, 5_000n)], { proposed: true })));
  expect(text("From you")).not.toMatch(sent);
  expect(text("From you")).toMatch("You propose to Mali");
});

test("a proposal that the server refuses is not on its way", async () => {
  await open({}, "Write a treaty");
  type("With", "mali");
  await add("You get");
  type("How many ducats", "5");
  await click("Send proposal");
  await answer(refusal(CommandResultCode.NOT_ABLE));
  await click("Proposals");
  expect(text("From you")).toMatch("You have no open proposals.");
});

test("a counter-proposal is on its way too, while the one that it answers is busy", async () => {
  await open(treaties(swap), "Proposals");
  await click(/^Counter/);
  await click("Send answer");
  await answer(LATE);
  expect(text("From you")).toMatch("Your proposal to Mali has been sent.");
  expect(text("To you")).toMatch("Sent…");
  await click(/^Accept/);
  expect(screen.queryByText("Sign this with Mali?")).toBeNull();
});

test.each([
  ["signed", /^Accept/, "Yes, sign", swap],
  ["declined", /^Decline/, "", swap],
  ["withdrawn", /^Withdraw/, "", paper([], { proposed: true })],
])(
  "a proposal that is %s takes no other order until the view shows it",
  async (_, name, yes, one) => {
    await open(treaties(one), "Proposals");
    await click(name);
    if (yes) {
      await click(yes);
    }
    await answer(LATE);
    expect(text()).toMatch("Sent…");
    await click(name);
    expect(screen.queryByText("Sign this with Mali?")).toBeNull();
    expect(fake.sent).toHaveLength(1);
    await at(302);
    expect(text()).not.toMatch("Sent…");
  },
);
