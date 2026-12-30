import { t } from "../../i18n";
import type { MarketPrice } from "../../net/gen/imperyalismo/v1/server_pb";
import type { Market } from "../../net/view";

/** The server runs 5 ticks a second. */
export const TICKS_PER_HOUR = 18_000;
/** How many hours the server remembers. */
export const HOURS = 48;

/** The hour in which the market runs at a tick. The minute that ends with an hour belongs to it. */
export function hourOf(tick: number): number {
  return Math.floor(Math.max(0, tick - 1) / TICKS_PER_HOUR);
}

/** The newest price of a good, if there is one. */
export function lastPrice(market: Market, good: string): Readonly<MarketPrice> | undefined {
  let last: Readonly<MarketPrice> | undefined;
  for (const price of market.prices.values()) {
    if (price.good === good && (!last || price.hourTick > last.hourTick)) {
      last = price;
    }
  }
  return last;
}

/** What a good cost in the last 48 hours, oldest first. An hour without trades is undefined. */
export function historyOf(
  market: Market,
  good: string,
  hour: number,
): (Readonly<MarketPrice> | undefined)[] {
  const prices = [...market.prices.values()].filter((price) => price.good === good);
  return Array.from({ length: HOURS }, (_, i) =>
    prices.find(({ hourTick }) => hourTick === (hour - HOURS + 1 + i) * TICKS_PER_HOUR),
  );
}

export function describeHour(ago: number): string {
  return ago === 0 ? t("market.thisHour") : t("market.hAgo", { ago });
}
