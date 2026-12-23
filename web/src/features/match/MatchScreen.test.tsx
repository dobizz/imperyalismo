import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { ID, match, seat } from "../lobby/testMatch";
import { MatchScreen } from "./MatchScreen";

vi.mock("../../game/startGame", () => ({ startGame: vi.fn() }));
vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

afterEach(cleanup);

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

test("says so when the player is not in the match", async () => {
  vi.mocked(request).mockRejectedValue(new ApiError("not_found"));
  render(<MatchScreen id={ID} />);
  expect((await screen.findByRole("alert")).textContent).toMatch("No such match");
  expect(screen.getByRole("link", { name: "All matches" }).getAttribute("href")).toBe("/");
});
