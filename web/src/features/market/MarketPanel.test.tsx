import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { Profiler, StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { ApiError, request } from "../../net/api";
import { CongressSchema, ResolutionKind } from "../../net/gen/imperyalismo/v1/congress_pb";
import {
  CommandResultCode,
  ContractSchema,
  OfferSide,
  SolvencyStage,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome } from "../../net/matchStore";
import type { Economy, Market, View } from "../../net/view";
import { EconomyPanel } from "../economy/EconomyPanel";
import { economy, FakeStore, sentCatalogue } from "../economy/testEconomy";
import { usePanels } from "../panel/usePanels";
import { TICKS_PER_HOUR } from "./history";
import { MarketPanel } from "./MarketPanel";
import { market } from "./testMarket";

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
    path === "/api/nations" ? { nations } : sentCatalogue,
  );
  fake = new FakeStore();
  bridge = new EventBridge();
  input = [];
  bridge.on("inputEnabled", (enabled) => input.push(enabled), new AbortController().signal);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

function Screen() {
  const panels = usePanels();
  return (
    <>
      <EconomyPanel store={fake.store} bridge={bridge} panels={panels} />
      <MarketPanel store={fake.store} bridge={bridge} panels={panels} />
    </>
  );
}

const button = (name: string | RegExp) => screen.getByRole("button", { name });
/** Clicks as a browser does, where the button gets the focus. */
const click = async (name: string | RegExp) =>
  act(async () => {
    button(name).focus();
    fireEvent.click(button(name));
  });
const show = (next: Market | null, tick?: number, own: Economy | null = economy()) =>
  act(() => fake.show(own, tick, next));
const answer = (outcome?: CommandOutcome) => act(async () => fake.answer(outcome));
const type = (label: string | RegExp, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
const tick = (label: string | RegExp) => fireEvent.click(screen.getByLabelText(label));
const value = (label: string | RegExp) => (screen.getByLabelText(label) as HTMLInputElement).value;
const panel = () => screen.getByRole("region", { name: "Market" });
const text = () => panel().textContent;
const heading = (name: string) => screen.getByRole("heading", { name });
const refusal = (code: number): CommandOutcome => ({ status: "rejected", code, tick: 1 });

async function open(first: Market, page?: string, own: Economy = economy(), at?: number) {
  fake.show(own, at, first);
  render(<Screen />, { wrapper: StrictMode });
  await click("Market");
  if (page) {
    await click(page);
  }
}

/** Fills in the form, which starts with an offer to sell. */
function fill(good: string, quantity: string, price: string) {
  type("Good", good);
  type("Quantity", quantity);
  type(/^Price/, price);
}

test("there is a button once there is a market and an economy", async () => {
  render(<Screen />);
  expect(screen.queryByRole("button")).toBeNull();
  show(market(), 10, null);
  expect(screen.queryByRole("button")).toBeNull();
  show(market());
  expect(button("Market").getAttribute("aria-expanded")).toBe("false");
});

test("only one panel is open, and the map stays off while they change", async () => {
  await open(market());
  expect(document.activeElement).toBe(heading("Market"));
  expect(input.at(-1)).toBe(false);
  await click("Economy");
  expect(screen.queryByRole("region", { name: "Market" })).toBeNull();
  expect(document.activeElement).toBe(heading("Economy"));
  expect(input.at(-1)).toBe(false);
  await click("Market");
  expect(screen.queryByRole("region", { name: "Economy" })).toBeNull();
  fireEvent.keyDown(window, { key: "Escape" });
  expect(screen.queryByRole("region")).toBeNull();
  expect(document.activeElement).toBe(button("Market"));
  expect(input.at(-1)).toBe(true);
});

test("is drawn again only when the market or the economy changes", async () => {
  const [same, own] = [market(), economy()];
  fake.show(own, 10, same);
  const drawn = vi.fn();
  render(
    <Profiler id="panel" onRender={drawn}>
      <Screen />
    </Profiler>,
  );
  await click("Market");
  for (const page of ["Prices", "Your offers"]) {
    await click(page);
    drawn.mockClear();
    show(same, 11, own);
    show(same, 12, own);
    expect(drawn).not.toHaveBeenCalled();
  }
});

test("shows the offers of others with their tariffs, best first", async () => {
  await open(market());
  const table = screen.getByRole("table", { name: "Tea for sale" });
  const rows = within(table).getAllByRole("row").slice(1);
  expect(rows.map((row) => row.textContent)).toEqual([
    "JapanTariff 5%Buy2033.158",
    "MaliTariff 20%Buy52.93.625",
  ]);
  expect(screen.getByRole("table", { name: "Timber wanted" }).textContent).toMatch("After tariff");
  expect(text()).toMatch("You cannot trade with Ming (trade closed by you).");
});

test("filters by good and by partner, and shows the tariffs with the partner", async () => {
  await open(market());
  type("Good", "tea");
  expect(screen.getAllByRole("table")).toHaveLength(1);
  type("Partner", "mali");
  expect(screen.getAllByRole("row")).toHaveLength(2);
  expect(text()).toMatch(
    "Your tariff on what you buy from Mali: 20%. Theirs on what they buy from you: 25%.",
  );
  expect(text()).not.toMatch("You cannot trade");
  type("Partner", "ming");
  expect(text()).toMatch("You cannot trade with Ming");
  expect(text()).toMatch("No other nation has such an offer for you now.");
});

test("names from the server are only text", async () => {
  const name = "<img src=x>";
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations" ? { nations: [{ key: "japan", name }] } : sentCatalogue,
  );
  await open(market());
  expect(panel().querySelector("img")).toBeNull();
  expect(text()).toMatch(name);
});

