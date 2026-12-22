import { act, cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { App } from "./App";

vi.mock("../game/startGame", () => ({ startGame: vi.fn() }));

afterEach(() => {
  cleanup();
  window.history.replaceState(null, "", "/");
});

function goTo(path: string) {
  act(() => {
    window.history.replaceState(null, "", path);
    window.dispatchEvent(new PopStateEvent("popstate"));
  });
}

test("shows the game title", () => {
  render(<App />);
  expect(screen.getByRole("heading", { name: "Imperyalismo" })).toBeTruthy();
});

test("shows the match at /match and follows the address", () => {
  render(<App />);
  goTo("/match");
  expect(screen.getByRole("status").textContent).toBe("Loading the map…");
  expect(screen.queryByRole("heading")).toBeNull();
  goTo("/");
  expect(screen.getByRole("heading", { name: "Imperyalismo" })).toBeTruthy();
  expect(screen.queryByRole("status")).toBeNull();
});
