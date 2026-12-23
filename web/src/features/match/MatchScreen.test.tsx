import { act, cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { staticGeography } from "../../game/mapSource";
import { MatchMap } from "../../game/matchMap";
import { ApiError, request } from "../../net/api";
import { MatchStore } from "../../net/matchStore";
import { ID, match, seat } from "../lobby/testMatch";
import { MatchScreen } from "./MatchScreen";

const { startGame } = vi.hoisted(() => ({
  startGame: vi.fn<typeof import("../../game/startGame").startGame>(),
}));
vi.mock("../../game/startGame", () => ({ startGame }));
vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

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
  expect(await screen.findByText("You play Ming")).toBeTruthy();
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
  expect(calls).toEqual(["ming", "open"]);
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
