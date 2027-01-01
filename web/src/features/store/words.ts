/**
 * All texts of the store. They follow docs/design/monetization.md and promise nothing more than it does. Names, prices,
 * currencies and periods of products are not here, because they come from the server.
 */

import { formatCurrency, formatList, formatNumber, type Line, t } from "../../i18n";
import { moment } from "../admin/moderation";
import type { Item, Money, Offer, Right, Sale } from "./store";

export const STORE_TITLE = t("store.store");

export const PROMISE = t("store.theGameIsFreeAndThe");

export const CLOSED = t("store.nothingIsSoldAtTheMoment");

/** The same numbers as in the server, whose tests read them here. */
export const FREE_MATCHES = 2;
export const PREMIUM_MATCHES = 6;
export const FREE_HISTORY_DAYS = 30;
export const GRACE_DAYS = 7;

/** What an account gives: the key of the subject, then free, then premium. */
export const COMPARISON = [
  ["store.matchesOf714And30", t("store.yes"), t("store.yes")],
  ["store.theFullMapAllNationsAnd", t("store.yes"), t("store.yes")],
  ["store.yourNation", t("store.drawnAtRandom"), t("store.youMayReserveOneBeforeThe")],
  ["store.matchesWithoutAnEnd", t("store.join"), t("store.joinAndHost")],
  ["store.activeMatchesAtOnce", formatNumber(FREE_MATCHES), formatNumber(PREMIUM_MATCHES)],
  [
    "store.resultsOfFinishedMatches",
    t("store.forDaysAfterTheEnd", { days: FREE_HISTORY_DAYS }),
    t("store.asLongAsTheGameKeeps"),
  ],
] as const;

const GIVES: Readonly<Record<string, string>> = {
  nation_pick: t("store.reserveYourNationBeforeAMatch"),
  infinite_match: t("store.hostMatchesWithoutAnEnd"),
  mcp_access: t("store.connectAnAiAgent"),
};

export const giftText = ({ key, item }: Item): string =>
  key === "cosmetic" ? t("store.cosmetic", { item }) : (GIVES[key] ?? key);

/** All that some things give together. The server counts an account as premium with either of the first two. */
export function gifts(items: readonly Item[]): Line[] {
  const premium = items.some(({ key }) => key === "nation_pick" || key === "infinite_match");
  return [
    ...items.map((item) => ({ key: `${item.key} ${item.item}`, text: giftText(item) })),
    ...(premium
      ? [{ key: "matches", text: t("store.upToActiveMatchesAtOnce", { matches: PREMIUM_MATCHES }) }]
      : []),
  ];
}

/** An amount exactly as the server sent it. The currency is a code, because many countries have a dollar. */
export function formatPrice({ minor, currency, places }: Money): string {
  // Text and not a number, so that nothing is ever rounded.
  const digits = String(minor).padStart(places + 1, "0");
  const point = digits.length - places;
  const amount = places ? `${digits.slice(0, point)}.${digits.slice(point)}` : digits;
  return formatCurrency(amount, currency, places);
}

type Unit = "year" | "month" | "day";
const LENGTH = { year: "store.years", month: "store.months", day: "store.days" } as const;
const EVERY = {
  year: "store.everyYear",
  month: "store.everyMonth",
  day: "store.everyDay",
} as const;

/** The units of a period, the longest first. */
function unitsOf({ months, days }: Offer["period"]): [Unit, number][] {
  const units: [Unit, number][] = months % 12 === 0 ? [["year", months / 12]] : [["month", months]];
  return [...units, ["day", days] satisfies [Unit, number]].filter(([, count]) => count > 0);
}

/** "USD 5.99 every month" */
export function priceText({ price: money, recurring, period }: Offer): string {
  const price = formatPrice(money);
  const units = unitsOf(period);
  const [only] = units;
  if (recurring && only && units.length === 1) {
    const [unit, count] = only;
    return t(EVERY[unit], { price, count });
  }
  if (!only) {
    return t("store.once", { price });
  }
  const length = formatList(units.map(([unit, count]) => t(LENGTH[unit], { count })));
  return t(recurring ? "store.every" : "store.onceFor", { price, length });
}

/** When a product is charged, and what ends it. */
export function termsText({ recurring, period }: Offer): string {
  if (recurring) {
    return t("store.itRenewsByItselfAtThis");
  }
  return unitsOf(period).length > 0
    ? t("store.onePaymentItNeverRenewsIf")
    : t("store.onePaymentItDoesNotEnd");
}

export const buyText = (offer: Offer, seller: string) =>
  t(offer.recurring ? "store.subscribe" : "store.buy", { seller, price: priceText(offer) });

export function obstacleText({ obstacle, covered_until: until, recurring }: Offer): string {
  switch (obstacle) {
    case "owned":
      return recurring ? t("store.youHaveThisSubscriptionItIs") : t("store.youHaveThisAlready");
    case "pending":
      return t("store.aPaymentOfYoursForThis");
    case "covered":
      return until
        ? t("store.youAlreadyHaveAllThatThis", { until: moment(until) })
        : t("store.youAlreadyHaveAllThatThis2");
    default:
      return "";
  }
}

