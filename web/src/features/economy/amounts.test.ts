import { expect, test } from "vitest";
import { formatAmount, formatChange, formatMoney, formatShare } from "./amounts";

test.each([
  [0n, "0", "0"],
  [1n, "0.001", "+0.001"],
  [-70n, "−0.07", "−0.07"],
  [500n, "0.5", "+0.5"],
  [1_000n, "1", "+1"],
  [10_000n, "10", "+10"],
  [1_234_500n, "1,234.5", "+1,234.5"],
  [-1_234_005n, "−1,234.005", "−1,234.005"],
  [2n ** 63n - 1n, "9,223,372,036,854,775.807", "+9,223,372,036,854,775.807"],
])("%s thousandths are %s", (amount, plain, change) => {
  expect(formatAmount(amount)).toBe(plain);
  expect(formatChange(amount)).toBe(change);
});

test("money has its unit, and shares are percentages", () => {
  expect(formatMoney(1_500n)).toBe("1.5 ducats");
  expect([0, 71, 500, 1000].map(formatShare)).toEqual(["0%", "7.1%", "50%", "100%"]);
});