test("an offer to sell can be taken with the price that is just enough", async () => {
  await open(market());
  await click("Buy Tea: Japan, 3");
  expect(document.activeElement).toBe(heading("New offer"));
  expect(value("Quantity")).toBe("20");
  expect(value(/^Price/)).toBe("3.158");
  expect(text()).toMatch("You have 1,000 ducats.This offer sets aside 63.16 ducats.");
  await click("Post offer");
  expect(fake.sent).toEqual([
    {
      case: "postOffer",
      value: {
        side: OfferSide.BUY,
        good: "tea",
        quantity: 20_000n,
        price: 3_158n,
        partners: [],
      },
    },
  ]);
  await click("Post offer"); // It is under way, so this does nothing.
  expect(fake.sent).toHaveLength(1);
  await click("Your offers");
  expect(text()).toMatch("Buy tea: sent, not yet on the market.");
  await click("New offer");
  await answer();
  expect(heading("Your offers")).toBeTruthy();
  await click("New offer");
  expect(value("Quantity")).toBe("");
});

test("an offer to buy can be taken, unless the tariff leaves nothing", async () => {
  const offer = { side: OfferSide.BUY, good: "timber", quantity: 1_000n };
  await open(
    market({
      offers: [
        { ...offer, id: 1n, nation: "japan", price: 2_000n },
        { ...offer, id: 2n, nation: "mali", price: 1n },
      ],
    }),
  );
  expect(button(/Mali/).hasAttribute("disabled")).toBe(true);
  await click(/^Sell Timber: Japan/);
  expect((screen.getByLabelText("Sell") as HTMLInputElement).checked).toBe(true);
  expect(value(/^Price/)).toBe("1.8");
});

test("explains what is wrong with an offer, and does not send what cannot be read", async () => {
  await open(market(), "New offer");
  expect(text()).not.toMatch("You have");
  fill("timber", "1.5", "2.5555");
  expect(text()).toMatch("Use whole units.");
  expect(text()).toMatch("Use at most three decimals.");
  expect(screen.getByLabelText("Quantity").getAttribute("aria-invalid")).toBe("true");
  await click("Post offer");
  fill("timber", "101", "2.555");
  expect(text()).toMatch("You have 100 timber.This offer sets aside 101 timber.That is more than");
  tick("Only nations that I choose");
  expect(text()).toMatch("Choose at least one nation.");
  await click("Post offer");
  expect(fake.sent).toEqual([]);
  expect(text()).toMatch("Japan tariff 10%");
  expect(text()).toMatch("Ming trade closed by you");
  tick(/^Japan/);
  tick(/^Mali/);
  tick(/^Japan/);
  // The server decides whether that is too much.
  await click("Post offer");
  expect(fake.sent[0]?.value).toMatchObject({ quantity: 101_000n, partners: ["mali"] });
  await answer(refusal(CommandResultCode.NOT_ABLE));
  expect(screen.getByRole("alert").textContent).toMatch(/^The offer was not posted/);
  expect(value("Quantity")).toBe("101");
  tick("Everyone");
  await click("Post offer");
  expect(fake.sent[1]?.value).toMatchObject({ partners: [] });
});

