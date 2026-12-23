import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../net/api";
import { leave } from "../net/leave";
import { App } from "./App";

vi.mock("../game/startGame", () => ({ startGame: vi.fn() }));
vi.mock("../net/leave", () => ({ leave: vi.fn() }));
vi.mock("../net/api", async (original) => ({
  ...(await original<typeof import("../net/api")>()),
  request: vi.fn(),
}));

const alice = { display_name: "Lapulapu", email: "alice@example.com" };

/** Plays the server: each path has an answer, and an Error is a refusal. */
let answers: Record<string, unknown>;

beforeEach(() => {
  answers = { "/api/auth/session": { user: alice }, "/api/auth/logout": { redirect: "/bye" } };
  vi.mocked(request).mockImplementation(async (_, path) => {
    const answer = answers[path];
    if (answer instanceof Error) {
      throw answer;
    }
    return answer;
  });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  window.history.replaceState(null, "", "/");
});

function goTo(path: string) {
  act(() => {
    window.history.replaceState(null, "", path);
    window.dispatchEvent(new PopStateEvent("popstate"));
  });
}

test("offers to sign in when signed out", async () => {
  answers["/api/auth/session"] = { user: null };
  render(<App />);
  expect(screen.getByRole("heading", { name: "Imperyalismo" })).toBeTruthy();
  expect(screen.getByRole("status").textContent).toMatch("Checking");
  expect(await screen.findByRole("link", { name: "Continue with Google" })).toBeTruthy();
  expect(screen.queryByRole("status")).toBeNull();
  expect(screen.queryByRole("navigation")).toBeNull();
});

test("greets a signed-in player, who can sign out", async () => {
  render(<App />);
  expect(await screen.findByText("Lapulapu")).toBeTruthy();
  expect(screen.queryByRole("link", { name: "Continue with Google" })).toBeNull();
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Sign out" })));
  expect(request).toHaveBeenCalledWith("POST", "/api/auth/logout");
  expect(leave).toHaveBeenCalledWith("/bye");
});

test("asks a new player for a name first", async () => {
  answers["/api/auth/session"] = { user: { display_name: "", email: "" } };
  render(<App />);
  expect(await screen.findByText("New player")).toBeTruthy();
  answers["/api/auth/session"] = { user: alice };
  fireEvent.click(screen.getByRole("button", { name: "Save name" }));
  expect(await screen.findByRole("heading", { name: "Welcome" })).toBeTruthy();
  expect(screen.getByText("Lapulapu")).toBeTruthy();
});

test("says goodbye after deleting an account, even one without a name", async () => {
  answers["/api/auth/session"] = { user: { display_name: "", email: "" } };
  answers["/api/account/delete"] = { redirect: "/bye" };
  render(<App />);
  fireEvent.click(await screen.findByRole("link", { name: "Account" }));
  expect(window.location.pathname).toBe("/account");
  fireEvent.click(screen.getByRole("button", { name: "Delete my account" }));
  const heading = await screen.findByRole("heading", { name: "Your account is deleted" });
  expect(document.activeElement).toBe(heading);
  expect(screen.queryByRole("navigation")).toBeNull();
  const link = screen.getByRole("link", { name: "Finish signing out" });
  expect(link.getAttribute("href")).toBe("/bye");
});

test("says so when signing out fails", async () => {
  answers["/api/auth/logout"] = new ApiError("internal");
  render(<App />);
  fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));
  expect((await screen.findByRole("alert")).textContent).toMatch("Signing out did not work");
  expect(leave).not.toHaveBeenCalled();
});

test("recovers when the server comes back", async () => {
  answers["/api/auth/session"] = new ApiError("internal");
  render(<App />);
  expect((await screen.findByRole("alert")).textContent).toMatch("cannot be reached");
  answers["/api/auth/session"] = { user: alice };
  fireEvent.click(screen.getByRole("button", { name: "Try again" }));
  expect(await screen.findByText("Lapulapu")).toBeTruthy();
  expect(screen.queryByRole("alert")).toBeNull();
});

test("links change the page without loading it again", async () => {
  window.history.replaceState(null, "", "/nowhere");
  render(<App />);
  expect(await screen.findByRole("heading", { name: "There is no such page" })).toBeTruthy();
  const home = screen.getByRole("link", { name: "Home" });
  // A click with a modifier key belongs to the browser. Stop jsdom, which cannot follow links.
  const stop = (event: Event) => event.preventDefault();
  window.addEventListener("click", stop, { once: true });
  fireEvent.click(home, { ctrlKey: true });
  expect(window.location.pathname).toBe("/nowhere");
  fireEvent.click(home);
  expect(window.location.pathname).toBe("/");
  expect(screen.getByRole("heading", { name: "Welcome" })).toBeTruthy();
});

test("shows the match at /match and follows the address", async () => {
  render(<App />);
  goTo("/match");
  expect(screen.getByRole("status").textContent).toBe("Loading the map…");
  expect(screen.queryByRole("heading")).toBeNull();
  goTo("/");
  expect(screen.getByRole("heading", { name: "Imperyalismo" })).toBeTruthy();
  expect(await screen.findByText("Lapulapu")).toBeTruthy();
});