/** What a buyer should know. The rules for refunds are still missing in the design, see "Before charging anyone" there. */
export const BEFORE_PAYING: readonly Line[] = [
  { key: "price", text: t("store.thePriceIsAllThatYou") },
  { key: "paying", text: t("store.youPayOnThePageOf") },
  { key: "cancelling", text: t("store.whenYouCancelASubscriptionYou") },
  { key: "renewal", text: t("store.ifARenewalCannotBePaid", { days: GRACE_DAYS }) },
  { key: "refund", text: t("store.ifAPaymentIsRefundedOr") },
  { key: "end", text: t("store.ifPremiumEndsYouStayIn") },
];

const TAKEN_BACK = t("store.thePaymentWasRefundedOrIs");

/** The last moment of what a sale gives now, or undefined if it gives nothing now or never ends. */
const lastDay = (gives: Right[]) =>
  gives
    .filter(({ state, until }) => state === "now" && until)
    .map(({ until }) => until as string)
    .sort()
    .at(-1);

/** What the server did about something that the player already had. Undefined if the usual text says it all. */
function duplicateText({ status, recurring, revoked, id }: Sale): string | undefined {
  const number = t("store.somebodyHasToLookAtThe", { id });
  if (status === "expired") {
    return t("store.youAlreadyHadWhatThisGives");
  }
  if (revoked) {
    return undefined;
  }
  if (status === "canceled") {
    return t("store.youAlreadyHadAnotherSubscriptionThat", { number });
  }
  return !recurring && status === "paid"
    ? t("store.youAlreadyHadThisWhenYou", { number })
    : undefined;
}

/** The state of a sale in sentences. */
export function saleText(sale: Sale): string {
  const { status, seller, gives, revoked } = sale;
  const twice = sale.duplicate ? duplicateText(sale) : undefined;
  if (twice) {
    return twice;
  }
  const end = sale.paid_until ? moment(sale.paid_until) : "";
  const now = gives.some(({ state }) => state === "now");
  switch (status) {
    case "open":
      return t("store.weHaveNotHeardOfA", { seller });
    case "pending":
      return t("store.hasNotConfirmedYourPaymentYet", { seller });
    case "underpaid":
    case "mismatch":
      return t("store.aPaymentArrivedThatDoesNot", { id: sale.id });
    case "failed":
      return t("store.thePaymentWasRefusedNothingWas");
    case "expired":
      return t("store.nobodyPaidInTimeNothingWas");
    case "active":
      if (revoked) {
        return t("store.theSubscriptionGoesOnAndCharges", { taken: TAKEN_BACK, seller, end });
      }
      return now
        ? t("store.itRenewsOnFor", { end, price: formatPrice(sale.price) })
        : t("store.itShouldHaveRenewedOnHas", { end, seller });
    case "past_due":
      if (revoked) {
        return t("store.mayStillChargeAgainUntilYou", { taken: TAKEN_BACK, seller });
      }
      return now
        ? t("store.theLastPaymentDidNotWork", { gives: moment(lastDay(gives) ?? ""), seller })
        : t("store.theLastPaymentDidNotWork2", { seller });
    case "canceled":
      if (revoked) {
        return t("store.theSubscriptionIsCancelledAndNothing", { taken: TAKEN_BACK });
      }
      return now
        ? t("store.cancelledYouKeepWhatItGives", { end })
        : t("store.cancelledAndOverSinceNothingMore", { end });
    case "refunded":
      return t("store.thePaymentWasRefundedSoWhat");
    case "disputed":
      return t("store.thePaymentIsDisputedSoWhat");
    case "paid":
      if (!end) {
        return t("store.paidOnceItDoesNotEnd");
      }
      if (now) {
        return t("store.paidOnceYouHaveItUntil", { end });
      }
      return gives.some(({ state }) => state === "later")
        ? t("store.paidOnceItBeginsOnAfter", { from: moment(gives[0]?.from ?? ""), end })
        : t("store.paidOnceAndOverSince", { end });
  }
}

/** What happens if the player cancels now. The rules are those of the server. */
export function cancelText({ status, seller, gives, paid_until }: Sale): string {
  const stop = t("store.willNotChargeYouAgain", { seller });
  const now = gives.some(({ state }) => state === "now");
  if (status === "active" && now && paid_until) {
    return t("store.youKeepWhatItGivesUntil", { until: moment(paid_until), stop });
  }
  if (status === "past_due" && now) {
    return t("store.theLastPaymentDidNotWork3", {
      until: moment(paid_until ?? ""),
      days: GRACE_DAYS,
      stop,
    });
  }
  if (status === "pending") {
    return t("store.ifThePaymentThatIsOn", { seller });
  }
  return t("store.itGivesYouNothingNow", { stop });
}

export const CANCELLED = t("store.theSubscriptionIsCancelled");
export const cannotCancelText = (seller: string) =>
  t("store.paymentsAreSwitchedOffInThe", { seller });

/** Why buying or cancelling did not work, by the code of the server. */
export const buyRefusals: Record<string, string> = {
  already_owned: t("store.youHaveThisAlreadyNothingWas"),
  payment_pending: t("store.aPaymentOfYoursForThis2"),
  already_covered: t("store.youAlreadyHaveAllThatThis3"),
  payments_off: CLOSED,
  not_for_sale: t("store.thisIsNoLongerForSale"),
  unavailable: t("store.thePaymentCompanyDoesNotAnswer"),
};
export const cancelRefusals = (seller: string): Record<string, string> => ({
  payments_off: cannotCancelText(seller),
  not_found: t("store.thereIsNoSuchSubscriptionIn"),
  unavailable: t("store.didNotConfirmItSoThe", { seller }),
});

export const UNKNOWN_SALE = t("store.yourAccountHasNoPurchaseThat");
