import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { ID, match } from "../lobby/testMatch";
import { TutorialEntry } from "./TutorialEntry";
import { TutorialOver } from "./TutorialOver";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

beforeEach(() => {
  vi.mocked(request).mockReset();
  vi.mocked(request).mockResolvedValue(match({ tutorial: true, status: "starting" }));
});
afterEach(() => {
  cleanup();
  window.localStorage.clear();
  window.history.replaceState(null, "", "/");
});

const button = (name: string) => screen.getByRole("button", { name });
async function click(name: string) {
  fireEvent.click(button(name));
  await act(async () => {});
}
const show = (props: Partial<Parameters<typeof TutorialEntry>[0]> = {}) =>
  render(<TutorialEntry running={undefined} isNew={true} onEnd={() => {}} {...props} />);

test("a new player starts with one click, and is not asked again", async () => {
  show();
  expect(screen.getByRole("region", { name: "New here?" })).toBeTruthy();
  await click("Play the tutorial");
  expect(request).toHaveBeenCalledWith("POST", "/api/matches/tutorial");
  expect(window.location.pathname).toBe(`/match/${ID}`);
  cleanup();
  show();
  expect(screen.queryByRole("region")).toBeNull();
  expect(button("Play the tutorial")).toBeTruthy();
});

test("nobody has to play it", async () => {
  show();
  await click("Not now");
  expect(screen.queryByRole("region")).toBeNull();
  expect(button("Play the tutorial")).toBeTruthy();
  expect(request).not.toHaveBeenCalled();
});

test("somebody who has played gets only a button, which says what went wrong", async () => {
  show({ isNew: false });
  expect(screen.queryByRole("region")).toBeNull();
  vi.mocked(request).mockRejectedValue(new ApiError("internal"));
  await click("Play the tutorial");
  expect(screen.getByRole("alert").textContent).toMatch("did not work");
  expect(window.location.pathname).toBe("/");
});

test("one that goes on can be continued and ended", async () => {
  const onEnd = vi.fn();
  show({ running: ID, onEnd });
  const link = screen.getByRole("link", { name: "Continue the tutorial" });
  expect(link.getAttribute("href")).toBe(`/match/${ID}`);
  vi.mocked(request).mockRejectedValueOnce(new ApiError("internal"));
  await click("End the tutorial");
  expect(screen.getByRole("alert").textContent).toMatch("did not work");
  expect(onEnd).not.toHaveBeenCalled();
  await click("End the tutorial");
  expect(request).toHaveBeenLastCalledWith("DELETE", `/api/matches/${ID}/seat`);
  expect(onEnd).toHaveBeenCalledOnce();
});

test("a tutorial that is over leads on, without results", () => {
  render(<TutorialOver />);
  expect(document.activeElement?.textContent).toBe("The tutorial is over");
  expect(screen.queryByRole("link", { name: "Results" })).toBeNull();
  expect(screen.getByRole("link", { name: "Create a match" }).getAttribute("href")).toBe(
    "/lobby/new",
  );
  expect(button("Play the tutorial again")).toBeTruthy();
});
