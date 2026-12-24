import { expect, test } from "vitest";
import { HOURS, historyOf, hourOf, lastPrice, TICKS_PER_HOUR } from "./history";
import { market } from "./testMarket";

const at = (hour: number, good = "tea") => ({
  good,
  hourTick: hour * TICKS_PER_HOUR,
  price: BigInt(hour),
  quantity: 1_000n,
});

test("the minute that ends with an hour belongs to it", () => {
  expect([0, 1, TICKS_PER_HOUR, TICKS_PER_HOUR + 1].map(hourOf)).toEqual([0, 0, 0, 1]);
});

test("an hour without trades is a gap, and what is older than 48 hours is left out", () => {
  const history = historyOf(
    market({ prices: [at(2), at(3), at(49), at(50), at(50, "silk")] }),
    "tea",
    50,
  );
  expect(history).toHaveLength(HOURS);
  expect(history.map((price) => price?.price).filter(Boolean)).toEqual([3n, 49n, 50n]);
  expect(history[0]?.price).toBe(3n);
  expect(history[1]).toBeUndefined();
  expect(history.at(-1)?.price).toBe(50n);
});

test("the last price is that of the newest hour", () => {
  const known = market({ prices: [at(7), at(9), at(8), at(10, "silk")] });
  expect(lastPrice(known, "tea")?.price).toBe(9n);
  expect(lastPrice(known, "paper")).toBeUndefined();
});
