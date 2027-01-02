import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import type { Details } from "./lobby";
import { MatchLobby } from "./MatchLobby";
import { ID, match, seat } from "./testMatch";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const API = `/api/matches/${ID}`;
const nations = [
  { key: "mali", name: "Mali" },
  { key: "ming", name: "Ming" },
];

/** Plays the server: "METHOD path" has an answer, and an Error is a refusal. */
let answers: Record<string, unknown>;

beforeEach(() => {
  vi.useFakeTimers();
  answers = { [`GET ${API}`]: match(), "GET /api/nations": { nations } };
  vi.mocked(request).mockImplementation(async (method, path) => {
    const answer = answers[`${method} ${path}`];
    if (answer instanceof Error) {
      throw answer;
    }
    return answer;
  });
  window.history.replaceState(null, "", `/lobby/${ID}`);
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  window.sessionStorage.clear();
  window.history.replaceState(null, "", "/");
});

const settle = () => act(() => vi.advanceTimersByTimeAsync(0));
const nextLook = () => act(() => vi.advanceTimersByTimeAsync(3000));
async function open() {
  const view = render(<MatchLobby id={ID} />);
  await settle();
  return view;
}
async function click(name: string) {
  fireEvent.click(screen.getByRole("button", { name }));
  await settle();
}
const button = (name: string) => screen.queryByRole("button", { name });
const alerts = () =>
  screen
    .queryAllByRole("alert")
    .map((alert) => alert.textContent)
    .join("");
const statuses = () =>
  screen
    .queryAllByRole("status")
    .map((status) => status.textContent)
    .join("");
const guest = (changes: Partial<Details> = {}) =>
  match({
    is_host: false,
    seats: [seat(1, { player: "Alice" }), seat(2, { player: "Bob", you: true })],
    ...changes,
  });
const stranger = () => match({ is_host: false, seats: [seat(1, { player: "Alice" })] });

test("shows who plays and follows them", async () => {
  render(<MatchLobby id={ID} />);
  expect(statuses()).toMatch("Loading");
  await settle();
  expect(document.activeElement).toBe(screen.getByRole("heading", { name: "Friday game" }));
  expect(screen.getByText("7 days · Open to everyone · 2 of 4 seats taken")).toBeTruthy();
  const seats = () => screen.getAllByRole("listitem").map((item) => item.textContent);
  expect(seats()).toEqual(["Alice (you) Random nation", "Player 2 Random nation"]);

  const now = match();
  now.seats.push(seat(3, { player: "Carol", nation: "ming", picked: true }));
  answers[`GET ${API}`] = now;
  await nextLook();
  expect(seats()[2]).toBe("C Carol Ming");
  expect(statuses()).toBe("Carol joined. Carol reserved Ming.");
  // The news stays until there is more.
  await nextLook();
  expect(statuses()).toBe("Carol joined. Carol reserved Ming.");
});

test("everyone goes to the map when the match starts", async () => {
  answers[`GET ${API}`] = guest();
  await open();
  expect(button("Start the match")).toBeNull();
  answers[`GET ${API}`] = guest({ status: "starting" });
  await nextLook();
  expect(window.location.pathname).toBe(`/match/${ID}`);
});

test("the host starts the match, or learns why not", async () => {
  answers[`POST ${API}/start`] = new ApiError("too_few_players");
  await open();
  await click("Start the match");
  expect(alerts()).toMatch("at least 2 players");
  answers[`POST ${API}/start`] = match({ status: "starting" });
  await click("Start the match");
  expect(window.location.pathname).toBe(`/match/${ID}`);
});

test("a match that had started before stays open here", async () => {
  answers[`GET ${API}`] = match({ status: "running", private: true });
  await open();
  expect(window.location.pathname).toBe(`/lobby/${ID}`);
  expect(screen.getByRole("link", { name: "Open the map" }).getAttribute("href")).toBe(
    `/match/${ID}`,
  );
  expect(screen.getByText(/· Private ·/)).toBeTruthy();
  expect(screen.getAllByText("No nation")).toHaveLength(2);
  expect(button("Leave the match")).toBeNull();
});