test("says that a nation with a debt cannot buy, and what a good cost last", async () => {
  const finances = { money: 0n, debt: 5n, stage: SolvencyStage.IN_DEBT };
  await open(
    market({ prices: [{ good: "tea", hourTick: 0, price: 3_100n, quantity: 1_000n }] }),
    "New offer",
    economy({ finances }),
  );
  tick("Buy");
  expect(text()).toMatch("A nation with a debt cannot offer to buy.");
  expect(text()).toMatch("You have 0 ducats.");
  type("Good", "tea");
  expect(text()).toMatch("Last price: 3.1 ducats");
  expect(text()).toMatch("The most you pay");
  expect(text()).not.toMatch("The rules of the game value"); // What nations pay says more.
  type("Good", "silk");
  expect(text()).toMatch("No price is known");
  expect(text()).toMatch(
    "The rules of the game value a unit at 1 ducat, for example in the scores.",
  );
  tick("Sell");
  expect(text()).toMatch("You have 0 silk.");
});

test("says what the rules value a good at only for goods that have such a number", async () => {
  await open(market(), "New offer");
  expect(text()).not.toMatch("The rules of the game value"); // No good is chosen.
  type("Good", "timber");
  expect(text()).toMatch("a unit at 0.25 ducats");
  expect(text()).toMatch("That is not a market price: nations may ask or pay more or less.");
  expect(value(/^Price/)).toBe(""); // The player decides what to type.
  type("Good", "grain"); // A server of before has no number.
  expect(text()).toMatch("No price is known");
  expect(text()).not.toMatch("The rules of the game value");
});

test("says that a nation in default on a loan cannot buy", async () => {
  await open(market(), "New offer");
  tick("Buy");
  const note = "Your nation is in default on a loan.";
  const contract = (pays: boolean, defaulted: boolean) => {
    const { view } = fake.store.getState();
    const sent = create(ContractSchema, { nation: "mali", loan: true, pays, defaulted });
    act(() => fake.set({ view: { ...(view as View), contracts: new Map([["", sent]]) } }));
  };
  for (const [pays, defaulted] of [
    [false, true], // Mali is in default.
    [true, false],
  ] as const) {
    contract(pays, defaulted);
    expect(text()).not.toMatch(note);
  }
  contract(true, true);
  expect(text()).toMatch(note);
  tick("Sell");
  expect(text()).not.toMatch(note);
});

test("lists the nation's own offers, and cancels one", async () => {
  await open(market(), "Your offers");
  const items = within(screen.getByRole("region", { name: "Your offers" })).getAllByRole(
    "listitem",
  );
  expect(items.map((item) => item.querySelector("p")?.textContent)).toEqual([
    "4 left, for at most 2 ducats each.",
    "10 left, for at least 2.5 ducats each.",
  ]);
  expect(items[0]?.textContent).toMatch("Only for Mali");
  expect(items[1]?.textContent).toMatch("Open to everyone");
  await click("Cancel Sell timber at 2.5");
  await click("Cancel Sell timber at 2.5");
  await click("Edit Sell timber at 2.5");
  expect(fake.sent).toEqual([{ case: "cancelOffer", value: { offer: 10n } }]);
  expect(items[1]?.textContent).toMatch("Cancelling…");
  await answer();
  show(market({ ownOffers: [] }));
  expect(document.activeElement).toBe(heading("Your offers"));
  expect(text()).toMatch("Your nation has no open offers.");
});

test("offers of one good are in the order of side and price", async () => {
  const offer = { good: "tea", quantity: 1_000n };
  await open(
    market({
      ownOffers: [
        { ...offer, id: 1n, side: OfferSide.BUY, price: 1_000n },
        { ...offer, id: 2n, side: OfferSide.SELL, price: 3_000n },
        { ...offer, id: 3n, side: OfferSide.SELL, price: 2_000n },
      ],
    }),
    "Your offers",
  );
  expect(screen.getAllByRole("button", { name: /^Edit/ }).map((b) => b.ariaLabel)).toEqual([
    "Edit Sell tea at 2",
    "Edit Sell tea at 3",
    "Edit Buy tea at 1",
  ]);
});

