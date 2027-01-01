import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { answerWith } from "../features/encyclopedia/testEncyclopedia";
import { FakeResizeObserver } from "../features/match/testResizeObserver";
import { sale, store } from "../features/store/testStore";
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
  vi.stubGlobal("ResizeObserver", FakeResizeObserver);
  answers = {
    "/api/auth/session": { user: alice },
    "/api/auth/logout": { redirect: "/bye" },
    "/api/matches": { open: [], mine: [] },
    "/api/nations": { nations: [] },
    "/api/account/sanctions": { sanctions: [] },
    "/api/admin/cases": { cases: [] },
  };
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
  window.sessionStorage.clear();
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

test("an email stops alerts without asking who is signed in", async () => {
  goTo("/alerts/stop");
  render(<App />);
  expect(screen.getByRole("button", { name: "Stop all emails" })).toBeTruthy();
  expect(request).not.toHaveBeenCalled();
});

test("greets a signed-in player, who can sign out", async () => {
  render(<App />);
  expect(await screen.findByText("Lapulapu")).toBeTruthy();
  expect(screen.queryByRole("link", { name: "Continue with Google" })).toBeNull();
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Sign out" })));
  expect(request).toHaveBeenCalledWith("POST", "/api/auth/logout");
  expect(leave).toHaveBeenCalledWith("/bye");
});

test("asks for nothing more while the player signs out", async () => {
  // The matches never arrive, so the request for them is still under way.
  const matches: (AbortSignal | undefined)[] = [];
  const logout = Promise.withResolvers<{ redirect: string }>();
  vi.mocked(request).mockImplementation((_, path, __, signal) => {
    if (path === "/api/matches") {
      matches.push(signal);
      return new Promise(() => {});
    }
    return path === "/api/auth/logout" ? logout.promise : Promise.resolve(answers[path]);
  });
  render(<App />);
  const button = await screen.findByRole<HTMLButtonElement>("button", { name: "Sign out" });
  // The effect that asks for the matches can run just after the button appears.
  await waitFor(() => expect(matches.map((signal) => signal?.aborted)).toEqual([false]));
  fireEvent.click(button);
  expect(matches.map((signal) => signal?.aborted)).toEqual([true]);
  expect(screen.getByRole("status").textContent).toBe("Signing out…");
  expect(button.disabled).toBe(true);
  await act(async () => document.dispatchEvent(new Event("visibilitychange")));
  await act(async () => logout.resolve({ redirect: "/bye" }));
  expect(matches).toHaveLength(1);
  // The browser may show this page again, if the player comes back to it.
  expect(screen.getByRole("link", { name: "Continue with Google" })).toBeTruthy();
  expect(screen.queryByRole("navigation")).toBeNull();
  expect(screen.queryByRole("status")).toBeNull();
  expect(screen.queryByRole("alert")).toBeNull();
});

test("asks a new player for a name first", async () => {
  answers["/api/auth/session"] = { user: { display_name: "", email: "" } };
  render(<App />);
  expect(await screen.findByText("New player")).toBeTruthy();
  answers["/api/auth/session"] = { user: alice };
  fireEvent.click(screen.getByRole("button", { name: "Save name" }));
  expect(await screen.findByRole("heading", { name: "Matches" })).toBeTruthy();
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
  // The effect that moves the focus can run just after the heading appears.
  await waitFor(() => expect(document.activeElement).toBe(heading));
  expect(screen.queryByRole("navigation")).toBeNull();
  const link = screen.getByRole("link", { name: "Finish signing out" });
  expect(link.getAttribute("href")).toBe("/bye");
});

test("says so when signing out fails", async () => {
  answers["/api/auth/logout"] = new ApiError("internal");
  render(<App />);
  fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));
  const problem = await screen.findByText(/Signing out did not work/);
  expect(problem.getAttribute("role")).toBe("alert");
  expect(leave).not.toHaveBeenCalled();
  // The player is still signed in and can go on, or try again.
  expect(screen.getByRole("heading", { name: "Matches" })).toBeTruthy();
  answers["/api/auth/logout"] = { redirect: "/bye" };
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Sign out" })));
  expect(leave).toHaveBeenCalledWith("/bye");
});

