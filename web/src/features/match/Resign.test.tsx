import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test } from "vitest";
import { EventBridge } from "../../game/bridge";
import { CommandResultCode } from "../../net/gen/imperyalismo/v1/server_pb";
import { diplomaticView } from "../diplomacy/testDiplomacy";
import { FakeStore } from "../economy/testEconomy";
import { Resign } from "./Resign";

let fake: FakeStore;
let input: boolean[];

beforeEach(() => {
  fake = new FakeStore();
  input = [];
  const bridge = new EventBridge();
  bridge.on("inputEnabled", (on) => input.push(on), new AbortController().signal);
  render(<Resign store={fake.store} bridge={bridge} nationName={(key) => key.toUpperCase()} />);
});
afterEach(cleanup);

const button = (name: string) => screen.getByRole("button", { name });
const focused = () => document.activeElement?.textContent;
const dialog = () => screen.queryByRole("alertdialog");
const show = () => act(async () => fake.set({ view: diplomaticView({}) }));
function ask() {
  button("Resign…").focus();
  fireEvent.click(button("Resign…"));
}
const press = (key: string) => fireEvent.keyDown(document.activeElement as Element, { key });

test("there is nothing to give up without a view", async () => {
  expect(screen.queryByRole("button")).toBeNull();
  await show();
  expect(button("Resign…")).toBeTruthy();
});

test("asks first, with the focus on the answer that changes nothing", async () => {
  await show();
  ask();
  expect(focused()).toBe("Keep playing");
  expect(dialog()?.textContent).toContain("you can never join this match again");
  expect(dialog()?.textContent).toContain("MING becomes a minor nation");
  expect(input).toEqual([false]);
  press("Tab");
  expect(focused()).toBe("Yes, resign");
  press("Tab");
  expect(focused()).toBe("Keep playing");
  press("Escape");
  expect(dialog()).toBeNull();
  expect(focused()).toBe("Resign…");
  expect(input).toEqual([false, true]);
  ask();
  fireEvent.click(button("Keep playing"));
  expect(dialog()).toBeNull();
  expect(fake.sent).toEqual([]);
});

test("resigns once, and says so if that did not work", async () => {
  await show();
  ask();
  fireEvent.click(button("Yes, resign"));
  fireEvent.click(button("Resigning…"));
  expect(fake.sent).toEqual([{ case: "resign", value: {} }]);
  const code = CommandResultCode.NOT_ABLE;
  await act(async () => fake.answer({ status: "rejected", code, tick: 1 }));
  expect(screen.getByRole("alert").textContent).toContain("cannot do that now");
  fireEvent.click(button("Keep playing"));
  ask();
  expect(screen.queryByRole("alert")).toBeNull();
});