test("a change cancels the offer, and posts the new one once that is accepted", async () => {
  await open(market(), "Your offers");
  await click("Edit Buy tea at 2");
  expect(document.activeElement).toBe(heading("Change an offer"));
  expect(text()).toMatch("The new one comes after others with the same price");
  expect(text()).toMatch("You have 1,000 ducats, and get 8 ducats back from the old offer.");
  expect((screen.getByLabelText(/^Mali/) as HTMLInputElement).checked).toBe(true);
  type(/^Price/, "2.1");
  await click("Save changes");
  expect(fake.sent).toEqual([{ case: "cancelOffer", value: { offer: 11n } }]);
  expect(text()).toMatch("Sent…");
  await answer();
  expect(fake.sent[1]).toMatchObject({
    case: "postOffer",
    value: { good: "tea", quantity: 4_000n, price: 2_100n, partners: ["mali"] },
  });
  await answer();
  expect(heading("Your offers")).toBeTruthy();
});

test("if the new offer is refused, the player learns that the old one is gone", async () => {
  await open(market(), "Your offers");
  await click("Edit Sell timber at 2.5");
  type(/^Price/, "99999999");
  await click("Save changes");
  await answer();
  await answer(refusal(CommandResultCode.MALFORMED));
  expect(screen.getByRole("alert").textContent).toMatch(/^Your old offer is gone/);
  expect(value(/^Price/)).toBe("99999999");
  // It is a new offer now, so there is nothing to cancel.
  type(/^Price/, "3");
  await click("Post offer");
  expect(fake.sent.map((intention) => intention.case)).toEqual([
    "cancelOffer",
    "postOffer",
    "postOffer",
  ]);
});

test("a change goes on when the panel closes, and its failure is still told", async () => {
  await open(market(), "Your offers");
  await click("Edit Sell timber at 2.5");
  await click("Save changes");
  await click("Close");
  await answer();
  expect(fake.sent).toHaveLength(2);
  await answer(refusal(CommandResultCode.NOT_ABLE));
  expect(screen.getByRole("alert").textContent).toMatch(/^Your old offer is gone/);
  await click("Market");
  expect(value("Quantity")).toBe("10");
  await click("Close");
  expect(screen.queryByRole("alert")).toBeNull();
});

test("if the old offer cannot be cancelled, no new one is posted", async () => {
  await open(market(), "Your offers");
  await click("Edit Sell timber at 2.5");
  await click("Save changes");
  await answer(refusal(CommandResultCode.INVALID_TARGET));
  expect(screen.getByRole("alert").textContent).toMatch("gone already");
  expect(fake.sent).toHaveLength(1);
  expect(button("Save changes")).toBeTruthy();
});

test("what the player types while an offer is under way is kept", async () => {
  await open(market(), "Your offers");
  await click("Edit Sell timber at 2.5");
  await click("Save changes");
  type("Quantity", "7");
  await answer();
  expect(fake.sent[1]?.value).toMatchObject({ quantity: 10_000n });
  await click("Prices");
  await answer();
  expect(button("Prices").getAttribute("aria-pressed")).toBe("true");
  await click("New offer");
  expect(value("Quantity")).toBe("7");
  expect(button("Post offer")).toBeTruthy();
});

test("does not offer again what was traded while the player made a change", async () => {
  await open(market(), "Your offers");
  await click("Edit Sell timber at 2.5");
  const left = { id: 10n, side: OfferSide.SELL, good: "timber", quantity: 4_000n, price: 2_500n };
  show(market({ ownOffers: [left] }));
  await click("Save changes");
  expect(fake.sent).toEqual([]);
  expect(screen.getByRole("alert").textContent).toMatch("4 are left");
  show(market({ ownOffers: [] }));
  await click("Save changes");
  expect(fake.sent).toEqual([]);
  expect(screen.getByRole("alert").textContent).toMatch("is gone");
  await click("Post offer");
  expect(fake.sent[0]).toMatchObject({ case: "postOffer", value: { quantity: 10_000n } });
  expect(screen.queryByRole("alert")).toBeNull();
});

