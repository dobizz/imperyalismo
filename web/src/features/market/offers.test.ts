import { expect, test } from "vitest";
import { OfferSide } from "../../net/gen/imperyalismo/v1/server_pb";
import {
  afterTariff,
  dealsFor,
  describeEmbargo,
  parseAmount,
  parseQuantity,
  setAside,
  toText,
  withTariff,
} from "./offers";
import { market } from "./testMarket";

test.each([
  ["1", 1_000n],
  [" 3.25 ", 3_250n],
  ["0.001", 1n],
  ["007.100", 7_100n],
  // More than a float holds exactly.
  ["9007199254740993.001", 9_007_199_254_740_993_001n],
  ["9223372036854775.807", 2n ** 63n - 1n],
])("%s is read exactly", (text, amount) => {
  expect(parseAmount(text)).toEqual({ amount });
});

test.each([
  ["", "without commas"],
  ["1,5", "without commas"],
  ["-1", "without commas"],
  ["1e3", "without commas"],
  [".5", "without commas"],
  ["1.", "without commas"],
  ["1.2345", "three decimals"],
  ["1.0000", "three decimals"],
  ["0.000", "more than 0"],
  ["9223372036854775.808", "too large"],
])("%s is refused", (text, words) => {
  expect(parseAmount(text)).toEqual({ wrong: expect.stringContaining(words) });
});

test("a quantity has whole units", () => {
  expect(parseQuantity("12.000")).toEqual({ amount: 12_000n });
  expect(parseQuantity("1.5")).toEqual({ wrong: "Use whole units." });
  expect(parseQuantity("x")).toEqual(parseAmount("x"));
});

test("an amount can be read again as it is written", () => {
  expect(toText(1_234_567_800n)).toBe("1234567.8");
  expect(parseAmount(toText(1_234_567_800n))).toEqual({ amount: 1_234_567_800n });
});

test("the price at which an offer can be taken is just enough", () => {
  for (const tariff of [0, 1, 10, 33, 50]) {
    for (const price of [1n, 2n, 999n, 1_000n, 1_001n, 3_333n]) {
      const pays = withTariff(price, tariff);
      expect(afterTariff(pays, tariff)).toBeGreaterThanOrEqual(price);
      expect(afterTariff(pays - 1n, tariff)).toBeLessThan(price);
      const asks = afterTariff(price, tariff);
      expect(withTariff(asks, tariff)).toBeLessThanOrEqual(price);
      expect(withTariff(asks + 1n, tariff)).toBeGreaterThan(price);
    }
  }
});

test("the best offer for the player comes first, tariff included", () => {
  const list = (good: string, side: OfferSide, partner = "") =>
    dealsFor(market(), good, side, partner).map(({ offer, tariff, price }) => [
      offer.nation,
      tariff,
      price,
    ]);
  // Mali asks for less, but its goods cost more with the tariff.
  expect(list("tea", OfferSide.SELL)).toEqual([
    ["japan", 5, 3_158n],
    ["mali", 20, 3_625n],
  ]);
  // Mali pays more, but takes more of it.
  expect(list("timber", OfferSide.BUY)).toEqual([
    ["japan", 10, 900n],
    ["mali", 25, 825n],
  ]);
  expect(list("tea", OfferSide.SELL, "mali")).toHaveLength(1);
  expect(list("tea", OfferSide.BUY)).toEqual([]);
});

test("equal offers are in the order of their nations, also without a word about those", () => {
  const offer = { side: OfferSide.SELL, good: "tea", quantity: 1_000n, price: 5n };
  const equal = market({
    offers: [
      { ...offer, id: 1n, nation: "mali" },
      { ...offer, id: 2n, nation: "japan" },
    ],
    partners: [],
  });
  const deals = dealsFor(equal, "tea", OfferSide.SELL, "");
  expect(deals.map((deal) => deal.offer.nation)).toEqual(["japan", "mali"]);
  expect(deals[0]).toMatchObject({ tariff: 0, price: 5n });
});

test("goods or money are set aside", () => {
  expect(setAside(OfferSide.SELL, "tea", 3_000n, 1_500n)).toEqual({ good: "tea", amount: 3_000n });
  expect(setAside(OfferSide.BUY, "tea", 3_000n, 1_501n)).toEqual({ good: "", amount: 4_503n });
});

test("says who has closed trade", () => {
  const say = (embargo: boolean, embargoAbroad: boolean) =>
    describeEmbargo({ embargo, embargoAbroad });
  expect(say(false, false)).toBe("");
  expect(say(true, false)).toBe("trade closed by you");
  expect(say(false, true)).toBe("trade closed by them");
  expect(say(true, true)).toBe("trade closed by you and them");
});