test("recovers when the server comes back", async () => {
  answers["/api/auth/session"] = new ApiError("internal");
  render(<App />);
  expect((await screen.findByRole("alert")).textContent).toMatch("cannot be reached");
  answers["/api/auth/session"] = { user: alice };
  fireEvent.click(screen.getByRole("button", { name: "Try again" }));
  expect(await screen.findByText("Lapulapu")).toBeTruthy();
  expect(screen.queryByText(/cannot be reached/)).toBeNull();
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
  expect(screen.getByRole("heading", { name: "Matches" })).toBeTruthy();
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

const id = "01890a5d-ac96-774b-bcce-b302099a8057";

test("remembers an invitation while the player signs in", async () => {
  answers["/api/auth/session"] = { user: null };
  window.history.replaceState(null, "", `/lobby/${id}#CODE`);
  const { unmount } = render(<App />);
  await screen.findByRole("link", { name: "Continue with Google" });
  unmount();
  // The sign-in service returns the player without the part after "#".
  window.history.replaceState(null, "", `/lobby/${id}`);
  answers["/api/auth/session"] = { user: alice };
  answers[`/api/matches/${id}`] = new ApiError("not_found");
  render(<App />);
  expect(await screen.findByRole("heading", { name: "You are invited to a match" })).toBeTruthy();
  fireEvent.click(screen.getByRole("link", { name: "All matches" }));
  expect(screen.getByRole("link", { name: "Go to that match" })).toBeTruthy();
});

test("opens the results of a match", async () => {
  answers[`/api/matches/${id}/results`] = new ApiError("not_found");
  window.history.replaceState(null, "", `/results/${id}`);
  render(<App />);
  const heading = await screen.findByRole("heading", { name: "The results cannot be shown" });
  expect(heading).toBeTruthy();
});

test("opens the form for a new match and the map of a match", async () => {
  answers[`/api/matches/${id}`] = new ApiError("not_found");
  render(<App />);
  fireEvent.click(await screen.findByRole("link", { name: "Create a match" }));
  const name = screen.getByRole<HTMLInputElement>("textbox", { name: "Name of the match" });
  expect(name.value).toBe("Match of Lapulapu");
  goTo(`/match/${id}`);
  expect((await screen.findByRole("alert")).textContent).toMatch("No such match");
  goTo("/match/nonsense");
  expect(await screen.findByRole("heading", { name: "There is no such page" })).toBeTruthy();
});

test("opens the encyclopedia from the menu, and a page of it by its address", async () => {
  vi.mocked(request).mockImplementation(async (_, path) => answers[path] ?? answerWith(path));
  render(<App />);
  const link = await screen.findByRole("link", { name: "Encyclopedia" });
  await act(async () => fireEvent.click(link));
  expect(window.location.pathname).toBe("/encyclopedia");
  expect(screen.getByRole("searchbox", { name: "Search" })).toBeTruthy();
  await act(async () => fireEvent.click(screen.getByRole("link", { name: "Tea" })));
  expect(window.location.pathname).toBe("/encyclopedia/good/tea");
  expect(screen.getByRole("heading", { name: "Tea" })).toBeTruthy();
});

const CASE = "/admin/cases/01890a5d-ac96-774b-bcce-b302099a8001";

test("only a moderator finds the cases", async () => {
  window.history.replaceState(null, "", "/admin");
  render(<App />);
  expect(await screen.findByRole("heading", { name: "There is no such page" })).toBeTruthy();
  expect(screen.queryByRole("link", { name: "Cases" })).toBeNull();
  goTo(CASE);
  expect(screen.getByRole("heading", { name: "There is no such page" })).toBeTruthy();
  cleanup();

  answers["/api/auth/session"] = { user: { ...alice, moderator: true } };
  answers[`/api${CASE}`] = new ApiError("not_found");
  render(<App />);
  expect(await screen.findByRole("heading", { name: "This case cannot be shown" })).toBeTruthy();
  await act(async () => fireEvent.click(screen.getByRole("link", { name: "Cases" })));
  expect(screen.getByRole("heading", { name: "Cases" })).toBeTruthy();
});

test("a player without a name can open the store, where a subscription can be cancelled", async () => {
  answers["/api/auth/session"] = { user: { display_name: "", email: "" } };
  answers["/api/billing/store"] = store({ sales: [sale()] });
  render(<App />);
  fireEvent.click(await screen.findByRole("link", { name: "Store" }));
  expect(window.location.pathname).toBe("/store");
  expect(await screen.findByRole("button", { name: "Cancel the subscription" })).toBeTruthy();
});

test("a player without a name can still stop an agent, and read the guide", async () => {
  answers["/api/auth/session"] = { user: { display_name: "", email: "" } };
  answers["/api/agents"] = {
    ...{ address: null, client: "imperyalismo-agent", access: false, max_agents: 2, matches: [] },
  };
  window.history.replaceState(null, "", "/agents");
  render(<App />);
  expect(await screen.findByRole("heading", { name: "AI agents" })).toBeTruthy();
  expect(await screen.findByText(/agent access is switched off/)).toBeTruthy();
  fireEvent.click(screen.getByRole("link", { name: "Let an AI agent play for you" }));
  expect(window.location.pathname).toBe("/agents/guide");
  expect(await screen.findByRole("heading", { name: "Connect your agent" })).toBeTruthy();
});

test("a barred player can cancel what they pay for, and buy nothing", async () => {
  answers["/api/auth/session"] = { user: null, barred: true };
  answers["/api/billing/store"] = store({ sales: [sale()] });
  render(<App />);
  expect(await screen.findByRole("button", { name: "Cancel the subscription" })).toBeTruthy();
  expect(screen.queryByRole("button", { name: /Subscribe/ })).toBeNull();
});

test("a barred player reads why, and can sign out", async () => {
  answers["/api/auth/session"] = { user: null, barred: true };
  answers["/api/account/sanctions"] = {
    sanctions: [
      {
        ...{ id: "s1", kind: "ban", reason: "Cheating", starts_at: "2026-10-05T10:00:00Z" },
        ...{ ends_at: null, lifted_at: null, in_force: true, appeal: null },
      },
    ],
  };
  render(<App />);
  expect(await screen.findByText("Reason: Cheating")).toBeTruthy();
  expect(screen.getByRole("heading", { name: "You cannot play now" })).toBeTruthy();
  expect(screen.getAllByRole("link").map((link) => link.textContent)).toEqual([
    "Skip to the content",
  ]);
  expect(vi.mocked(request).mock.calls.map(([, path]) => path)).not.toContain("/api/matches");
  await act(async () => fireEvent.click(screen.getByRole("button", { name: "Sign out" })));
  expect(leave).toHaveBeenCalledWith("/bye");
});