test.each([
  ["cancelled", "was cancelled"],
  ["finished", "is over"],
] as const)("says that a match is %s", async (status, text) => {
  answers[`GET ${API}`] = guest({ status });
  await open();
  expect(screen.getByText(new RegExp(text))).toBeTruthy();
  expect(button("Leave the match")).toBeNull();
});

test("leads those who played to the results", async () => {
  const results = () => screen.queryByRole("link", { name: "See the results" });
  answers[`GET ${API}`] = guest({ status: "finished", ended_by: "time" });
  await open();
  expect(results()?.getAttribute("href")).toBe(`/results/${ID}`);
  cleanup();
  answers[`GET ${API}`] = guest({ status: "finished" }); // From before there were results.
  await open();
  expect(results()).toBeNull();
});

test("a guest leaves", async () => {
  answers[`GET ${API}`] = guest();
  answers[`DELETE ${API}/seat`] = new ApiError("match_closed");
  await open();
  await click("Leave the match");
  expect(alerts()).toMatch("too late");
  answers[`DELETE ${API}/seat`] = undefined;
  await click("Leave the match");
  expect(window.location.pathname).toBe("/");
});

test("the host confirms before cancelling", async () => {
  await open();
  await click("Cancel the match…");
  expect(document.activeElement).toBe(button("Keep the match"));
  await click("Keep the match");
  expect(button("Cancel it for everyone")).toBeNull();
  await click("Cancel the match…");
  expect(request).not.toHaveBeenCalledWith("DELETE", `${API}/seat`);
  await click("Cancel it for everyone");
  expect(request).toHaveBeenCalledWith("DELETE", `${API}/seat`);
  expect(window.location.pathname).toBe("/");
});

test("reserves a nation", async () => {
  const [alice, other] = [
    seat(1, { player: "Alice", you: true }),
    seat(2, { nation: "mali", picked: true }),
  ];
  answers[`GET ${API}`] = match({ seats: [alice, other] });
  answers[`PUT ${API}/nation`] = match({
    seats: [{ ...alice, nation: "ming", picked: true }, other],
  });
  await open();
  const field = () => screen.getByRole<HTMLSelectElement>("combobox", { name: "Nation" });
  expect(screen.getByRole<HTMLOptionElement>("option", { name: "Mali, taken" }).disabled).toBe(
    true,
  );
  fireEvent.change(field(), { target: { value: "ming" } });
  await click("Reserve");
  expect(request).toHaveBeenCalledWith("PUT", `${API}/nation`, { nation: "ming" });
  expect(field().value).toBe("ming");
  expect(screen.getByText(/Your nation is reserved/)).toBeTruthy();
  expect(statuses()).toMatch("You reserved Ming.");
});

test.each([
  ["premium_required", "You still play: you get a random free nation"],
  ["nation_taken", "Another player has just reserved"],
  ["unknown_nation", "Choose a nation from the list"],
])("explains %s when reserving", async (code, text) => {
  answers[`PUT ${API}/nation`] = new ApiError(code);
  await open();
  await click("Reserve");
  expect(request).toHaveBeenCalledWith("PUT", `${API}/nation`, { nation: "" });
  expect(alerts()).toMatch(text);
  const link = screen.queryByRole("link", { name: "What a free and a premium account give" });
  expect(link?.getAttribute("href")).toBe(code === "premium_required" ? "/store" : undefined);
});

test("names a nation by its key when the list cannot load", async () => {
  answers["GET /api/nations"] = new TypeError("offline");
  answers[`GET ${API}`] = match({ seats: [seat(1, { you: true, nation: "ming", picked: true })] });
  await open();
  expect(screen.getByRole("listitem").textContent).toMatch("ming");
});

test("ignores the nations when it is already closed", async () => {
  const { unmount } = render(<MatchLobby id={ID} />);
  unmount();
  await settle();
  expect(document.body.textContent).toBe("");
});

