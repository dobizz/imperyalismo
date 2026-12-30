import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { navigate } from "../../app/usePath";
import { ApiError, request } from "../../net/api";
import { leave } from "../../net/leave";
import { moment } from "../admin/moderation";
import { OwnPurchases } from "./OwnPurchases";
import { StoreScreen } from "./StoreScreen";
import type { Sale, Store } from "./store";
import { GRACE_UNTIL, offer, PAID_UNTIL, right, SALE, sale, store } from "./testStore";

vi.mock("../../net/leave", () => ({ leave: vi.fn() }));
vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

/** What the server answers: for the store, and for buying or cancelling. */
let shown: Store | Error;
let changed: unknown;

beforeEach(() => {
  vi.useFakeTimers();
  shown = store();
  vi.mocked(request).mockImplementation(async (method) => {
    const answer = method === "GET" ? shown : changed;
    if (answer instanceof Error) {
      throw answer;
    }
    return answer;
  });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.useRealTimers();
  window.history.replaceState(null, "", "/");
});

const settle = (time = 0) => act(() => vi.advanceTimersByTimeAsync(time));
async function open(address = "/store") {
  window.history.replaceState(null, "", address);
  render(<StoreScreen />);
  await settle();
}
const button = (name: string | RegExp) => screen.queryByRole<HTMLButtonElement>("button", { name });
const press = async (name: string | RegExp) => {
  const found = button(name);
  if (!found) {
    throw new Error(`no button ${name}`);
  }
  fireEvent.click(found);
  await settle();
};
const part = (name: string) => screen.getByRole("region", { name });
const alerts = () =>
  screen
    .queryAllByRole("alert")
    .map((alert) => alert.textContent)
    .join("");
const asked = () => vi.mocked(request).mock.calls.filter(([method]) => method === "GET").length;
const SUBSCRIBE = /^Subscribe with Test Cashier for USD\s5\.99 every month$/;

test("a free player sees that the game is free, what premium adds and what it costs", async () => {
  window.history.replaceState(null, "", "/store");
  render(<StoreScreen />);
  expect(screen.getByRole("status").textContent).toMatch("Loading");
  await settle();
  expect(document.activeElement?.textContent).toBe("Store");
  expect(screen.getByText(/Money never buys resources/)).toBeTruthy();
  expect(part("Your account").textContent).toMatch("You have a free account");
  const table = within(part("Free and premium"));
  expect(table.getAllByRole("columnheader").map((head) => head.textContent)).toEqual([
    "Free",
    "Premium",
  ]);
  expect(table.getByRole("row", { name: /Active matches at once/ }).textContent).toMatch("26");
  const card = part("For sale").textContent;
  expect(card).toMatch(/USD\s5\.99 every month, any tax included/);
  expect(card).toMatch("renews by itself at this price until you cancel");
  expect(card).toMatch("Host matches without an end");
  expect(part("Before you pay").textContent).toMatch("The price is all that you pay");
  expect(screen.queryByRole("region", { name: "Your purchases and subscriptions" })).toBeNull();
  // Nothing is chosen for the player.
  expect(screen.queryAllByRole("checkbox")).toEqual([]);
});

test("buying names only the product, and goes to the page that the server names", async () => {
  await open();
  changed = { url: "https://cashier.example/pay/1" };
  await press(SUBSCRIBE);
  expect(request).toHaveBeenLastCalledWith("POST", "/api/billing/checkouts", {
    product: "premium_monthly",
    provider: "cashier",
  });
  expect(leave).toHaveBeenCalledExactlyOnceWith("https://cashier.example/pay/1");
});

test("a second click while the first is under way does nothing", async () => {
  await open();
  const first = Promise.withResolvers<{ url: string }>();
  vi.mocked(request).mockReturnValue(first.promise);
  await press(SUBSCRIBE);
  expect(button(SUBSCRIBE)?.disabled).toBe(true);
  await press(SUBSCRIBE);
  expect(vi.mocked(request).mock.calls.filter(([method]) => method === "POST")).toHaveLength(1);
  await act(async () => first.resolve({ url: "/x" }));
});

test.each([
  [new ApiError("already_owned"), "You have this already"],
  [new ApiError("payment_pending"), "already on its way"],
  [new ApiError("already_covered"), "already have all"],
  [new ApiError("payments_off"), "payments are switched off"],
  [new ApiError("not_for_sale"), "no longer for sale"],
  [new ApiError("unavailable"), "Nothing was charged"],
  [new ApiError("not_signed_in"), "no longer signed in"],
  [new TypeError("offline"), "did not work"],
])("explains why buying did not work: %s", async (error, text) => {
  await open();
  changed = error;
  await press(SUBSCRIBE);
  expect(alerts()).toMatch(text);
  expect(leave).not.toHaveBeenCalled();
  expect(button(SUBSCRIBE)?.disabled).toBe(false);
});

test("payments that are off are said clearly, and what was bought stays", async () => {
  shown = store({ open: false, products: [], sales: [sale({ can_cancel: false })] });
  await open();
  expect(screen.getByText(/payments are switched off\. You can play/)).toBeTruthy();
  expect(part("Your purchases and subscriptions").textContent).toMatch(
    "You can cancel it in your account at Test Cashier",
  );
  expect(button(/Subscribe|Buy|Cancel/)).toBeNull();
});

test("says when the shop has nothing", async () => {
  shown = store({ products: [] });
  await open();
  expect(screen.getByText("Nothing is for sale at the moment.")).toBeTruthy();
});