test("a change can be given up, or turned to another good", async () => {
  await open(market(), "Your offers");
  await click("Edit Sell timber at 2.5");
  expect(text()).toMatch("and get 10 timber back");
  type("Good", "grain");
  expect(text()).not.toMatch("back from the old offer");
  await click("Leave it as it is");
  expect(fake.sent).toEqual([]);
  expect(document.activeElement).toBe(heading("Your offers"));
});

test("shows what is on the way, and when it arrives", async () => {
  const load = { good: "tea", amount: 5_000n };
  const cargo = [
    { ...load, partner: "mali", arrivalTick: 300 * 130 },
    { ...load, partner: "japan", arrivalTick: 300 * 15 },
    { ...load, partner: "ming", arrivalTick: 300 },
  ];
  await open(market({ cargo }), "Your offers");
  const items = () =>
    within(screen.getByRole("region", { name: "Cargo" }))
      .getAllByRole("listitem")
      .map((item) => item.textContent);
  expect(items()).toEqual([
    "5 teaFrom Ming, arrives within a minute.",
    "5 teaFrom Japan, arrives in 15 min.",
    "5 teaFrom Mali, arrives in 2 h 10 min.",
  ]);
  show(market({ cargo }), 600);
  expect(items()[1]).toMatch("in 13 min");
  act(() => fake.set({ view: null }));
  expect(screen.queryByRole("region")).toBeNull();
});

test("shows what fleets captured, newest first, and nothing without a raid", async () => {
  const load = { good: "tea", amount: 5_000n };
  await open(market(), "Your offers", economy(), 3_000);
  expect(screen.queryByRole("region", { name: "Captured at sea" })).toBeNull();
  const raids = [
    { ...load, number: 1, tick: 100, lost: true, raider: "mali" },
    { ...load, number: 2, tick: 1_500, lost: true },
    { ...load, number: 3, tick: 3_000 },
  ];
  show(market({ raids }), 3_000);
  const items = within(screen.getByRole("region", { name: "Captured at sea" })).getAllByRole(
    "listitem",
  );
  expect(items.map((item) => item.textContent)).toEqual([
    "5 teaCaptured by your ships, just now.",
    "5 teaLost to a fleet that you did not see, 5 min ago.",
    "5 teaLost to Mali, 10 min ago.",
  ]);
});

test("shows the prices of a good as a chart with gaps, and as a table", async () => {
  const at = (hour: number, price: bigint, quantity: bigint) => ({
    ...{ good: "tea", hourTick: hour * TICKS_PER_HOUR },
    ...{ price, quantity },
  });
  const prices = [at(1, 3_000n, 2_000n), at(2, 4_000n, 8_000n), at(5, 3_500n, 1_000n)];
  await open(market({ prices }), "Prices", economy(), 5 * TICKS_PER_HOUR + 1);
  expect(value("Good")).toBe("tea"); // It is the first good with a price.
  expect(text()).toMatch("Last price: 3.5 ducats");
  expect(text()).not.toMatch("The rules of the game value");
  const chart = screen.getByRole("img", { name: /3 to 4 ducats/ });
  expect(chart.querySelectorAll(".dot, .volume")).toHaveLength(6);
  // Two lines: one for hours 1 and 2, and one for hour 5.
  expect(chart.querySelector(".price")?.getAttribute("d")).toMatch(/^M[^ML]+L[^ML]+M[^ML]+$/);
  expect(chart.querySelector("title")?.textContent).toBe("4 h ago: 3 ducats, 2 traded");
  const rows = screen.getAllByRole("row").slice(1);
  expect(rows.map((row) => row.textContent)).toEqual(["This hour3.51", "3 h ago48", "4 h ago32"]);
  type("Good", "silk");
  expect(text()).toMatch("Silk was not traded in the last 48 hours.");
  expect(text()).toMatch("The rules of the game value a unit at 1 ducat,");
});

test("one price is drawn too, and one that is too old is not", async () => {
  const prices = [{ good: "tea", hourTick: 0, price: 3_000n, quantity: 2_000n }];
  const same = market({ prices });
  await open(same, "Prices");
  expect(screen.getByRole("img", { name: /was 3 ducats/ })).toBeTruthy();
  show(same, 48 * TICKS_PER_HOUR + 1);
  expect(screen.queryByRole("img")).toBeNull();
  act(() => fake.set({ view: null }));
  expect(screen.queryByRole("region")).toBeNull();
});

