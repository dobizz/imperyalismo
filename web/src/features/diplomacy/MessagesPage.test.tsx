import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { request } from "../../net/api";
import type { ChatEntry, ChatOutcome } from "../../net/chat";
import { ChatResultCode } from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome } from "../../net/matchStore";
import { FakeStore } from "../economy/testEconomy";
import { said } from "../encyclopedia/testSaid";
import { usePanels } from "../panel/usePanels";
import { DiplomacyPanel } from "./DiplomacyPanel";
import { diplomaticView, sentDiplomacy } from "./testDiplomacy";
import { describeChatProblem } from "./useMessages";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const nations = ["Japan", "Mali", "Ming"].map((name) => ({ key: name.toLowerCase(), name }));
let fake: FakeStore;
let bridge: EventBridge;

beforeEach(() => {
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations" ? { nations } : sentDiplomacy,
  );
  fake = new FakeStore();
  bridge = new EventBridge();
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const Screen = () => <DiplomacyPanel store={fake.store} bridge={bridge} panels={usePanels()} />;
const button = (name: string | RegExp) => screen.getByRole("button", { name });
const click = async (name: string | RegExp) => act(async () => fireEvent.click(button(name)));
const box = () => screen.getByLabelText<HTMLTextAreaElement>(/^Write to/);
const type = (value: string) => fireEvent.change(box(), { target: { value } });
const press = (key: string, more: object = {}) =>
  act(async () => fireEvent.keyDown(box(), { key, ...more }));
const answer = (outcome?: ChatOutcome) => act(async () => fake.answerTalk(outcome));
const turnTo = (nation: string) =>
  fireEvent.change(screen.getByLabelText("With"), { target: { value: nation } });
const problem = () => screen.queryByRole("alert")?.textContent;
const read = () =>
  [...screen.getByRole("log").querySelectorAll("div")].map(
    (one) => `${one.querySelector("strong")?.textContent}: ${one.querySelector("p")?.textContent}`,
  );

const entry = (id: number, sender: string, recipient: string, body: string): ChatEntry => ({
  ...{ id, sender, recipient, body, sentAt: new Date(id * 1000), live: true },
});
const say = (messages: ChatEntry[], muted: string[] = []) =>
  act(async () => fake.set({ chat: { messages, muted: new Set(muted) } }));

async function open() {
  fake.set({ view: diplomaticView() });
  render(<Screen />, { wrapper: StrictMode });
  await click("Diplomacy");
  await click("Messages");
}

const TALK = [
  entry(1, "mali", "", "<script>alert(1)</script> https://evil.example **bold**"),
  entry(2, "mali", "ming", "psst"),
  entry(3, "ming", "mali", "yes?"),
  entry(4, "ming", "", "hello all"),
];

test("shows what was said to all and between two, as text and nothing else", async () => {
  await open();
  expect(screen.getByText("The messages have not arrived yet.")).toBeDefined();
  await say([]);
  expect(screen.getByText("There are no messages.")).toBeDefined();
  await say(TALK);
  expect(read()).toEqual([
    "Mali: <script>alert(1)</script> https://evil.example **bold**",
    "You: hello all",
  ]);
  // The only links are the names of nations, and none is what somebody wrote.
  expect(screen.getByRole("log").querySelector("script, a:not(.name), img, b")).toBeNull();
  const options = () => screen.getAllByRole("option").map((option) => option.textContent);
  expect(options()).toEqual(["Everyone (2)", "Japan", "Mali (2)"]);
  turnTo("mali");
  expect(screen.getByRole("log", { name: "Messages with Mali" })).toBeDefined();
  expect(read()).toEqual(["Mali: psst", "You: yes?"]);
  expect(screen.getByText(said("Only you and Mali can read this."))).toBeDefined();
  expect(document.body.textContent).not.toMatch(/online|seen|typing|delivered/i);
});

test("sends with the button or Enter, and keeps the text until the server has it", async () => {
  await open();
  await say([]);
  await click("Send"); // Nothing is written.
  type("  hi all  ");
  expect(screen.getByText("6 of 20 characters")).toBeDefined();
  await click("Send");
  await press("Enter"); // It is on its way.
  expect(fake.talk).toEqual([["", "  hi all  "]]);
  expect(box().value).toBe("  hi all  ");
  await answer();
  expect(box().value).toBe("");

  turnTo("japan");
  type("one\ntwo");
  await press("Enter", { shiftKey: true });
  await press("Enter", { isComposing: true });
  await press("a");
  expect(fake.talk).toHaveLength(1);
  await press("Enter");
  expect(fake.talk.at(-1)).toEqual(["japan", "one\ntwo"]);
  type("three"); // What is written meanwhile stays.
  await answer();
  expect(box().value).toBe("three");
});

test("says why a message was refused, and counts characters and not bytes", async () => {
  await open();
  await say([]);
  type("🏰".repeat(21));
  expect(screen.getByText("21 of 20 characters").className).toBe("blocked");
  await click("Send"); // The server decides.
  await answer(ChatResultCode.INVALID_TEXT);
  expect(problem()).toMatch(/empty or too long/);
  await click("Send");
  expect(problem()).toBeUndefined();
  await answer(ChatResultCode.RATE_LIMITED);
  expect(problem()).toMatch(/too fast/);
  expect(box().value).toBe("🏰".repeat(21));
  await click("Close");
  expect(screen.queryByRole("alert")).toBeNull();

  const words = [
    ...[
      ChatResultCode.FORBIDDEN,
      ChatResultCode.INVALID_NATION,
      ChatResultCode.FAILED,
      ChatResultCode.UNSPECIFIED,
    ],
    ...(["not-sent", "unanswered"] as const),
  ].map(describeChatProblem);
  expect(words).toEqual([
    "A moderator has muted you in the chat. The home page says why.",
    "You cannot write to this nation.",
    "The server could not do this now. Try again.",
    "The server could not do this now. Try again.",
    "There is no connection. Nothing was sent.",
    "The connection ended before the answer. Look at the messages before you try again.",
  ]);
});

test("an order takes the place of the last problem of the chat", async () => {
  await open();
  await say([]);
  type("hi");
  await click("Send");
  await answer(ChatResultCode.FAILED);
  expect(problem()).toMatch(/could not do this now/);
  await click("Nations");
  await click("Mali");
  await click("Declare war");
  await act(async () =>
    fireEvent.click(screen.getAllByRole("button", { name: /^Declare war/ }).at(-1) as HTMLElement),
  );
  await act(async () => fake.answer({ status: "not-sent", reason: "closed" } as CommandOutcome));
  expect(document.body.textContent).not.toMatch(/could not do this now/);
});

test("mutes a nation and undoes it", async () => {
  await open();
  await say(TALK);
  expect(screen.queryByRole("button", { name: "Mute nation" })).toBeNull(); // Not everyone at once.
  await click("Nations");
  await click("Mali");
  expect(screen.getAllByRole("button", { name: "Messages" })).toHaveLength(2);
  await act(async () =>
    fireEvent.click(screen.getAllByRole("button", { name: "Messages" })[1] as HTMLElement),
  );
  await click("Mute nation");
  await click("Mute nation"); // Once is enough.
  expect(fake.talk).toEqual([["mali", true]]);
  await say([], ["mali"]);
  await answer();
  expect(screen.getByText(said(/^You have muted Mali/))).toBeDefined();
  expect(screen.getByRole("option", { name: "Mali (muted)" })).toBeDefined();
  await click("Unmute nation");
  expect(fake.talk.at(-1)).toEqual(["mali", false]);
});

test("stays at the end of the messages unless the player has scrolled up", async () => {
  await open();
  const height = vi.spyOn(Element.prototype, "scrollHeight", "get").mockReturnValue(500);
  await say(TALK);
  const log = screen.getByRole("log");
  expect(log.scrollTop).toBe(500);
  log.scrollTop = 100;
  fireEvent.scroll(log);
  await say([...TALK, entry(5, "mali", "", "news")]);
  expect(log.scrollTop).toBe(100);
  log.scrollTop = 495;
  fireEvent.scroll(log);
  await say([...TALK, entry(6, "mali", "", "more")]);
  expect(log.scrollTop).toBe(500);
  height.mockRestore();
});

test("an answer after the match has closed changes nothing", async () => {
  await open();
  await say([]);
  type("hi");
  await click("Send");
  cleanup();
  await answer();
});
