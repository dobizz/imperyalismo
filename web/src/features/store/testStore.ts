import type { Money, Offer, Right, Sale, Store } from "./store";

export const SALE = "01890a5d-ac96-774b-bcce-b302099a8057";
export const PAID_UNTIL = "2027-02-01T12:00:00Z";
export const GRACE_UNTIL = "2027-02-08T12:00:00Z";
export const PRICE: Money = { minor: 599, currency: "USD", places: 2 };

export const right = (changes: Partial<Right> = {}): Right => ({
  key: "nation_pick",
  item: "",
  from: "2027-01-01T12:00:00Z",
  until: PAID_UNTIL,
  state: "now",
  ...changes,
});

/** A subscription that is paid and renews, for tests. */
export const sale = (changes: Partial<Sale> = {}): Sale => ({
  id: SALE,
  title: "Premium, monthly",
  seller: "Test Cashier",
  price: PRICE,
  recurring: true,
  created_at: "2027-01-01T12:00:00Z",
  status: "active",
  paid_until: PAID_UNTIL,
  revoked: false,
  duplicate: false,
  gives: [right(), right({ key: "infinite_match" })],
  renews: true,
  can_cancel: true,
  ...changes,
});

export const offer = (changes: Partial<Offer> = {}): Offer => ({
  key: "premium_monthly",
  title: "Premium, monthly",
  price: PRICE,
  recurring: true,
  period: { months: 1, days: 0 },
  gives: [
    { key: "nation_pick", item: "" },
    { key: "infinite_match", item: "" },
  ],
  sellers: [{ key: "cashier", title: "Test Cashier" }],
  obstacle: "",
  covered_until: null,
  ...changes,
});

export const store = (changes: Partial<Store> = {}): Store => ({
  open: true,
  products: [offer()],
  has: [],
  sales: [],
  ...changes,
});