test("without the catalogue the goods of the nation and the market can be chosen", async () => {
  vi.mocked(request).mockRejectedValue(new ApiError("internal"));
  const bare = market({ offers: [], ownOffers: [], partners: [] });
  await open(bare, "Prices");
  expect(screen.getByRole("alert").textContent).toMatch("could not be loaded");
  expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual([
    "grain",
    "timber",
  ]);
  show(bare, 10, economy({ stock: [] }));
  expect(text()).toMatch("was not traded");
});

const entry = (name: string) => screen.getByRole("listitem", { name });
const inEntry = (name: string) => within(entry(name));
const press = async (nation: string, name: string) =>
  act(async () => {
    const found = inEntry(nation).getByRole("button", { name });
    found.focus();
    fireEvent.click(found);
  });
const rate = (nation: string) =>
  inEntry(nation).getByLabelText(`Your new tariff on ${nation}, in percent`) as HTMLInputElement;
const setRate = (nation: string, percent: string) =>
  fireEvent.change(rate(nation), { target: { value: percent } });
const partner = { nation: "japan", tariff: 10, tariffAbroad: 10 };
const off = (nation: string, name: string) =>
  inEntry(nation).getByRole("button", { name }).getAttribute("aria-disabled");

test("lists each nation with both tariffs and who has closed trade", async () => {
  const partners = [
    { nation: "ming", tariff: 0, tariffAbroad: 50, embargo: true, embargoAbroad: true },
    { nation: "mali", tariff: 20, tariffAbroad: 25, embargoAbroad: true },
    { nation: "japan", tariff: 5, tariffAbroad: 10 },
    { nation: "inca", tariff: 10, tariffAbroad: 10, embargo: true },
  ];
  await open(market({ partners }), "Partners");
  const facts = [...panel().querySelectorAll("li dl")].map((list) => list.textContent);
  expect(
    screen.getAllByRole("listitem").map((item) => item.querySelector("strong")?.textContent),
  ).toEqual(["inca", "Japan", "Mali", "Ming"]);
  expect(facts[1]).toBe(
    "Your tariff5% on what you buy from themTheir tariff10% on what they buy from youTradeOpen",
  );
  expect(facts[0]).toMatch("TradeClosed by you");
  expect(facts[2]).toMatch("TradeClosed by Mali");
  expect(facts[3]).toMatch("TradeClosed by you and by Ming");
  expect(entry("Ming").textContent).toMatch("trade stays closed while Ming keeps it closed");
  expect(entry("inca").textContent).toMatch("Opening does not mend the relation.");
  expect(screen.queryByLabelText("Find a nation")).toBeNull();
});

test("says that the Congress has closed trade, and with whom", async () => {
  const partners = [
    { ...partner, nation: "mali", embargo: true },
    { ...partner, embargoAbroad: true },
  ];
  await open(market({ partners }), "Partners");
  const law = async (nation: string, kind = ResolutionKind.EMBARGO) => {
    const view = fake.store.getState().view as View;
    const congress = create(CongressSchema, { inForce: { kind, nation } });
    await act(async () => fake.set({ view: { ...view, congress } }));
  };
  await law("mali");
  expect(entry("Mali").textContent).toMatch("TradeClosed by the Congress");
  expect(entry("Mali").textContent).toMatch(
    "The Congress keeps this trade closed, whatever you set.",
  );
  expect(entry("Japan").textContent).toMatch("TradeClosed by Japan");
  await law(fake.store.getState().view?.nation as string);
  expect(entry("Japan").textContent).toMatch("TradeClosed by the Congress");
  await law("mali", ResolutionKind.CLAIM);
  expect(entry("Mali").textContent).toMatch("TradeClosed by you");
});

test("finds a nation by name once there are many", async () => {
  const names = ["japan", "mali", "ming", "inca", "oyo", "siam", "venice"];
  await open(market({ partners: names.map((nation) => ({ ...partner, nation })) }), "Partners");
  type("Find a nation", " mA ");
  expect(screen.getAllByRole("listitem")).toHaveLength(1);
  expect(entry("Mali")).toBeTruthy();
  type("Find a nation", "atlantis");
  expect(text()).toMatch("No nation has such a name.");
});