test("a public match can be looked at and joined", async () => {
  answers[`GET ${API}`] = stranger();
  answers[`POST ${API}/join`] = new ApiError("too_many_matches");
  await open();
  expect(button("Copy link")).toBeNull();
  await click("Join this match");
  expect(alerts()).toMatch("as many active matches");
  answers[`POST ${API}/join`] = guest();
  await click("Join this match");
  expect(request).toHaveBeenCalledWith("POST", `${API}/join`, {});
  expect(button("Leave the match")).toBeTruthy();
  expect(statuses()).toMatch("You joined.");
});

test("an invite link leads into a private match and is then forgotten", async () => {
  window.history.replaceState(null, "", `/lobby/${ID}#CODE`);
  answers[`GET ${API}`] = new ApiError("not_found");
  answers[`POST ${API}/join`] = guest({ private: true });
  await open();
  expect(screen.getByRole("heading", { name: "You are invited to a match" })).toBeTruthy();
  expect(request).not.toHaveBeenCalledWith("POST", `${API}/join`, expect.anything());
  await click("Join this match");
  expect(request).toHaveBeenCalledWith("POST", `${API}/join`, { invite_code: "CODE" });
  expect(screen.getByRole("heading", { name: "Friday game" })).toBeTruthy();
  expect(window.location.hash).toBe("");
  // Only the host knows the code.
  expect(button("Copy link")).toBeNull();
});

test("an invitation that no longer works is forgotten", async () => {
  answers[`GET ${API}`] = new ApiError("not_found");
  answers[`POST ${API}/join`] = new ApiError("match_closed");
  await open();
  expect(screen.getByRole("heading", { name: "This match cannot be shown" })).toBeTruthy();
  // The player opens the link in the same tab.
  act(() => {
    window.history.replaceState(null, "", `/lobby/${ID}#CODE`);
    window.dispatchEvent(new PopStateEvent("popstate"));
  });
  await click("Join this match");
  expect(alerts()).toMatch("too late");
  expect(window.location.hash).toBe("");
});

test("someone who only watched loses sight of a match that starts", async () => {
  answers[`GET ${API}`] = stranger();
  await open();
  answers[`GET ${API}`] = new ApiError("not_found");
  await nextLook();
  expect(screen.getByRole("heading", { name: "This match cannot be shown" })).toBeTruthy();
});

test("offers the invite link and the code", async () => {
  const writeText = vi.fn().mockRejectedValueOnce(new Error("refused"));
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  answers[`GET ${API}`] = match({ private: true, invite_code: "CODE" });
  await open();
  const field = screen.getByRole<HTMLInputElement>("textbox", { name: "Invite link" });
  expect(field.value).toBe(`${window.location.origin}/lobby/${ID}#CODE`);
  expect(screen.getByText("CODE")).toBeTruthy();
  await click("Copy link");
  expect(statuses()).toMatch("copy it yourself");
  expect(field.selectionEnd).toBe(field.value.length);
  await click("Copy link");
  expect(writeText).toHaveBeenLastCalledWith(field.value);
  expect(statuses()).toMatch("Copied.");
});

test("selects the link when it gets the focus", async () => {
  await open();
  const field = screen.getByRole<HTMLInputElement>("textbox", { name: "Invite link" });
  expect(field.value).toBe(`${window.location.origin}/lobby/${ID}`);
  field.setSelectionRange(0, 0);
  fireEvent.focus(field);
  expect(field.selectionEnd).toBe(field.value.length);
});

test("says so when the server cannot be reached, and recovers", async () => {
  answers[`GET ${API}`] = new TypeError("offline");
  await open();
  expect(alerts()).toMatch("cannot be reached");
  answers[`GET ${API}`] = match();
  await nextLook();
  expect(alerts()).toBe("");
  answers[`GET ${API}`] = new ApiError("not_signed_in");
  await nextLook();
  expect(alerts()).toMatch("no longer signed in");
  expect(screen.getByRole("heading", { name: "Friday game" })).toBeTruthy();
});

