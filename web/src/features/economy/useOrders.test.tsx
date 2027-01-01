/** What bounds the time for which an order counts as pending, with the real store behind the hook. */
import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { CommandResultCode } from "../../net/gen/imperyalismo/v1/server_pb";
import { MatchStore } from "../../net/matchStore";
import { delta, FakeSocket, snapshot } from "../../net/testSocket";
import { type Orders, untilShown, useOrders } from "./useOrders";

let store: MatchStore;
let orders: { current: Orders };
let close: () => void;

const pass = (time = 0) => act(() => vi.advanceTimersByTimeAsync(time));
const socket = () => FakeSocket.all.at(-1) as FakeSocket;
const say = (message: Parameters<FakeSocket["receive"]>[0]) =>
  act(async () => socket().receive(message));
const answer = (nth: number, tick: number, code = CommandResultCode.ACCEPTED) =>
  say({
    case: "commandResult",
    value: { clientCommandId: socket().commandIds[nth] as string, code, tick },
  });
const building = (good: string) =>
  ({ case: "queueBuilding", value: { province: "vienna", building: "crop_farm", good } }) as const;
const order = (good: string) => act(async () => void orders.current.send(building(good)));
/** The goods of the farms that are on their way. */
const waiting = () => orders.current.pending("queueBuilding").map(({ good }) => good);

function open() {
  const hook = renderHook(() => useOrders(store));
  orders = hook.result;
  close = hook.unmount;
}

beforeEach(async () => {
  vi.useFakeTimers({ now: 1_000_000 });
  FakeSocket.all = [];
  vi.stubGlobal("WebSocket", FakeSocket);
  vi.stubGlobal("fetch", async () => Response.json({ ticket: "T" }, { status: 201 }));
  store = new MatchStore("m1");
  store.open();
  await pass();
  socket().open();
  await say(snapshot(1, 10));
  open();
});
afterEach(() => {
  cleanup();
  store.close();
  expect(vi.getTimerCount()).toBe(0);
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("an accepted order is pending until the view has reached its tick", async () => {
  await order("tea");
  await answer(0, 12);
  expect(waiting()).toEqual(["tea"]);
  await say(delta(2, 11)); // It was on its way already.
  expect(waiting()).toEqual(["tea"]);
  await say(delta(3, 12));
  expect(waiting()).toEqual([]);
});

test("a view that skips the tick of the order ends the waiting too", async () => {
  await order("tea");
  await answer(0, 12);
  await say(delta(2, 19));
  expect(waiting()).toEqual([]);
});

test("nothing waits for a view after a refusal", async () => {
  await order("tea");
  await answer(0, 12, CommandResultCode.NOT_ABLE);
  expect(waiting()).toEqual([]);
  expect(orders.current.problem).not.toBe("");
});

test("nothing waits if the view came before the answer", async () => {
  await order("tea");
  await say(delta(2, 12));
  expect(waiting()).toEqual(["tea"]);
  await answer(0, 12);
  expect(waiting()).toEqual([]);
});

test("each of two orders waits for a view of its own", async () => {
  await order("tea");
  await order("silk");
  await answer(0, 11);
  expect(waiting()).toEqual(["tea", "silk"]);
  await answer(1, 13);
  await say(delta(2, 11));
  expect(waiting()).toEqual(["silk"]);
  await say(delta(3, 13));
  expect(waiting()).toEqual([]);
});

test("the second of two orders can be answered first", async () => {
  await order("tea");
  await order("silk");
  await answer(1, 11);
  await say(delta(2, 11));
  expect(waiting()).toEqual(["tea"]);
});

test("an answer without a tick waits for the next view", async () => {
  await order("tea");
  await answer(0, 0);
  expect(waiting()).toEqual(["tea"]);
  await say(delta(2, 11));
  expect(waiting()).toEqual([]);
});

test("the first view of a new connection ends the waiting, whatever its tick is", async () => {
  await order("tea");
  await answer(0, 500);
  await act(async () => socket().drop(1001));
  expect(waiting()).toEqual(["tea"]); // The view is the old one still, and marked as such.
  expect(store.getState().stale).toBe(true);
  await pass(1_000);
  socket().open();
  await say(snapshot(1, 13));
  expect(waiting()).toEqual([]);
});

test("an order without an answer goes again after a new connection, and waits for its view", async () => {
  await order("tea");
  await act(async () => socket().drop(1001));
  await pass(1_000);
  socket().open();
  await say(snapshot(1, 13));
  expect(waiting()).toEqual(["tea"]);
  await answer(0, 0); // It had run already.
  await say(delta(2, 14));
  expect(waiting()).toEqual([]);
});

test("nothing waits once the connection has ended for good", async () => {
  await order("tea");
  await answer(0, 12);
  await act(async () => socket().drop(4005));
  expect(waiting()).toEqual([]);
});

test("nothing waits once the store is closed", async () => {
  await order("tea");
  await answer(0, 12);
  await act(async () => store.close());
  expect(waiting()).toEqual([]);
});

test("a panel that closes and opens again still shows what waits", async () => {
  await order("tea");
  close();
  await answer(0, 12);
  open();
  expect(waiting()).toEqual(["tea"]);
  close();
  await say(delta(2, 12));
  open();
  expect(waiting()).toEqual([]);
});

test("one can wait for the view with an order, and at once for one that is not pending", async () => {
  const shown = vi.fn();
  const tea = building("tea");
  await act(async () => void store.send(tea));
  untilShown(store, tea).then(shown);
  await answer(0, 12);
  expect(shown).not.toHaveBeenCalled();
  await say(delta(2, 12));
  expect(shown).toHaveBeenCalledOnce();
  await untilShown(store, tea);
});