test("sets a tariff, and goes back to the usual one", async () => {
  await open(market(), "Partners");
  expect(entry("Japan").textContent).toMatch("from 0 to 50. The usual tariff is 10%.");
  for (const wrong of ["", "1.5", "-1", "1000"]) {
    setRate("Japan", wrong);
    await act(async () => fireEvent.submit(rate("Japan").closest("form") as HTMLFormElement));
  }
  expect(rate("Japan").getAttribute("aria-invalid")).toBe("true");
  expect(entry("Japan").textContent).toMatch("Write a whole number");
  expect(fake.sent).toEqual([]);
  setRate("Japan", "15");
  await press("Japan", "Set tariff");
  await press("Japan", "Set tariff"); // It is under way, so this does nothing.
  await press("Japan", "Back to the usual tariff");
  expect(fake.sent).toEqual([{ case: "setTariff", value: { nation: "japan", percent: 15 } }]);
  expect(entry("Japan").textContent).toMatch("Sent…");
  expect(off("Mali", "Set tariff")).toBe("false");
  await answer();
  expect(rate("Japan").value).toBe("");
  show(market());
  await press("Japan", "Back to the usual tariff");
  expect(fake.sent[1]).toEqual({ case: "setTariff", value: { nation: "japan" } });
  setRate("Japan", "7"); // What is typed meanwhile is kept.
  await answer();
  expect(rate("Japan").value).toBe("7");
});

test.each([
  [CommandResultCode.MALFORMED, "does not take such a percentage"],
  [CommandResultCode.INVALID_TARGET, "not a partner in this match"],
  [CommandResultCode.NOT_ABLE, "cannot do that now"],
  [CommandResultCode.RATE_LIMITED, "too many came at once"],
  [99, "The server refused the order."],
])("says why a tariff was refused with code %i, and keeps it", async (code, words) => {
  await open(market(), "Partners");
  setRate("Mali", "60");
  await press("Mali", "Set tariff");
  await answer(refusal(code));
  expect(screen.getByRole("alert").textContent).toMatch(words);
  expect(rate("Mali").value).toBe("60");
  await click("Close");
  await click("Market");
  expect(rate("Mali").value).toBe("60");
});

test("closes trade only after asking", async () => {
  await open(market(), "Partners");
  const close = () => inEntry("Japan").getByRole("button", { name: "Close trade" });
  await press("Japan", "Close trade");
  expect(close().getAttribute("aria-expanded")).toBe("true");
  expect(entry("Japan").textContent).toMatch(
    "no longer match, and you no longer see each other's. Goods under way still arrive. The relation suffers, and you cannot change this again for 12 hours.",
  );
  await press("Japan", "Keep trade open");
  expect(document.activeElement).toBe(close());
  await press("Japan", "Close trade");
  await press("Japan", "Close trade");
  expect(screen.queryByRole("button", { name: "Yes, close trade" })).toBeNull();
  await press("Japan", "Close trade");
  expect(fake.sent).toEqual([]);
  await press("Japan", "Yes, close trade");
  expect(fake.sent).toEqual([{ case: "setEmbargo", value: { nation: "japan", closed: true } }]);
  expect(document.activeElement).toBe(close());
  expect(off("Japan", "Close trade")).toBe("true");
  await press("Japan", "Close trade");
  expect(screen.queryByRole("button", { name: "Yes, close trade" })).toBeNull();
  expect(entry("Japan").textContent).toMatch("Sent…");
  await answer();
  expect(off("Japan", "Close trade")).toBe("true"); // The view does not show it yet.
  show(market());
  expect(off("Japan", "Close trade")).toBe("false");
});

test("opens trade, which needs no question", async () => {
  await open(market(), "Partners");
  await press("Ming", "Open trade");
  expect(fake.sent).toEqual([{ case: "setEmbargo", value: { nation: "ming", closed: false } }]);
});

test.each([
  [CommandResultCode.NOT_ABLE, "too soon after your last change"],
  [CommandResultCode.INVALID_TARGET, "not a partner in this match"],
  [99, "The server refused the order."],
])("says why an embargo was refused with code %i", async (code, words) => {
  await open(market(), "Partners");
  await press("Ming", "Open trade");
  await answer(refusal(code));
  expect(screen.getByRole("alert").textContent).toMatch(words);
  expect(off("Ming", "Open trade")).toBe("false");
});

