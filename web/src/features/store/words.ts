/**
 * All texts of the store. They follow docs/design/monetization.md and promise nothing more than it does. Names, prices,
 * currencies and periods of products are not here, because they come from the server.
 */
import { moment } from "../admin/moderation";
import type { Item, Money, Offer, Right, Sale } from "./store";

export const STORE_TITLE = "Store";

export const PROMISE =
  "The game is free, and the free game is complete. Money never buys resources, units, speed, vision, extra commands or score. In a match, all it can change is which nation you have.";

export const CLOSED =
  "Nothing is sold at the moment, because payments are switched off. You can play the whole game for free.";

/** The same numbers as in the server, whose tests read them here. */
export const FREE_MATCHES = 2;
export const PREMIUM_MATCHES = 6;
export const FREE_HISTORY_DAYS = 30;
export const GRACE_DAYS = 7;

/** What an account gives: the subject, then free, then premium. */
export const COMPARISON = [
  ["Matches of 7, 14 and 30 days", "Yes", "Yes"],
  ["The full map, all nations and all rules", "Yes", "Yes"],
  [
    "Your nation",
    "Drawn at random",
    "You may reserve one before the start, first come, first served",
  ],
  ["Matches without an end", "Join", "Join and host"],
  ["Active matches at once", String(FREE_MATCHES), String(PREMIUM_MATCHES)],
  [
    "Results of finished matches",
    `For ${FREE_HISTORY_DAYS} days after the end`,
    "As long as the game keeps them",
  ],
] as const;

const GIVES: Readonly<Record<string, string>> = {
  nation_pick: "Reserve your nation before a match starts, first come, first served",
  infinite_match: "Host matches without an end",
  mcp_access: "Connect an AI agent",
};

export const giftText = ({ key, item }: Item): string =>
  key === "cosmetic" ? `Cosmetic: ${item}` : (GIVES[key] ?? key);

/** All that some things give together. The server counts an account as premium with either of the first two. */
export function gifts(items: readonly Item[]): string[] {
  const premium = items.some(({ key }) => key === "nation_pick" || key === "infinite_match");
  return [
    ...items.map(giftText),
    ...(premium
      ? [`Up to ${PREMIUM_MATCHES} active matches at once, and the results of older matches`]
      : []),
  ];
}

/** An amount exactly as the server sent it. The currency is a code, because many countries have a dollar. */
export function formatPrice({ minor, currency, places }: Money): string {
  // Text and not a number, so that nothing is ever rounded.
  const digits = String(minor).padStart(places + 1, "0");
  const point = digits.length - places;
  const amount = places ? `${digits.slice(0, point)}.${digits.slice(point)}` : digits;
  return new Intl.NumberFormat("en", {
    style: "currency",
    currency,
    currencyDisplay: "code",
    minimumFractionDigits: places,
    maximumFractionDigits: places,
  }).format(amount as `${number}`);
}

const count = (n: number, unit: string) => `${n} ${unit}${n === 1 ? "" : "s"}`;

function lengthOf({ months, days }: Offer["period"]): string {
  const parts = [
    months > 0 && (months % 12 === 0 ? count(months / 12, "year") : count(months, "month")),
    days > 0 && count(days, "day"),
  ];
  return parts.filter(Boolean).join(" and ");
}

/** "USD 5.99 every month" */
export function priceText({ price, recurring, period }: Offer): string {
  const length = lengthOf(period);
  if (recurring) {
    return `${formatPrice(price)} every ${length.replace(/^1 (?!.* and )/, "")}`;
  }
  return `${formatPrice(price)} once${length && ` for ${length}`}`;
}

/** When a product is charged, and what ends it. */
export function termsText({ recurring, period }: Offer): string {
  if (recurring) {
    return "It renews by itself at this price until you cancel, which you can do on this page at any time.";
  }
  return lengthOf(period)
    ? "One payment. It never renews. If you buy it again before the end, the time is added."
    : "One payment. It does not end.";
}

export const buyText = (offer: Offer, seller: string) =>
  `${offer.recurring ? "Subscribe" : "Buy"} with ${seller} for ${priceText(offer)}`;

export function obstacleText({ obstacle, covered_until: until, recurring }: Offer): string {
  switch (obstacle) {
    case "owned":
      return recurring
        ? "You have this subscription. It is listed above."
        : "You have this already.";
    case "pending":
      return "A payment of yours for this is on its way.";
    case "covered":
      return until
        ? `You already have all that this gives until ${moment(until)}. It is not sold to you before then, so that you do not pay twice.`
        : "You already have all that this gives.";
    default:
      return "";
  }
}

/** What a buyer should know. The rules for refunds are still missing in the design, see "Before charging anyone" there. */
export const BEFORE_PAYING = [
  "The price is all that you pay, any tax included. Nothing is added to it. The payment company shows the amount again before you agree.",
  "You pay on the page of the payment company. The game never sees your card or account number.",
  "When you cancel a subscription, you keep what you have paid for until that time is over, and nothing more is charged.",
  `If a renewal cannot be paid, premium goes on for ${GRACE_DAYS} days, so that you can put it right. If you cancel in these days, it ends at once, because nothing is paid for.`,
  "If a payment is refunded or disputed, what it gave is taken back at once.",
  "If premium ends, you stay in all your matches.",
];

