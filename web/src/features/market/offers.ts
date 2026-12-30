/**
 * What the market screen works out to explain an offer. The server decides everything: these are the
 * formulas of "Market" in docs/design/gameplay.md, for display.
 */

import { t } from "../../i18n";
import { type Offer, OfferSide, type TradePartner } from "../../net/gen/imperyalismo/v1/server_pb";
import type { Market } from "../../net/view";
import { formatAmount } from "../economy/amounts";
import type { Amount } from "../economy/catalogue";

/**
 * The numbers of "Tariffs" and "Embargoes" in docs/design/gameplay.md. The server does not send them, so
 * they are here to explain the rules. The server alone decides what it takes.
 */
export const RULES = { leastTariff: 0, mostTariff: 50, usualTariff: 10, embargoHours: 12 } as const;

/** The largest number that a message holds. */
const LARGEST = 2n ** 63n - 1n;

/** What a player typed, in thousandths, or what is wrong with it. */
export type Typed = { readonly amount: bigint } | { readonly wrong: string };

/** Reads an amount exactly. A comma is refused, because it means different things to different people. */
export function parseAmount(text: string): Typed {
  const [, whole, fraction = ""] = /^(\d+)(?:\.(\d+))?$/.exec(text.trim()) ?? [];
  if (whole === undefined) {
    return { wrong: t("market.writeANumberSuchAs1200") };
  }
  if (fraction.length > 3) {
    return { wrong: t("market.useAtMostThreeDecimals") };
  }
  const amount = BigInt(whole + fraction.padEnd(3, "0"));
  if (amount === 0n) {
    return { wrong: t("market.itMustBeMoreThan0") };
  }
  return amount > LARGEST ? { wrong: t("market.theNumberIsTooLarge") } : { amount };
}

/** The same for a quantity, which has whole units. */
export function parseQuantity(text: string): Typed {
  const typed = parseAmount(text);
  return "amount" in typed && typed.amount % 1000n !== 0n
    ? { wrong: t("market.useWholeUnits") }
    : typed;
}

/** Writes an amount as {@link parseAmount} reads it. */
export function toText(amount: bigint): string {
  return formatAmount(amount).replaceAll(",", "");
}

/** The least that a buyer must offer for a seller to get its limit after a tariff in percent. */
export function withTariff(price: bigint, tariff: number): bigint {
  const rest = BigInt(100 - tariff);
  return (price * 100n + rest - 1n) / rest;
}

/** The most that a seller can ask of a buyer with this limit, who takes a tariff in percent. */
export function afterTariff(price: bigint, tariff: number): bigint {
  return (price * BigInt(100 - tariff)) / 100n;
}

/** An offer as it looks to the player's nation. */
export interface Deal {
  readonly offer: Readonly<Offer>;
  readonly tariff: number;
  /** The price at which the player's nation can take it: what it pays, or what it gets. */
  readonly price: bigint;
}

/** The offers of others for a good on one side, the best for the player's nation first. */
export function dealsFor(market: Market, good: string, side: OfferSide, partner: string): Deal[] {
  const selling = side === OfferSide.SELL;
  return [...market.offers.values()]
    .filter((offer) => offer.good === good && offer.side === side)
    .filter(({ nation }) => !partner || nation === partner)
    .map((offer) => {
      const { tariff = 0, tariffAbroad = 0 } = market.partners.get(offer.nation) ?? {};
      // The buyer's nation sets the tariff.
      return selling
        ? { offer, tariff, price: withTariff(offer.price, tariff) }
        : { offer, tariff: tariffAbroad, price: afterTariff(offer.price, tariffAbroad) };
    })
    .sort(
      (a, b) =>
        Number(selling ? a.price - b.price : b.price - a.price) ||
        a.offer.nation.localeCompare(b.offer.nation),
    );
}

/** What the server sets aside for an offer. */
export function setAside(side: OfferSide, good: string, quantity: bigint, price: bigint): Amount {
  return side === OfferSide.SELL
    ? { good, amount: quantity }
    : { good: "", amount: (quantity * price) / 1000n };
}

/** Says who has closed trade, or nothing if it is open. */
export function describeEmbargo({
  embargo,
  embargoAbroad,
}: Pick<TradePartner, "embargo" | "embargoAbroad">): string {
  if (embargo) {
    return embargoAbroad ? t("market.tradeClosedByBoth") : t("market.tradeClosedByYou");
  }
  return embargoAbroad ? t("market.tradeClosedByThem") : "";
}

/** What the player has typed for an offer. */
export interface Draft {
  readonly side: OfferSide;
  readonly good: string;
  readonly quantity: string;
  readonly price: string;
  /** Only for the partners below. */
  readonly restricted: boolean;
  readonly partners: readonly string[];
  /** The offer that it replaces, and what was left of that when the player last saw it. */
  readonly editing?: { readonly id: bigint; readonly left: bigint } | undefined;
}

export const EMPTY_DRAFT: Draft = {
  side: OfferSide.SELL,
  good: "",
  quantity: "",
  price: "",
  restricted: false,
  partners: [],
};
