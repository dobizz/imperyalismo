import { afterEach, beforeEach, expect, test, vi } from "vitest";
import {
  CommandResultCode,
  EliminationRoute,
  NoticeCode,
  PreviewResultCode,
} from "./gen/imperyalismo/v1/server_pb";
import { type CommandOutcome, type Intention, MatchStore } from "./matchStore";
import { delta, FakeSocket, snapshot } from "./testSocket";

const tickets = vi.fn<(path: string, init: RequestInit) => Promise<Response>>();
let issued = 0;
let random = 0;

const ticket = async () => Response.json({ ticket: `T${++issued}` }, { status: 201 });
const refusal =
  (status: number, error: string, headers: Record<string, string> = {}) =>
  async () =>
    Response.json({ error }, { status, headers });

const train: Intention = { case: "trainWorkers", value: { province: "a", artisans: 1 } };

beforeEach(() => {
  vi.useFakeTimers({ now: 1_000_000 });
  issued = 0;
  random = 0;
  FakeSocket.all = [];
  tickets.mockReset().mockImplementation(ticket);
  vi.stubGlobal("fetch", tickets);
  vi.stubGlobal("WebSocket", FakeSocket);
  vi.spyOn(Math, "random").mockImplementation(() => random);
});

const stores: MatchStore[] = [];

