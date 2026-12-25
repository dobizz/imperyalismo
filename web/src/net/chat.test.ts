import { afterEach, beforeEach, expect, test, vi } from "vitest";
import type { ChatOutcome } from "./chat";
import { ChatResultCode } from "./gen/imperyalismo/v1/server_pb";
import { MatchStore } from "./matchStore";
import { FakeSocket, type FromServer, snapshot } from "./testSocket";

let store: MatchStore;

beforeEach(() => {
  vi.useFakeTimers();
  FakeSocket.all = [];
  vi.stubGlobal("fetch", async () => Response.json({ ticket: "T" }, { status: 201 }));
  vi.stubGlobal("WebSocket", FakeSocket);
  store = new MatchStore("m1");
});
afterEach(() => {
  store.close();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const last = () => FakeSocket.all.at(-1) as FakeSocket;
const said = (sender: string, body: string, recipient = "") => ({
  ...{ sender, body, recipient, sentAt: 60n },
});
const message = (...said_: Parameters<typeof said>): FromServer => ({
  case: "chatMessage",
  value: said(...said_),
});
const history = (messages: ReturnType<typeof said>[] = [], muted: string[] = []): FromServer => ({
  case: "chatHistory",
  value: { messages, muted },
});
const result = (nonce: number, code = ChatResultCode.DONE): FromServer => ({
  case: "chatResult",
  value: { nonce, code },
});
const log = () => store.getState().chat;
const lines = () => log()?.messages.map(({ sender, body, live }) => [sender, body, live]);

async function connect(...first: FromServer[]) {
  await vi.advanceTimersByTimeAsync(60_000);
  last().open();
  for (const one of first) {
    last().receive(one);
  }
}
async function outcomeOf(asked: Promise<ChatOutcome>) {
  let outcome: ChatOutcome | undefined;
  asked.then((now) => {
    outcome = now;
  });
  await vi.advanceTimersByTimeAsync(0);
  return outcome;
}

test("keeps the history, which may come before the first view, and what is said after it", async () => {
  store.open();
  await connect(message("mali", "too early"));
  expect(log()).toBeNull();
  last().receive(history([said("mali", "hi")], ["japan"]));
  expect(store.getState().connection.phase).toBe("connecting");
  last().receive(snapshot());
  last().receive(message("ming", "<b>hello</b>", "mali"));
  expect(lines()).toEqual([
    ["mali", "hi", false],
    ["ming", "<b>hello</b>", true],
  ]);
  expect(log()?.messages[1]).toMatchObject({ id: 2, recipient: "mali", sentAt: new Date(60_000) });
  expect([...(log()?.muted ?? [])]).toEqual(["japan"]);

  // A new history replaces what there was, and until it comes the old one stays.
  last().drop(1006);
  expect(lines()).toHaveLength(2);
  await connect(snapshot(), history([said("mali", "hi")]));
  expect(lines()).toEqual([["mali", "hi", false]]);
  store.close();
  expect(log()).toBeNull();
});

test("keeps only so many messages", async () => {
  store.open();
  await connect(snapshot(), history());
  for (let n = 1; n <= 501; n++) {
    last().receive(message("mali", String(n)));
  }
  expect(lines()).toHaveLength(500);
  expect(lines()?.[0]?.[1]).toBe("2");
});

test("says what became of a message and a mute", async () => {
  store.open();
  expect(await outcomeOf(store.say("", "nobody hears"))).toBe("not-sent");
  await connect(snapshot(), history());
  const [first, second] = [store.say("mali", "hi"), store.mute("japan", true)];
  expect(last().sent.slice(-2)).toMatchObject([
    { case: "sendChat", value: { recipient: "mali", body: "hi" } },
    { case: "muteNation", value: { nation: "japan", muted: true } },
  ]);
  const [one, two] = last()
    .sent.slice(-2)
    .map((sent) => (sent.value as { nonce: number }).nonce) as [number, number];
  expect(await outcomeOf(first)).toBeUndefined();
  last().receive(result(two, ChatResultCode.RATE_LIMITED));
  last().receive(result(one));
  last().receive(result(one)); // Nobody waits for it.
  expect(await outcomeOf(first)).toBe(ChatResultCode.DONE);
  expect(await outcomeOf(second)).toBe(ChatResultCode.RATE_LIMITED);
});

test("a message that the server would not read is not sent, and one is never sent twice", async () => {
  store.open();
  await connect(snapshot(), history());
  const before = last().sent.length;
  expect(await outcomeOf(store.say("", "明".repeat(1_365)))).toBe(ChatResultCode.INVALID_TEXT);
  expect(last().sent).toHaveLength(before);
  const lost = store.say("", "hi");
  last().drop(1006);
  expect(await outcomeOf(lost)).toBe("unanswered");
  await connect(snapshot());
  expect(last().sent.filter(({ case: kind }) => kind === "sendChat")).toEqual([]);
});
