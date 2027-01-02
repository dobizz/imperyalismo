import { act, cleanup, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { staticGeography } from "../../game/mapSource";
import { MatchMap } from "../../game/matchMap";
import { ApiError, request } from "../../net/api";
import { MatchStore } from "../../net/matchStore";
import { FakeSocket } from "../../net/testSocket";
import { sentCatalogue } from "../economy/testEconomy";
import { said } from "../encyclopedia/testSaid";
import { ID, match, seat } from "../lobby/testMatch";
import { MatchScreen } from "./MatchScreen";
import { FakeResizeObserver } from "./testResizeObserver";

const { startGame } = vi.hoisted(() => ({
  startGame: vi.fn<typeof import("../../game/startGame").startGame>(),
}));
vi.mock("../../game/startGame", () => ({ startGame }));
vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

beforeEach(() => void vi.stubGlobal("ResizeObserver", FakeResizeObserver));

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.restoreAllMocks();
});

test("says which nation the player has", async () => {
  const seats = [seat(1, { you: true, nation: "ming" }), seat(2, { nation: "mali" })];
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations"
      ? { nations: [{ key: "ming", name: "Ming" }] }
      : match({ status: "starting", seats }),
  );
  render(<MatchScreen id={ID} />);
  expect(screen.queryByRole("button", { name: "Leave match…" })).toBeNull();
  const nation = await screen.findByText(said("You play Ming"));
  // The letter of the first seat, as on the map.
  expect(
    within(nation.parentElement as HTMLElement).getByRole("img", { name: "A on the map" })
      .textContent,
  ).toBe("A");
  expect(screen.getByRole("link", { name: "Players" }).getAttribute("href")).toBe(`/lobby/${ID}`);
});

test("the map outside a match is the public one, and that in a match is the player's own", async () => {
  vi.mocked(request).mockResolvedValue(match());
  const world = render(<MatchScreen />);
  await act(async () => void (await vi.dynamicImportSettled()));
  expect(startGame.mock.lastCall?.[2]).toBe(staticGeography);
  world.unmount();
  render(<MatchScreen id={ID} />);
  await act(async () => void (await vi.dynamicImportSettled()));
  expect(startGame.mock.lastCall?.[2]).not.toBe(staticGeography);
});

test("the map knows the seats before the store connects", async () => {
  const calls: string[] = [];
  vi.spyOn(MatchStore.prototype, "open").mockImplementation(() => void calls.push("open"));
  vi.spyOn(MatchMap.prototype, "setSeats").mockImplementation((seats) => {
    if (seats.length > 0) {
      calls.push(`${seats[0]?.nation}`);
    }
  });
  const seats = [seat(1, { you: true, nation: "ming" })];
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations" ? { nations: [] } : match({ status: "running", seats }),
  );
  render(<MatchScreen id={ID} />);
  await screen.findByText("Friday game");
  // The effects can run just after the text appears. Calls are only added, so a wrong order stays wrong.
  await waitFor(() => expect(calls).toEqual(["ming", "open"]));
});

test("says so when the player is not in the match", async () => {
  vi.mocked(request).mockRejectedValue(new ApiError("not_found"));
  render(<MatchScreen id={ID} />);
  expect((await screen.findByRole("alert")).textContent).toMatch("No such match");
  expect(screen.getByRole("link", { name: "All matches" }).getAttribute("href")).toBe("/");
});

test("connects once the match runs, and disconnects when the player leaves", async () => {
  vi.useFakeTimers();
  const open = vi.spyOn(MatchStore.prototype, "open").mockImplementation(() => {});
  const close = vi.spyOn(MatchStore.prototype, "close");
  let status: "starting" | "running" | "finished" = "starting";
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations" ? { nations: [] } : match({ status }),
  );
  const view = render(<MatchScreen id={ID} />);
  await act(() => vi.advanceTimersByTimeAsync(0));
  expect(open).not.toHaveBeenCalled();
  // While the match is starting, it looks again soon.
  status = "running";
  await act(() => vi.advanceTimersByTimeAsync(1_000));
  expect(open).toHaveBeenCalledTimes(1);
  expect(document.querySelector(".match-bar [role=status]")).not.toBeNull();
  // The socket says what happens to a match that has run, so it stays open.
  status = "finished";
  await act(() => vi.advanceTimersByTimeAsync(30_000));
  expect(close).not.toHaveBeenCalled();
  view.unmount();
  expect(close).toHaveBeenCalledTimes(1);
});

