/** Types of the answers of the store, see "The store" in docs/design/architecture.md. The server decides all of it. */

/** The page of the store. The server sends the player back to it from the payment page. */
export const STORE = "/store";
export const STORE_API = "/api/billing/store";
export const CHECKOUTS = "/api/billing/checkouts";
export const cancelApi = (sale: string) => `${CHECKOUTS}/${sale}/cancel`;

/** A whole number of the smallest unit of a currency, such as cents. */
export interface Money {
  minor: number;
  currency: string;
  /** How many decimal places the amount has. The browser has other ideas about some currencies. */
  places: number;
}

export interface Item {
  /** "nation_pick", "infinite_match", "mcp_access" or "cosmetic". */
  key: string;
  /** Which cosmetic. Empty for everything else. */
  item: string;
}

export interface Right extends Item {
  from: string;
  /** Null if it does not end. */
  until: string | null;
  state: "now" | "later" | "over";
}

export interface Offer {
  key: string;
  title: string;
  price: Money;
  recurring: boolean;
  /** Both 0 if it lasts for ever. */
  period: { months: number; days: number };
  gives: Item[];
  sellers: { key: string; title: string }[];
  /** Why the player cannot buy it now. */
  obstacle: "" | "owned" | "pending" | "covered";
  covered_until: string | null;
}

export type SaleStatus =
  // Not paid.
  | "open"
  | "pending"
  | "underpaid"
  | "mismatch"
  | "failed"
  | "expired"
  // A subscription.
  | "active"
  | "past_due"
  | "canceled"
  // A single payment.
  | "paid"
  | "refunded"
  | "disputed";

export interface Sale {
  id: string;
  title: string;
  seller: string;
  price: Money;
  recurring: boolean;
  created_at: string;
  status: SaleStatus;
  /** The end of what was paid for. Null if there is none, or nothing was paid. */
  paid_until: string | null;
  /** All it gave was taken back. */
  revoked: boolean;
  /** Another sale gives all of it already, so the server did not take the payment, or stopped the subscription. */
  duplicate: boolean;
  gives: Right[];
  /** The provider may charge again. */
  renews: boolean;
  can_cancel: boolean;
}

export interface Store {
  /** False while payments are switched off. */
  open: boolean;
  products: Offer[];
  has: Right[];
  sales: Sale[];
}

/** Whether a sale is only an attempt from which nothing came. The page tells of it right after the attempt, and never again. */
export const isOnlyTried = ({ status }: Sale) =>
  status === "open" || status === "failed" || status === "expired";
