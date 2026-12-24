import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { Profiler, StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { ApiError, request } from "../../net/api";
import {
  CommandResultCode,
  OfferSide,
  SolvencyStage,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome } from "../../net/matchStore";
import type { Economy, Market } from "../../net/view";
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
  type("Good", "silk");
  expect(text()).toMatch("No price is known");
  tick("Sell");
  expect(text()).toMatch("You have 0 silk.");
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

test("shows the prices of a good as a chart with gaps, and as a table", async () => {
  const at = (hour: number, price: bigint, quantity: bigint) => ({
    ...{ good: "tea", hourTick: hour * TICKS_PER_HOUR },
    ...{ price, quantity },
  });
  const prices = [at(1, 3_000n, 2_000n), at(2, 4_000n, 8_000n), at(5, 3_500n, 1_000n)];
  await open(market({ prices }), "Prices", economy(), 5 * TICKS_PER_HOUR + 1);
  expect(value("Good")).toBe("tea"); // It is the first good with a price.
  expect(text()).toMatch("Last price: 3.5 ducats");
  const chart = screen.getByRole("img", { name: /3 to 4 ducats/ });
  expect(chart.querySelectorAll(".dot, .volume")).toHaveLength(6);
  // Two lines: one for hours 1 and 2, and one for hour 5.
  expect(chart.querySelector(".price")?.getAttribute("d")).toMatch(/^M[^ML]+L[^ML]+M[^ML]+$/);
  expect(chart.querySelector("title")?.textContent).toBe("4 h ago: 3 ducats, 2 traded");
  const rows = screen.getAllByRole("row").slice(1);
  expect(rows.map((row) => row.textContent)).toEqual(["This hour3.51", "3 h ago48", "4 h ago32"]);
  type("Good", "silk");
  expect(text()).toMatch("Silk was not traded in the last 48 hours.");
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