test("counts down until the embargo can change again", async () => {
  const at = 300 * 721;
  const partners = [{ ...partner, embargoChangeTick: at }];
  const same = market({ partners });
  await open(same, "Partners", economy(), 300);
  expect(entry("Japan").textContent).toMatch("You can change this again in 12 h.");
  expect(off("Japan", "Close trade")).toBe("true");
  await press("Japan", "Close trade");
  expect(screen.queryByRole("button", { name: "Yes, close trade" })).toBeNull();
  show(same, at - 1);
  expect(entry("Japan").textContent).toMatch("again within a minute.");
  expect(off("Japan", "Close trade")).toBe("true");
  show(same, at);
  expect(entry("Japan").textContent).not.toMatch("again");
  expect(off("Japan", "Close trade")).toBe("false");
  act(() => fake.set({ view: null }));
  expect(screen.queryByRole("region")).toBeNull();
});

// The server answers an order before it sends the view with its effect.
test("the first offer is on its way until the view has it", async () => {
  const none = market({ ownOffers: [] });
  await open(none);
  await click("New offer");
  fill("timber", "10", "3");
  await click("Post offer");
  await answer();
  expect(heading("Your offers")).toBeTruthy();
  const sent = "Sell timber: sent, not yet on the market.";
  expect(text()).toMatch(sent);
  expect(text()).not.toMatch("Your nation has no open offers.");
  show(none, 10); // It was on its way already.
  expect(text()).toMatch(sent);
  await click("Close");
  await click("Market");
  expect(text()).toMatch(sent);
  show(market(), 11);
  expect(text()).not.toMatch(sent);
  expect(button("Edit Sell timber at 2.5")).toBeTruthy();
});

test("an offer that the server refuses is not on its way", async () => {
  await open(market({ ownOffers: [] }));
  await click("New offer");
  fill("timber", "10", "3");
  await click("Post offer");
  await answer(refusal(CommandResultCode.NOT_ABLE));
  await click("Your offers");
  expect(text()).toMatch("Your nation has no open offers.");
});

test("an offer that is cancelled takes no other order until the view is without it", async () => {
  await open(market(), "Your offers");
  await click("Cancel Sell timber at 2.5");
  await answer();
  expect(text()).toMatch("Cancelling…");
  await click("Cancel Sell timber at 2.5");
  await click("Edit Sell timber at 2.5");
  expect(fake.sent).toHaveLength(1);
  expect(heading("Your offers")).toBeTruthy();
  show(market({ ownOffers: [] }), 11);
  expect(text()).toMatch("Your nation has no open offers.");
});

test("a changed offer shows as cancelled and as sent until the view has the new one", async () => {
  await open(market(), "Your offers");
  await click("Edit Sell timber at 2.5");
  await click("Save changes");
  await answer({ status: "accepted", tick: 11 }); // The new one does not wait for a view.
  expect(fake.sent).toHaveLength(2);
  await answer({ status: "accepted", tick: 12 });
  expect(text()).toMatch("Cancelling…");
  expect(text()).toMatch("Sell timber: sent, not yet on the market.");
  show(market({ ownOffers: [] }), 11);
  expect(text()).not.toMatch("Cancelling…");
  expect(text()).toMatch("Sell timber: sent, not yet on the market.");
  show(market(), 12);
  expect(text()).not.toMatch("not yet on the market");
});

test("a tariff and an embargo stay busy until the view shows them", async () => {
  await open(market(), "Partners");
  setRate("Japan", "15");
  await press("Japan", "Set tariff");
  await press("Ming", "Open trade");
  await answer();
  await answer();
  for (const [nation, name] of [
    ["Japan", "Set tariff"],
    ["Japan", "Back to the usual tariff"],
    ["Ming", "Open trade"],
  ] as const) {
    expect(off(nation, name)).toBe("true");
    await press(nation, name);
  }
  expect(fake.sent).toHaveLength(2);
  show(market(), 11);
  expect(off("Japan", "Set tariff")).toBe("false");
  expect(off("Ming", "Open trade")).toBe("false");
});