const TAKEN_BACK = "The payment was refunded or is disputed, so what it gave was taken back.";

/** The last moment of what a sale gives now, or undefined if it gives nothing now or never ends. */
const lastDay = (gives: Right[]) =>
  gives
    .filter(({ state, until }) => state === "now" && until)
    .map(({ until }) => until as string)
    .sort()
    .at(-1);

/** What the server did about something that the player already had. Undefined if the usual text says it all. */
function duplicateText({ status, recurring, revoked, id }: Sale): string | undefined {
  const paid = `Somebody has to look at the payment. Its number is ${id}.`;
  if (status === "expired") {
    return "You already had what this gives, so nothing more is charged for it.";
  }
  if (revoked) {
    return undefined;
  }
  if (status === "canceled") {
    return `You already had another subscription that gives this, so this one was cancelled and does not renew. ${paid}`;
  }
  return !recurring && status === "paid"
    ? `You already had this when you paid for it. ${paid}`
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
      return `We have not heard of a payment. If you have just paid, the news from ${seller} can take a few minutes, and this page shows it by itself. If you did not pay, nothing was bought and nothing is charged.`;
    case "pending":
      return `${seller} has not confirmed your payment yet. That can take minutes, and days for some ways to pay. You get what you bought as soon as it does.`;
    case "underpaid":
    case "mismatch":
      return `A payment arrived that does not fit what was sold, so nothing was unlocked. Somebody has to look at it. Its number is ${sale.id}.`;
    case "failed":
      return "The payment was refused. Nothing was bought.";
    case "expired":
      return "Nobody paid in time. Nothing was bought.";
    case "active":
      if (revoked) {
        return `${TAKEN_BACK} The subscription goes on, and ${seller} charges again on ${end} unless you cancel it.`;
      }
      return now
        ? `It renews on ${end}, for ${formatPrice(sale.price)}.`
        : `It should have renewed on ${end}. ${seller} has not told us yet that it was paid, and until then you do not have what it gives.`;
    case "past_due":
      if (revoked) {
        return `${TAKEN_BACK} ${seller} may still charge again until you cancel it.`;
      }
      return now
        ? `The last payment did not work. You keep what is listed here until ${moment(lastDay(gives) ?? "")}. Put the payment right at ${seller} before then to keep it for longer.`
        : `The last payment did not work, and the time to put it right is over. ${seller} may still charge again until you cancel it.`;
    case "canceled":
      if (revoked) {
        return `${TAKEN_BACK} The subscription is cancelled, and nothing more is charged.`;
      }
      return now
        ? `Cancelled. You keep what it gives until ${end}, and nothing more is charged.`
        : `Cancelled, and over since ${end}. Nothing more is charged.`;
    case "refunded":
      return "The payment was refunded, so what it gave was taken back.";
    case "disputed":
      return "The payment is disputed, so what it gave was taken back until that is decided.";
    case "paid":
      if (!end) {
        return "Paid once. It does not end.";
      }
      if (now) {
        return `Paid once. You have it until ${end}, and it does not renew.`;
      }
      return gives.some(({ state }) => state === "later")
        ? `Paid once. It begins on ${moment(gives[0]?.from ?? "")}, after what you have now, and lasts until ${end}.`
        : `Paid once, and over since ${end}.`;
  }
}

/** What happens if the player cancels now. The rules are those of the server. */
export function cancelText({ status, seller, gives, paid_until }: Sale): string {
  const stop = `${seller} will not charge you again.`;
  const now = gives.some(({ state }) => state === "now");
  if (status === "active" && now && paid_until) {
    return `You keep what it gives until ${moment(paid_until)}, because you have paid for it. Then it ends. ${stop}`;
  }
  if (status === "past_due" && now) {
    return `The last payment did not work, so nothing is paid for beyond ${moment(paid_until ?? "")}. After that time, cancelling ends at once what this gives, without the rest of the ${GRACE_DAYS} days. ${stop}`;
  }
  if (status === "pending") {
    return `If the payment that is on its way still arrives, you get what it pays for. After that, ${stop}`;
  }
  return `It gives you nothing now. ${stop}`;
}

export const CANCELLED = "The subscription is cancelled.";
export const cannotCancelText = (seller: string) =>
  `Payments are switched off in the game, so this cannot be cancelled here now. You can cancel it in your account at ${seller}.`;

/** Why buying or cancelling did not work, by the code of the server. */
export const buyRefusals: Record<string, string> = {
  already_owned: "You have this already. Nothing was charged.",
  payment_pending: "A payment of yours for this is already on its way. Nothing more was charged.",
  already_covered: "You already have all that this gives. Nothing was charged.",
  payments_off: CLOSED,
  not_for_sale: "This is no longer for sale. Reload the page.",
  unavailable: "The payment company does not answer. Nothing was charged. Please try again later.",
};
export const cancelRefusals = (seller: string): Record<string, string> => ({
  payments_off: cannotCancelText(seller),
  not_found: "There is no such subscription in your account. Reload the page.",
  unavailable: `${seller} did not confirm it, so the subscription may still go on. Please try again. You can also cancel it in your account at ${seller}.`,
});

export const UNKNOWN_SALE =
  "Your account has no purchase that belongs to this address. Only what is listed here counts.";