afterEach(() => {
  for (const store of stores.splice(0)) {
    store.close();
  }
  expect(vi.getTimerCount()).toBe(0);
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

/** Lets the answers that are on their way arrive. */
const settle = () => vi.advanceTimersByTimeAsync(0);
const pass = (time: number) => vi.advanceTimersByTimeAsync(time);
const last = () => FakeSocket.all.at(-1) as FakeSocket;

function make() {
  const store = new MatchStore("m1");
  stores.push(store);
  return store;
}

async function opened() {
  const store = make();
  store.open();
  await settle();
  return store;
}

/** Opens the newest socket and shows it a first view. */
function welcome(socket = last(), sequence = 1, tick = 10) {
  socket.open();
  socket.receive({ case: "welcome", value: { protocolVersion: 1, tick } });
  socket.receive(snapshot(sequence, tick));
}

async function live() {
  const store = await opened();
  welcome();
  return store;
}

const phase = (store: MatchStore) => store.getState().connection.phase;
const reason = (store: MatchStore) => {
  const { connection } = store.getState();
  return connection.phase === "ended" ? connection.reason : connection.phase;
};

/** How long it takes until the next request for a ticket, to a step of 10 ms. */
async function waited(): Promise<number> {
  const before = tickets.mock.calls.length;
  let time = 0;
  while (tickets.mock.calls.length === before) {
    await pass(10);
    time += 10;
    if (time > 100_000) throw new Error("no new attempt");
  }
  return time;
}

function track(promise: Promise<CommandOutcome>) {
  const result: { outcome?: CommandOutcome } = {};
  promise.then((outcome) => {
    result.outcome = outcome;
  });
  return result;
}

const answer = (id: string | undefined, code = CommandResultCode.ACCEPTED, tick = 12) =>
  last().receive({ case: "commandResult", value: { clientCommandId: id ?? "", code, tick } });

test("gets a ticket, opens the socket with it, says hello and shows the first view", async () => {
  const store = make();
  const seen: string[] = [];
  store.subscribe(() => seen.push(phase(store)));
  store.open();
  store.open();
  expect(phase(store)).toBe("connecting");
  await settle();
  expect(tickets).toHaveBeenCalledTimes(1);
  expect(tickets.mock.calls[0]?.[0]).toBe("/api/matches/m1/ticket");
  expect(tickets.mock.calls[0]?.[1].method).toBe("POST");
  const socket = last();
  expect(socket.url).toBe(`ws://${window.location.host}/ws/matches/m1`);
  expect(socket.url).not.toContain("T1");
  expect(socket.protocols).toEqual(["imperyalismo.v1", "ticket.T1"]);
  expect(socket.binaryType).toBe("arraybuffer");
  socket.open();
  expect(socket.sent).toEqual([
    expect.objectContaining({
      case: "hello",
      value: expect.objectContaining({ protocolVersion: 1 }),
    }),
  ]);
  socket.receive({ case: "welcome", value: { protocolVersion: 1, tick: 9 } });
  expect(phase(store)).toBe("connecting");
  expect(store.getState().view).toBeNull();
  socket.receive(snapshot());
  expect(phase(store)).toBe("live");
  expect(store.getState()).toMatchObject({ stale: false, view: { tick: 10, nation: "ming" } });
  expect(seen).toEqual(["connecting", "live"]);
});

test("uses wss on a page with HTTPS", async () => {
  vi.stubGlobal("window", {
    location: { protocol: "https:", host: "game.example" },
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  });
  const store = await opened();
  expect(last().url).toBe("wss://game.example/ws/matches/m1");
  store.close();
});

test("applies deltas and keeps what did not change", async () => {
  const store = await live();
  const first = store.getState();
  last().receive(delta(2, 11, { removedUnits: [7n] }));
  const second = store.getState();
  expect(second.view?.units.size).toBe(0);
  expect(second.view?.tick).toBe(11);
  expect(second.view?.hexes).toBe(first.view?.hexes);
  expect(second.connection).toBe(first.connection);

  const listener = vi.fn();
  const stop = store.subscribe(listener);
  last().receive(delta(3, 11));
  last().receive({ case: "pong", value: { nonce: 0, tick: 11 } });
  last().receive({ case: "notice", value: { code: NoticeCode.UNSPECIFIED } });
  expect(listener).not.toHaveBeenCalled();
  expect(store.getState()).toBe(second);
  last().receive(delta(4, 12));
  expect(listener).toHaveBeenCalledTimes(1);
  stop();
  last().receive(delta(5, 13));
  expect(listener).toHaveBeenCalledTimes(1);
});

test("shows a change of the economy alone, also within the same tick", async () => {
  const store = await live();
  const first = snapshot(2, 11);
  Object.assign(first?.value ?? {}, { economy: { finances: { money: 5n } } });
  last().receive(first);
  const { view } = store.getState();
  expect(view?.economy?.finances.money).toBe(5n);
  last().receive(delta(3, 11, { economy: { finances: { money: 4n } } }));
  expect(store.getState().view?.economy?.finances.money).toBe(4n);
  expect(store.getState().view?.units).toBe(view?.units);
});

test("a snapshot in the middle replaces everything", async () => {
  const store = await live();
  last().receive(delta(2, 11, { removedUnits: [7n] }));
  last().receive(snapshot(3, 12));
  expect(store.getState().view?.units.size).toBe(1);
  last().receive(delta(4));
  expect(phase(store)).toBe("live");
  expect(FakeSocket.all).toHaveLength(1);
});

test.each([
  ["a gap", delta(3)],
  ["a repeat", delta(1)],
  ["a unit that is not known", delta(2, 11, { movedUnits: [{ id: 1n, column: 1, row: 0 }] })],
])("after %s it keeps the view as stale and connects again for a snapshot", async (_, message) => {
  const store = await live();
  const view = store.getState().view;
  const first = last();
  first.receive(message);
  expect(first.readyState).toBe(FakeSocket.CLOSED);
  expect(first.onmessage).toBeNull();
  expect(store.getState()).toMatchObject({ connection: { phase: "reconnecting" }, stale: true });
  expect(store.getState().view).toBe(view);
  await pass(500);
  expect(last()).not.toBe(first);
  expect(last().protocols[1]).toBe("ticket.T2");
  welcome(last(), 1, 20);
  expect(store.getState()).toMatchObject({ stale: false, view: { tick: 20 } });
});

test("treats bytes that are no message, and a delta without a view, as a gap", async () => {
  const store = await opened();
  last().open();
  last().receive(delta(1));
  expect(FakeSocket.all[0]?.readyState).toBe(FakeSocket.CLOSED);
  await pass(500);
  last().open();
  last().onmessage?.({ data: new Uint8Array([255]).buffer });
  expect(last().readyState).toBe(FakeSocket.CLOSED);
  expect(phase(store)).toBe("connecting");
});

test.each([
  [0, [500, 1000, 2000, 4000, 8000, 16_000, 30_000, 30_000]],
  [0.999999, [250, 500, 1000, 2000, 4000, 8000, 15_000, 15_000]],
])("waits longer after each failure, with jitter %f", async (value, waits) => {
  random = value;
  tickets.mockImplementation(refusal(503, "internal"));
  await opened();
  for (const wait of waits) {
    expect(Math.abs((await waited()) - wait)).toBeLessThanOrEqual(10);
  }
});

test("forgets failures only once a view has arrived", async () => {
  await opened();
  for (const wait of [500, 1000, 2000]) {
    last().open(); // Opening is not enough.
    last().drop(1006);
    expect(await waited()).toBe(wait);
  }
  welcome();
  last().drop(1006);
  expect(await waited()).toBe(500);
});

test.each([1001, 1000, 1006, 4002, 4007, 4008])(
  "after close code %i it connects again",
  async (code) => {
    const store = await live();
    last().drop(code);
    expect(phase(store)).toBe("reconnecting");
    expect(await waited()).toBe(500);
    welcome();
    expect(phase(store)).toBe("live");
  },
);

test.each([1011, 4006])("after close code %i it waits longer each time", async (code) => {
  await live();
  for (const wait of [500, 1000, 2000]) {
    last().drop(code);
    expect(await waited()).toBe(wait);
    welcome();
  }
  // A connection that stayed for a while shows that the trouble is over.
  for (let sequence = 2; sequence <= 4; sequence++) {
    await pass(10_000);
    last().receive(delta(sequence));
  }
  last().drop(code);
  expect(await waited()).toBe(500);
});

test.each([
  [0, 60_000],
  [0.999999, 30_000],
])("after too many messages it waits long (jitter %f)", async (value, wait) => {
  random = value;
  await live();
  last().drop(4009);
  window.dispatchEvent(new Event("online"));
  expect(Math.abs((await waited()) - wait)).toBeLessThanOrEqual(10);
});

test.each([
  [1009, "fault"],
  [4000, "fault"],
  [4001, "outdated"],
  [4003, "signed-out"],
  [4004, "seat-taken"],
  [4005, "replaced"],
  [4010, "over"],
])("close code %i is final: %s", async (code, why) => {
  const store = await live();
  const outcome = track(store.send(train));
  last().drop(code);
  expect(reason(store)).toBe(why);
  expect(store.getState()).toMatchObject({ stale: why !== "over", pending: [] });
  await pass(120_000);
  window.dispatchEvent(new Event("online"));
  await pass(120_000);
  expect(tickets).toHaveBeenCalledTimes(1);
  expect(outcome.outcome).toEqual({ status: "unanswered" });
  await expect(store.send(train)).resolves.toEqual({ status: "not-sent", reason: "closed" });
});

test("connects again after the end when the player asks", async () => {
  const store = await live();
  store.reconnect(); // Nothing to do while it is live.
  last().drop(4005);
  store.reconnect();
  expect(phase(store)).toBe("reconnecting");
  await settle();
  welcome();
  expect(phase(store)).toBe("live");
  expect(tickets).toHaveBeenCalledTimes(2);
});

test("asked again before any view, it connects as for the first time", async () => {
  tickets.mockImplementation(refusal(404, "not_found"));
  const store = await opened();
  store.reconnect();
  expect(phase(store)).toBe("connecting");
});

test.each([
  [401, "not_signed_in", "signed-out"],
  [404, "not_found", "no-seat"],
  [409, "match_not_running", "not-running"],
  [409, "match_paused", "paused"],
  [409, "match_suspended", "suspended"],
  [409, "eliminated", "over"],
  [409, "match_over", "over"],
  [403, "foreign_origin", "refused"],
])("a ticket refused with %i %s is lasting", async (status, code, why) => {
  tickets.mockImplementation(refusal(status, code));
  const store = await opened();
  expect(reason(store)).toBe(why);
  expect(FakeSocket.all).toHaveLength(0);
  await pass(120_000);
  expect(tickets).toHaveBeenCalledTimes(1);
});

test.each([
  ["a failure of the server", refusal(500, "internal")],
  ["a proxy", async () => new Response("<html>", { status: 502 })],
  [
    "no network",
    async () => {
      throw new TypeError("Failed to fetch");
    },
  ],
  ["too many requests without a time", refusal(429, "rate_limited")],
])("a ticket that fails because of %s is asked for again", async (_, failure) => {
  tickets.mockImplementationOnce(failure);
  const store = await opened();
  expect(phase(store)).toBe("connecting");
  expect(await waited()).toBe(500);
  welcome();
  expect(phase(store)).toBe("live");
});

test("waits at least as long as the server asks for, even when the network comes back", async () => {
  tickets.mockImplementationOnce(refusal(429, "rate_limited", { "Retry-After": "7" }));
  await opened();
  window.dispatchEvent(new Event("online"));
  expect(await waited()).toBe(7000);
});

test("does not wait once the network is back", async () => {
  tickets.mockImplementation(refusal(500, "internal"));
  const store = await opened();
  for (const wait of [500, 1000, 2000, 4000]) {
    expect(await waited()).toBe(wait);
  }
  tickets.mockImplementation(ticket);
  window.dispatchEvent(new Event("online"));
  expect(await waited()).toBeLessThanOrEqual(10);
  welcome();
  window.dispatchEvent(new Event("online")); // Nothing waits, so nothing happens.
  expect(phase(store)).toBe("live");
});

test("asks a silent server for a sign, and gives up without one", async () => {
  const store = await live();
  await pass(4000);
  last().receive(delta(2));
  await pass(1000);
  expect(last().pings).toBe(0);
  await pass(5000);
  expect(last().pings).toBe(1);
  last().receive({ case: "pong", value: { nonce: 0, tick: 12 } });
  await pass(10_000);
  expect(phase(store)).toBe("live");
  await pass(5000);
  expect(phase(store)).toBe("reconnecting");
  expect(FakeSocket.all[0]?.readyState).toBe(FakeSocket.CLOSED);
});

test.each(["the ticket", "the socket", "the first view"])(
  "gives up when %s takes too long",
  async (step) => {
    if (step === "the ticket") {
      tickets.mockImplementationOnce(
        (_, init) =>
          new Promise((_, fail) => init.signal?.addEventListener("abort", () => fail(new Error()))),
      );
    }
    const store = await opened();
    if (step === "the first view") {
      last().open();
      await pass(5000);
      last().receive({ case: "welcome", value: {} });
      expect(last().pings).toBe(0);
      await pass(10_000);
    } else {
      await pass(15_000);
    }
    expect(phase(store)).toBe("connecting");
    expect(await waited()).toBe(500);
  },
);

test("closing during the request for a ticket leaves nothing behind", async () => {
  let release = (_: Response) => {};
  tickets.mockImplementationOnce(() => new Promise<Response>((resolve) => (release = resolve)));
  const store = make();
  store.open();
  store.close();
  expect(tickets.mock.calls[0]?.[1].signal?.aborted).toBe(true);
  release(Response.json({ ticket: "late" }));
  await settle();
  expect(FakeSocket.all).toHaveLength(0);
  expect(phase(store)).toBe("idle");
});

test("a failure that arrives after closing is ignored", async () => {
  let fail = (_: Error) => {};
  tickets.mockImplementationOnce(() => new Promise<Response>((_, reject) => (fail = reject)));
  const store = make();
  store.open();
  store.close();
  fail(new Error("aborted"));
  await settle();
  expect(phase(store)).toBe("idle");
});

test("a listener that closes the store at once stops the request", async () => {
  const store = make();
  store.subscribe(() => phase(store) === "connecting" && store.close());
  store.open();
  await settle();
  expect(FakeSocket.all).toHaveLength(0);
});

test.each(["connecting", "welcomed", "live", "waiting"])(
  "closing while %s leaves no socket, timer or listener",
  async (step) => {
    const removed = vi.spyOn(window, "removeEventListener");
    const store = await opened();
    if (step !== "connecting") last().open();
    if (step === "live" || step === "waiting") last().receive(snapshot());
    if (step === "waiting") last().drop(1001);
    store.close();
    expect(store.getState()).toEqual({
      connection: { phase: "idle" },
      over: null,
      chat: null,
      report: null,
      view: null,
      stale: false,
      pending: [],
    });
    expect(removed).toHaveBeenCalledWith("online", expect.any(Function));
    expect(vi.getTimerCount()).toBe(0);
    expect(last().onclose === null || step === "waiting").toBe(true);
    await pass(60_000);
    expect(FakeSocket.all).toHaveLength(1);
  },
);

test("opens again after closing, as React does in strict mode", async () => {
  const store = make();
  store.open();
  store.close();
  store.open();
  await settle();
  expect(FakeSocket.all).toHaveLength(1);
  welcome();
  expect(phase(store)).toBe("live");
});

test("a command is pending until the server has accepted it and the view shows it", async () => {
  const store = await live();
  const result = track(store.send(train));
  const [id] = last().commandIds;
  expect(id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[0-9a-f]{4}-[0-9a-f]{12}$/);
  expect(store.getState().pending).toEqual([{ id, intention: train }]);
  answer("another", CommandResultCode.ACCEPTED);
  await settle();
  expect(result.outcome).toBeUndefined();
  answer(id);
  await settle();
  expect(result.outcome).toEqual({ status: "accepted", tick: 12 });
  expect(store.getState().pending).toEqual([{ id, intention: train, shownAt: 12 }]);
  last().receive(delta(2, 11));
  expect(store.getState().pending).toHaveLength(1);
  const before = store.getState().pending;
  last().receive(delta(3, 11, { towns: [] }));
  expect(store.getState().pending).toBe(before); // So that nothing is drawn again.
  last().receive(delta(4, 12));
  expect(store.getState().pending).toEqual([]);
});

test("a rejected command gives the code", async () => {
  const store = await live();
  const result = track(store.send(train));
  answer(last().commandIds[0], CommandResultCode.NOT_ABLE, 14);
  await settle();
  expect(result.outcome).toEqual({
    status: "rejected",
    code: CommandResultCode.NOT_ABLE,
    tick: 14,
  });
  expect(store.getState().pending).toEqual([]); // There is nothing to wait for.
});

test("resends unanswered commands in order with the same IDs after connecting again", async () => {
  const store = await opened();
  const results = [1, 2, 3].map(() => track(store.send(train)));
  expect(last().sent).toEqual([]);
  welcome();
  const ids = last().commandIds;
  expect(new Set(ids).size).toBe(3);
  answer(ids[1]);
  last().drop(1001);
  results.push(track(store.send(train)));
  await pass(500);
  last().open();
  expect(last().commandIds).toEqual([]); // Not before the first view.
  last().receive(snapshot());
  expect(last().commandIds.slice(0, 2)).toEqual([ids[0], ids[2]]);
  expect(last().commandIds).toHaveLength(3);
  for (const id of last().commandIds) answer(id);
  await settle();
  expect(results.every((r) => r.outcome?.status === "accepted")).toBe(true);
});

test("sends at most 32 commands without a result and queues the rest", async () => {
  const store = await live();
  const results = Array.from({ length: 128 }, () => track(store.send(train)));
  expect(last().commandIds).toHaveLength(32);
  await expect(store.send(train)).resolves.toEqual({ status: "not-sent", reason: "queue-full" });
  answer(last().commandIds[0]);
  expect(last().commandIds).toHaveLength(33);
  last().receive(delta(2, 12));
  expect(store.getState().pending).toHaveLength(127);
  store.close();
  await settle();
  expect(results.filter((r) => r.outcome?.status === "unanswered")).toHaveLength(127);
});

test("does not send a command that the server could not read, or one while closed", async () => {
  const store = make();
  await expect(store.send(train)).resolves.toEqual({ status: "not-sent", reason: "closed" });
  store.open();
  const long: Intention = { case: "chooseEvent", value: { event: "x".repeat(4100) } };
  await expect(store.send(long)).resolves.toEqual({ status: "not-sent", reason: "too-large" });
  expect(store.getState().pending).toEqual([]);
});

test("sends a rate limited command again later, before the ones after it", async () => {
  const store = await live();
  const first = track(store.send(train));
  const [id] = last().commandIds;
  answer(id, CommandResultCode.RATE_LIMITED, 0);
  const second = track(store.send(train));
  await pass(999);
  expect(last().commandIds).toEqual([id]);
  await pass(1);
  expect(last().commandIds).toEqual([id, id, expect.not.stringMatching(id as string)]);
  for (const each of new Set(last().commandIds)) answer(each);
  await settle();
  expect([first.outcome?.status, second.outcome?.status]).toEqual(["accepted", "accepted"]);
});

test("gives a command up after five more tries", async () => {
  const store = await live();
  const result = track(store.send(train));
  const [id] = last().commandIds;
  for (const [sequence, wait] of [1, 2, 4, 8, 16].entries()) {
    answer(id, CommandResultCode.RATE_LIMITED, 0);
    await pass(wait * 500);
    last().receive(delta(sequence * 2 + 2));
    await pass(wait * 500);
    last().receive(delta(sequence * 2 + 3));
  }
  expect(last().commandIds).toHaveLength(6);
  answer(id, CommandResultCode.RATE_LIMITED, 0);
  await settle();
  expect(result.outcome).toEqual({
    status: "rejected",
    code: CommandResultCode.RATE_LIMITED,
    tick: 0,
  });
});

test("keeps holding a command back across a new connection", async () => {
  const store = await live();
  track(store.send(train));
  answer(last().commandIds[0], CommandResultCode.RATE_LIMITED, 0);
  last().drop(1001);
  await pass(500);
  welcome();
  expect(last().commandIds).toEqual([]);
  await pass(500);
  expect(last().commandIds).toHaveLength(1);
});

test("keeps a command that the socket could not take yet", async () => {
  const store = await live();
  last().readyState = FakeSocket.CLOSED; // Closing, but the event has not arrived.
  track(store.send(train));
  expect(last().commandIds).toEqual([]);
  last().drop(1001);
  await pass(500);
  welcome();
  expect(last().commandIds).toHaveLength(1);
});

test("a preview gets the answer with its number, and none after the connection is gone", async () => {
  const store = await opened();
  await expect(store.preview({})).resolves.toBe("not-sent"); // No view yet.
  welcome();
  const [first, second] = [
    store.preview({ reserves: [{ good: "", amount: 5n }] }),
    store.preview({}),
  ];
  const asked = last().sent.flatMap((m) => (m.case === "previewOrders" ? [m.value] : []));
  expect(asked[0]?.reserves[0]?.amount).toBe(5n);
  const nonces = asked.map(({ nonce }) => nonce);
  const { DONE, BUSY } = PreviewResultCode;
  last().receive({ case: "ordersPreview", value: { nonce: nonces[1] as number, code: BUSY } });
  last().receive({
    case: "ordersPreview",
    value: { nonce: nonces[0] as number, code: DONE, tick: 9 },
  });
  last().receive({ case: "ordersPreview", value: { nonce: 99, code: DONE } }); // Nobody asked.
  await expect(first).resolves.toMatchObject({ code: DONE, tick: 9 });
  await expect(second).resolves.toMatchObject({ code: BUSY });

  const reserves = Array.from({ length: 300 }, () => ({
    good: "a_good_with_a_long_name",
    amount: 1n,
  }));
  await expect(store.preview({ reserves })).resolves.toBe("not-sent");

  const lost = store.preview({});
  last().drop(1006);
  await expect(lost).resolves.toBe("unanswered");
});

test("keeps the report of the time away until it closes", async () => {
  const store = await opened();
  welcome();
  expect(store.getState().report).toBeNull();
  last().receive({ case: "awayReport", value: { toTick: 9_000 } });
  const first = store.getState().report;
  expect(first?.toTick).toBe(9_000);

  // The same visit on another connection.
  last().drop(1006);
  await pass(1_000);
  welcome();
  last().receive({ case: "awayReport", value: { toTick: 9_000, again: true } });
  expect(store.getState().report).toBe(first);
  last().receive({ case: "awayReport", value: { toTick: 20_000 } });
  expect(store.getState().report?.toTick).toBe(20_000);
  store.close();
  expect(store.getState().report).toBeNull();

  // A page that was loaded again has none.
  store.open();
  await settle();
  welcome();
  last().receive({ case: "awayReport", value: { toTick: 20_000, again: true } });
  expect(store.getState().report?.again).toBe(true);
});

test("forgets the world when the game is over for the player", async () => {
  const store = await live();
  last().receive({ case: "awayReport", value: { toTick: 9_000 } });
  const waiting = track(store.send(train));
  const resigned = { route: EliminationRoute.RESIGNED, tick: 12 };
  last().receive({ case: "gameOver", value: resigned });
  await settle();
  expect(reason(store)).toBe("over");
  expect(store.getState()).toMatchObject({ view: null, chat: null, report: null, stale: false });
  expect(store.getState().over).toMatchObject(resigned);
  expect(waiting.outcome).toEqual({ status: "unanswered" });
  await pass(100_000);
  expect(FakeSocket.all).toHaveLength(1);
});

test("the end may come instead of the first view", async () => {
  const store = await opened();
  last().open();
  last().receive({ case: "welcome", value: { protocolVersion: 1, tick: 10 } });
  last().receive({ case: "gameOver", value: { matchOver: true, won: true, winner: "ming" } });
  expect(reason(store)).toBe("over");
  expect(store.getState().over).toMatchObject({ matchOver: true, won: true, winner: "ming" });
});