test("a player who has lost sees why, and nothing of the match", async () => {
  vi.useFakeTimers();
  const open = vi.spyOn(MatchStore.prototype, "open").mockImplementation(() => {});
  const lost = seat(1, { you: true, nation: "ming", eliminated: true, elimination: "military" });
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations"
      ? { nations: [] }
      : match({ status: "running", seats: [lost, seat(2)] }),
  );
  render(<MatchScreen id={ID} />);
  await act(() => vi.advanceTimersByTimeAsync(0));
  expect(screen.getByRole("heading", { name: "You have lost" })).toBeTruthy();
  expect(document.body.textContent).toContain("Your nation lost its last province.");
  expect(document.querySelector(".over-map")).toBeNull();
  expect(open).not.toHaveBeenCalled();
});

test("asks the lobby soon how it ended when the socket has not said it", async () => {
  vi.useFakeTimers();
  FakeSocket.all = [];
  vi.stubGlobal("WebSocket", FakeSocket);
  let seats = [seat(1, { you: true, nation: "ming" })];
  vi.mocked(request).mockImplementation(async (_, path) => {
    if (path.endsWith("/ticket")) {
      return { ticket: "t" };
    }
    return path === "/api/nations" ? { nations: [] } : match({ status: "running", seats });
  });
  const page = render(<MatchScreen id={ID} />);
  await act(() => vi.advanceTimersByTimeAsync(0));
  act(() => FakeSocket.all[0]?.open());
  act(() => FakeSocket.all[0]?.drop(4010));
  expect(screen.getByRole("heading", { name: "The match is over for you" })).toBeTruthy();
  seats = [seat(1, { you: true, nation: "ming", eliminated: true, elimination: "resigned" })];
  await act(() => vi.advanceTimersByTimeAsync(1_000));
  expect(screen.getByRole("heading", { name: "You have lost" })).toBeTruthy();
  expect(FakeSocket.all).toHaveLength(1);
  page.unmount();
  vi.unstubAllGlobals();
});

test.each([
  ["a match that had run", "running", 1],
  ["one that never began", "starting", 0],
] as const)("says that it is suspended: %s", async (_, status, asked) => {
  vi.useFakeTimers();
  const seats = [seat(1, { you: true, nation: "ming" }), seat(2)];
  let tickets = 0;
  vi.mocked(request).mockImplementation(async (_, path) => {
    if (path.endsWith("/ticket")) {
      tickets++;
      throw new ApiError("match_suspended");
    }
    return path === "/api/nations" ? { nations: [] } : match({ status, suspended: true, seats });
  });
  render(<MatchScreen id={ID} />);
  await act(() => vi.advanceTimersByTimeAsync(0));
  await act(() => vi.advanceTimersByTimeAsync(5_000));
  expect([...document.querySelectorAll(".match-bar [role=status]")].map((e) => e.textContent)) //
    .toContain(
      "This match is suspended, because the game was updated after it began. It stands still and waits for the operator of the game. Reload the page later to see whether it goes on.",
    );
  expect(document.body.textContent?.match(/is suspended/g)).toHaveLength(1);
  expect(tickets).toBe(asked);
});

test("who can still join a match goes to where they can", async () => {
  const open = vi.spyOn(MatchStore.prototype, "open").mockImplementation(() => {});
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations"
      ? { nations: [] }
      : match({ status: "running", late_join: true, seats: [] }),
  );
  render(<MatchScreen id={ID} />);
  await act(async () => {});
  expect(window.location.pathname).toBe(`/lobby/${ID}`);
  expect(open).not.toHaveBeenCalled();
  window.history.replaceState(null, "", "/");
});

test("a match that runs can be left", async () => {
  vi.spyOn(MatchStore.prototype, "open").mockImplementation(() => {});
  const seats = [seat(1, { you: true, nation: "ming" }), seat(2)];
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations" ? { nations: [] } : match({ status: "running", seats }),
  );
  render(<MatchScreen id={ID} />);
  expect(await screen.findByRole("button", { name: "Leave match…" })).toBeTruthy();
});

test("a tutorial has its guide instead of a way to resign, and ends without results", async () => {
  vi.useFakeTimers();
  vi.spyOn(MatchStore.prototype, "open").mockImplementation(() => {});
  let status: "running" | "finished" = "running";
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/nations"
      ? { nations: [] }
      : path === "/api/catalogue"
        ? sentCatalogue
        : match({ status, tutorial: true }),
  );
  render(<MatchScreen id={ID} />);
  await act(() => vi.advanceTimersByTimeAsync(0));
  expect(screen.getByRole("button", { name: "Guide", expanded: true })).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Resign…" })).toBeNull();
  status = "finished";
  await act(() => vi.advanceTimersByTimeAsync(30_000));
  expect(screen.getByRole("heading", { name: "The tutorial is over" })).toBeTruthy();
  expect(screen.queryByRole("link", { name: "Results" })).toBeNull();
});
