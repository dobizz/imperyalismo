import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { LobbyScreen } from "./LobbyScreen";
import type { Summary } from "./lobby";
import { ID, match } from "./testMatch";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

let lists: { open: Summary[]; mine: Summary[]; finished?: Summary[] } | Error;
let joining: Error | Summary | undefined;

beforeEach(() => {
  lists = { open: [], mine: [] };
  joining = undefined;
  vi.mocked(request).mockImplementation(async (method) => {
    const answer = method === "GET" ? lists : (joining ?? match());
    if (answer instanceof Error) {
      throw answer;
    }
    return answer;
  });
});

afterEach(() => {
  cleanup();
  window.sessionStorage.clear();
  window.history.replaceState(null, "", "/");
});

const part = (name: string) => within(screen.getByRole("region", { name }));
const alerts = () => screen.queryAllByRole("alert").map((alert) => alert.textContent);
const settle = () => act(async () => {});

test("says so when there is nothing to show", async () => {
  render(<LobbyScreen />);
  expect(screen.getByRole("status").textContent).toMatch("Loading");
  expect(document.activeElement).toBe(screen.getByRole("heading", { name: "Matches" }));
  expect(await screen.findByText("You are not in a match.")).toBeTruthy();
  expect(screen.getByText(/no open match/)).toBeTruthy();
  expect(screen.queryByRole("status")).toBeNull();
});

test("lists matches with what a player wants to know", async () => {
  lists = {
    mine: [
      match(),
      match({ id: "2", name: "Long war", status: "running", is_host: false, private: true }),
    ],
    open: [
      match({ id: "3", name: "Forever", is_host: false, host: null, duration_days: null, bots: 1 }),
      match({ id: "4", name: "Bots", is_host: false, bots: 2 }),
    ],
  };
  render(<LobbyScreen />);
  await settle();
  const mine = part("Your matches").getAllByRole("listitem");
  expect(mine[0]?.textContent).toMatch("You host · 7 days · 2 of 4 seats taken");
  expect(mine[1]?.textContent).toMatch("Host: Alice · 7 days · 2 of 4 seats taken · Private");
  const link = (name: string) => screen.getByRole("link", { name }).getAttribute("href");
  expect(link("Open: Friday game")).toBe(`/lobby/${ID}`);
  expect(link("Open the map: Long war")).toBe("/match/2");
  expect(link("Forever")).toBe("/lobby/3");
  const open = part("Open matches").getAllByRole("listitem");
  expect(open[0]?.textContent).toMatch("No host · No end · 2 of 4 seats taken, 1 bot");
  expect(open[1]?.textContent).toMatch("2 bots");
});

test("leads to the results of finished matches", async () => {
  lists = { open: [], mine: [], finished: [] };
  const { unmount } = render(<LobbyScreen />);
  await settle();
  expect(screen.queryByRole("region", { name: "Finished matches" })).toBeNull();
  unmount();
  lists = { open: [], mine: [], finished: [match({ status: "finished" })] };
  render(<LobbyScreen />);
  await settle();
  const link = part("Finished matches").getByRole("link", { name: "Results: Friday game" });
  expect(link.getAttribute("href")).toBe(`/results/${ID}`);
});

test("joins an open match, or says why not", async () => {
  lists = { mine: [], open: [match({ is_host: false })] };
  joining = new ApiError("match_full");
  render(<LobbyScreen />);
  const join = await screen.findByRole<HTMLButtonElement>("button", { name: "Join Friday game" });
  fireEvent.click(join);
  expect(join.disabled).toBe(true);
  await settle();
  expect(alerts()).toContain("This match has no free seat left.");
  joining = undefined;
  fireEvent.click(join);
  await settle();
  expect(request).toHaveBeenLastCalledWith("POST", `/api/matches/${ID}/join`, {});
  expect(window.location.pathname).toBe(`/lobby/${ID}`);
});

test("a match in progress says what joining it means, and joining leads to the map", async () => {
  const running = match({ is_host: false, status: "running", late_join: true });
  lists = { mine: [{ ...running, id: "2" }], open: [running] };
  joining = running;
  render(<LobbyScreen />);
  await settle();
  expect(part("Open matches").getByRole("listitem").textContent).toMatch(
    "In progress, you take over a nation of a computer player",
  );
  expect(part("Your matches").getByRole("listitem").textContent).toMatch(/· Started/);
  fireEvent.click(screen.getByRole("button", { name: "Join Friday game" }));
  await settle();
  expect(window.location.pathname).toBe(`/match/${ID}`);
});

test("says that a match is suspended, and why", async () => {
  const suspended = match({ status: "running", suspended: true });
  lists = { open: [], mine: [suspended, { ...suspended, id: "2", tutorial: true }] };
  render(<LobbyScreen />);
  await settle();
  const item = part("Your matches").getByRole("listitem");
  expect(item.textContent).toMatch(
    /· SuspendedThis match is suspended, because the game was updated.*waits for the operator/,
  );
  expect(item.textContent).not.toMatch("Started");
  expect(part("Tutorial").getByText(/Your tutorial is suspended.*begin a new one/)).toBeTruthy();
});

test("joins with a code, or says why not", async () => {
  joining = new ApiError("not_found");
  render(<LobbyScreen />);
  await settle();
  const field = screen.getByRole("textbox", { name: "Invite link or code" });
  fireEvent.change(field, { target: { value: "CODE" } });
  const button = screen.getByRole("button", { name: "Join with invite" });
  fireEvent.click(button);
  await settle();
  expect(alerts().join()).toMatch("code may be wrong");
  expect(field.getAttribute("aria-invalid")).toBe("true");
  joining = undefined;
  fireEvent.click(button);
  await settle();
  expect(request).toHaveBeenLastCalledWith("POST", "/api/matches/join", { invite_code: "CODE" });
  expect(window.location.pathname).toBe(`/lobby/${ID}`);
});

test.each([
  [new TypeError("offline"), "cannot be reached"],
  [new ApiError("not_signed_in"), "no longer signed in"],
])("explains %s", async (error, text) => {
  lists = error;
  render(<LobbyScreen />);
  await settle();
  expect(alerts().join()).toMatch(text);
  expect(screen.queryByRole("status")).toBeNull();
});

test("offers the tutorial to a new player, and keeps it apart from the matches", async () => {
  render(<LobbyScreen />);
  await settle();
  expect(part("New here?").getByRole("button", { name: "Play the tutorial" })).toBeTruthy();
  cleanup();

  lists = { open: [], mine: [match({ name: "Tutorial", tutorial: true, status: "running" })] };
  render(<LobbyScreen />);
  await settle();
  expect(part("Tutorial").getByRole("link", { name: "Continue the tutorial" })).toBeTruthy();
  expect(part("Your matches").getByText("You are not in a match.")).toBeTruthy();
  fireEvent.click(part("Tutorial").getByRole("button", { name: "End the tutorial" }));
  await settle();
  expect(request).toHaveBeenCalledWith("DELETE", `/api/matches/${ID}/seat`);
  expect(screen.queryByRole("region", { name: "Tutorial" })).toBeNull();
  cleanup();

  lists = { open: [], mine: [], finished: [match({ status: "finished" })] };
  render(<LobbyScreen />);
  await settle();
  expect(screen.queryByRole("region", { name: "New here?" })).toBeNull();
  expect(screen.getByRole("button", { name: "Play the tutorial" })).toBeTruthy();
});