test("says who has lost and who has won", async () => {
  const seats = [
    seat(1, { player: "Alice", you: true, eliminated: true, elimination: "economic" }),
    seat(2),
  ];
  answers[`GET ${API}`] = match({ status: "running", seats });
  await open();
  expect(document.body.textContent).toContain("You have lost this match.");
  const link = screen.getByRole("link", { name: "See how it ended for you" });
  expect(link.getAttribute("href")).toBe(`/match/${ID}`);
  expect(screen.getAllByRole("listitem")[0]?.textContent).toMatch(/Has lost$/);
  expect(screen.queryByRole("link", { name: "AI agents in your matches" })).toBeNull();
  answers[`GET ${API}`] = match({ status: "finished", seats, winner: 2 });
  await nextLook();
  expect(screen.getAllByRole("listitem")[1]?.textContent).toMatch(/Has won$/);
});

test("a match in progress can be joined late, without a look at who plays", async () => {
  window.history.replaceState(null, "", `/lobby/${ID}#CODE`);
  answers[`GET ${API}`] = match({ is_host: false, status: "running", late_join: true, seats: [] });
  answers[`POST ${API}/join`] = new ApiError("left_match");
  await open();
  expect(screen.getByText(/take over a nation of a computer player/)).toBeTruthy();
  expect(screen.queryByRole("region", { name: "Players" })).toBeNull();
  expect(screen.queryByRole("link", { name: "Open the map" })).toBeNull();
  await click("Join this match");
  expect(alerts()).toBe("You have left this match, so you cannot join it again.");
  expect(window.location.hash).toBe("");
  answers[`POST ${API}/join`] = guest({ status: "running" });
  await click("Join this match");
  expect(window.location.pathname).toBe(`/match/${ID}`);
});

test("says that a match is suspended, until it goes on", async () => {
  const text = /is suspended, because the game was updated.*waits for the operator of the game/;
  answers[`GET ${API}`] = match({ status: "running", suspended: true });
  await open();
  expect(screen.getByText(text)).toBeTruthy();
  expect(screen.getByRole("link", { name: "Open the map" })).toBeTruthy();
  answers[`GET ${API}`] = match({ status: "running" });
  await nextLook();
  expect(screen.queryByText(text)).toBeNull();
});

test("the players of a match in progress can still invite others", async () => {
  const running = { status: "running", late_join: true, private: true } as const;
  answers[`GET ${API}`] = match({ ...running, invite_code: "CODE" });
  await open();
  expect(screen.getByText("CODE")).toBeTruthy();
  expect(screen.getByRole("link", { name: "Open the map" })).toBeTruthy();
  expect(button("Join this match")).toBeNull();
  answers[`GET ${API}`] = match({ ...running, late_join: false, invite_code: "CODE" });
  await nextLook();
  expect(button("Copy link")).toBeNull();
});

test("only somebody in the match can report another player", async () => {
  await open();
  expect(screen.getByText("Report a player")).toBeTruthy();
  cleanup();
  answers[`GET ${API}`] = stranger();
  await open();
  expect(screen.queryByText("Report a player")).toBeNull();
});

test("a tutorial leads to no results and invites nobody", async () => {
  const own = { tutorial: true, private: true, status: "finished", ended_by: "time" } as const;
  answers[`GET ${API}`] = match(own);
  await open();
  expect(document.body.textContent).toContain("Two days at most");
  expect(screen.queryByRole("link", { name: "See the results" })).toBeNull();
  expect(screen.queryByRole("region", { name: "Invite others" })).toBeNull();
});

test("says who may use an agent, and leads the player to their own", async () => {
  answers[`GET ${API}`] = guest({
    seats: [seat(1, { player: "Alice", agent: true }), seat(2, { player: "Bob", you: true })],
  });
  await open();
  const [alice, bob] = screen.getAllByRole("listitem");
  expect(alice?.textContent).toMatch(/May use an AI agent$/);
  expect(bob?.textContent).not.toMatch("agent");
  const link = screen.getByRole("link", { name: "AI agents in your matches" });
  expect(link.getAttribute("href")).toBe("/agents");
});