test("a server that cannot be reached is said, and asked again", async () => {
  shown = new TypeError("offline");
  await open();
  expect(alerts()).toMatch("cannot be reached");
  // What does not depend on the server is there.
  expect(screen.getByText(/the free game is complete/)).toBeTruthy();
  shown = store();
  await settle(60_000);
  expect(alerts()).toBe("");
  expect(button(SUBSCRIBE)).toBeTruthy();
});

test("a refusal is explained", async () => {
  shown = new ApiError("not_signed_in");
  await open();
  expect(alerts()).toMatch("no longer signed in");
});

test("a premium player sees the renewal, cancels, and reads what stays until when", async () => {
  shown = store({
    products: [offer({ obstacle: "owned" })],
    has: [right(), right({ key: "infinite_match", until: null })],
    sales: [sale()],
  });
  await open();
  expect(part("Your account").textContent).toMatch(`until ${moment(PAID_UNTIL)}`);
  const own = part("Your purchases and subscriptions");
  expect(own.textContent).toMatch(`It renews on ${moment(PAID_UNTIL)}`);
  expect(button(SUBSCRIBE)).toBeNull();

  await press("Cancel the subscription");
  const question = screen.getByRole("group", { name: "Cancel this subscription?" });
  expect(document.activeElement).toBe(question);
  expect(question.textContent).toMatch(`You keep what it gives until ${moment(PAID_UNTIL)}`);
  await press("No, keep it");
  expect(screen.queryByRole("group")).toBeNull();
  expect(vi.mocked(request).mock.calls.every(([method]) => method === "GET")).toBe(true);

  await press("Cancel the subscription");
  changed = new ApiError("unavailable");
  await press("Yes, cancel it");
  expect(alerts()).toMatch("the subscription may still go on");
  changed = store({
    sales: [sale({ status: "canceled", renews: false, can_cancel: false })],
  });
  await press("Yes, cancel it");
  expect(request).toHaveBeenLastCalledWith("POST", `/api/billing/checkouts/${SALE}/cancel`, {});
  expect(document.activeElement?.textContent).toBe("The subscription is cancelled.");
  expect(own.textContent).toMatch(`Cancelled. You keep what it gives until ${moment(PAID_UNTIL)}`);
  expect(button(/ancel/)).toBeNull();
});

test.each<[string, Partial<Sale>, string, boolean]>([
  [
    "in grace",
    {
      status: "past_due",
      gives: [right({ until: GRACE_UNTIL }), right({ key: "mcp_access", state: "over" })],
    },
    `You keep what is listed here until ${moment(GRACE_UNTIL)}`,
    true,
  ],
  [
    "cancelled but paid for",
    { status: "canceled", renews: false, can_cancel: false },
    "You keep what it gives until",
    false,
  ],
  [
    "refunded",
    { status: "canceled", revoked: true, gives: [], renews: false, can_cancel: false },
    "what it gave was taken back",
    false,
  ],
  [
    "bought twice in advance",
    {
      status: "paid",
      recurring: false,
      renews: false,
      can_cancel: false,
      gives: [right({ state: "later" })],
    },
    "from ",
    false,
  ],
])("shows a sale that is %s", async (_, changes, text, canCancel) => {
  shown = store({ sales: [sale(changes)] });
  await open();
  expect(part("Your purchases and subscriptions").textContent).toMatch(text);
  expect(button("Cancel the subscription") !== null).toBe(canCancel);
});

test("the way back from the payment page shows what the server knows, and waits for news", async () => {
  // The address claims a success, which counts for nothing.
  shown = store({ sales: [sale({ status: "open", gives: [], renews: false, can_cancel: false })] });
  await open(`/store?checkout=${SALE}&result=returned&status=paid`);
  const news = part("Your order: Premium, monthly");
  expect(news.textContent).toMatch("We have not heard of a payment");
  expect(part("Your account").textContent).toMatch("free account");
  // An attempt is no purchase.
  expect(screen.queryByRole("region", { name: "Your purchases and subscriptions" })).toBeNull();

  shown = store({ has: [right()], sales: [sale()] });
  await settle(5000);
  expect(news.textContent).toMatch("It renews on");
  // The payment is there, so there is no hurry any more.
  await settle(0);
  const after = asked();
  await settle(30_000);
  expect(asked()).toBe(after);

  // The link to the store in the navigation has the same path without the order.
  act(() => navigate("/store"));
  expect(screen.queryByRole("region", { name: /Your order/ })).toBeNull();
});

test("an address with somebody else's order shows nothing", async () => {
  await open("/store?checkout=1&result=returned");
  expect(part("Unknown order").textContent).toMatch("Only what is listed here counts");
  expect(part("Your account").textContent).toMatch("free account");
});

test("a player whom a sanction bars can still cancel", async () => {
  shown = store();
  const { unmount } = render(<OwnPurchases />);
  await settle();
  expect(document.body.textContent).toBe("");
  unmount();
  shown = new TypeError("offline");
  render(<OwnPurchases />);
  await settle();
  expect(alerts()).toMatch("could not be loaded");
  shown = store({ sales: [sale()] });
  await settle(60_000);
  await press("Cancel the subscription");
  changed = store({ sales: [sale({ status: "canceled", renews: false, can_cancel: false })] });
  await press("Yes, cancel it");
  expect(screen.getByText("The subscription is cancelled.")).toBeTruthy();
});
