import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { ApiError, request } from "../../net/api";
import type { Details } from "../lobby/lobby";
import { ID, match, seat } from "../lobby/testMatch";
import { Leave } from "./Leave";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const own = seat(1, { you: true, nation: "ming" });
const running = (changes: Partial<Details> = {}) =>
  match({ status: "running", seats: [own, seat(2)], ...changes });

beforeEach(() => {
  vi.mocked(request).mockReset();
  window.history.replaceState(null, "", `/match/${ID}`);
});
afterEach(() => {
  cleanup();
  window.history.replaceState(null, "", "/");
});

const button = (name: string) => screen.getByRole("button", { name });
const show = (shown: Details | undefined) =>
  render(
    <Leave match={shown} bridge={new EventBridge()} nationName={(key) => key.toUpperCase()} />,
  );
async function click(name: string) {
  fireEvent.click(button(name));
  await act(async () => {});
}

test.each([
  ["no match", undefined],
  ["a match that starts", running({ status: "starting" })],
  ["a match that is over", running({ status: "finished" })],
  ["the match of others", running({ seats: [seat(2, { nation: "mali" })] })],
  ["a nation that has lost", running({ seats: [{ ...own, eliminated: true }] })],
])("there is nothing to leave in %s", (_, shown) => {
  show(shown);
  expect(screen.queryByRole("button")).toBeNull();
});

test("says how leaving differs from resigning, with the focus on the safe answer", async () => {
  show(running({ status: "paused" }));
  await click("Leave match…");
  expect(document.activeElement).toBe(button("Keep playing"));
  const text = screen.getByRole("alertdialog", { name: "Leave the match?" }).textContent;
  expect(text).toContain("A computer player takes over MING at once");
  expect(text).toContain("no longer counts");
  expect(text).toContain("If you resign instead, MING loses");
  expect(text).toContain("You can never return");
  await click("Keep playing");
  expect(screen.queryByRole("alertdialog")).toBeNull();
  expect(request).not.toHaveBeenCalled();
});

test("leaves and goes to the lobby, or says why not", async () => {
  vi.mocked(request).mockRejectedValueOnce(new ApiError("match_closed"));
  show(running());
  await click("Leave match…");
  await click("Yes, leave");
  expect(screen.getByRole("alert").textContent).toMatch("You cannot leave now");
  expect(window.location.pathname).toBe(`/match/${ID}`);
  const { promise, resolve } = Promise.withResolvers<unknown>();
  vi.mocked(request).mockReturnValueOnce(promise);
  await click("Yes, leave");
  await click("Leaving…");
  expect(request).toHaveBeenCalledTimes(2);
  expect(request).toHaveBeenLastCalledWith("DELETE", `/api/matches/${ID}/seat`);
  await act(async () => resolve(undefined));
  expect(window.location.pathname).toBe("/");
});

test("who has left in another tab goes to the lobby too", async () => {
  vi.mocked(request).mockRejectedValue(new ApiError("not_found"));
  show(running());
  await click("Leave match…");
  await click("Yes, leave");
  expect(window.location.pathname).toBe("/");
});

test("a tutorial ends for good, and says that nobody takes over", async () => {
  show(running({ tutorial: true }));
  await click("End the tutorial…");
  const text = screen.getByRole("alertdialog", { name: "End the tutorial?" }).textContent;
  expect(text).toContain("You can start a new tutorial at any time.");
  expect(text).not.toContain("computer player takes over");
  // It is over already, for example in another tab.
  vi.mocked(request).mockRejectedValue(new ApiError("match_closed"));
  await click("Yes, end it");
  expect(request).toHaveBeenCalledWith("DELETE", `/api/matches/${ID}/seat`);
  expect(window.location.pathname).toBe("/");
});

test("the question about a tutorial can be closed", async () => {
  show(running({ tutorial: true }));
  await click("End the tutorial…");
  await click("Keep playing");
  expect(screen.queryByRole("alertdialog")).toBeNull();
  expect(request).not.toHaveBeenCalled();
});
