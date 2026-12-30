import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { ID } from "../lobby/testMatch";
import { ResultsScreen } from "./ResultsScreen";
import { newResults, place } from "./testResults";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

let answer: unknown;

beforeEach(() => {
  vi.useFakeTimers();
  answer = newResults();
  vi.mocked(request).mockImplementation(async (_, path) => {
    if (path === "/api/nations") {
      return { nations: [{ key: "n1", name: "Ming" }] };
    }
    if (path !== `/api/matches/${ID}/results`) {
      throw new TypeError("offline"); // The catalogue. Everything has a name without it.
    }
    if (answer instanceof Error) {
      throw answer;
    }
    return answer;
  });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.useRealTimers();
});

const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
const asked = () => vi.mocked(request).mock.calls.filter(([, path]) => path.endsWith("/results"));
async function open() {
  const view = render(<ResultsScreen id={ID} />);
  await wait(0);
  return view;
}

test("shows the ranking with the row of the player marked", async () => {
  await open();
  expect(document.activeElement?.textContent).toBe("Results of Friday game");
  expect(document.body.textContent).toContain("Ming has won, led by Player 1.");
  expect(document.body.textContent).toContain("7 days · Ended on day 7");
  const table = within(screen.getByRole("region", { name: "Ranking, table" }));
  const rows = table.getAllByRole("row").map((row) => {
    return [...row.children].map((cell) => cell.textContent);
  });
  expect(rows).toEqual([
    ["Rank", "Nation", "Player", "Economy", "Diplomacy", "Military", "Total", "How it lost"],
    ["1", "Ming Winner", "Player 1", "900", "80", "7", "987", "–"],
    ["2", "n2", "Alice (you)", "500", "0", "0", "500", "–"],
    ["3", "n3", "Bot (hard)", "0", "0", "0", "0", "Went bankrupt. Day 2"],
    [
      "4",
      "n4",
      "Player without a name",
      ...["0", "0", "0", "0"],
      "Became a part of another nation. Day 1",
    ],
    ["4", "n5", "Player 5", "0", "0", "0", "0", "Lost its last province. Day 1"],
  ]);
  expect(table.getAllByRole("row").map((row) => row.className)).toEqual([
    "",
    "",
    "own",
    "",
    "",
    "",
  ]);
  expect(screen.getByRole("link", { name: "Players" }).getAttribute("href")).toBe(`/lobby/${ID}`);
});

test("shows the scores by day as a chart and as a table", async () => {
  await open();
  const chart = screen.getByRole("img", { name: /total score of each nation by day, at most 987/ });
  // The player is on top of the winner, who is on top of the others.
  const lines = [...chart.querySelectorAll("g")];
  expect(lines.map((g) => g.getAttribute("class"))).toEqual([
    ...["other", "other", "other", "winner", "own"],
  ]);
  expect(lines.at(-1)?.querySelector("path")?.getAttribute("d")).toMatch(/^M8\.0 .*L352\.0 /);
  expect(lines[0]?.querySelectorAll("circle")).toHaveLength(1); // One day only.
  expect(document.body.textContent).toContain("Thick line: n2, your nation. Dashed line: Ming");
  const table = screen.getByRole("region", { name: "Total score by day, table" });
  const rows = [...table.querySelectorAll("tbody tr")].map((row) =>
    [...row.children].map((cell) => cell.textContent),
  );
  expect(rows).toEqual([
    ["1", "300", "600", "100", "–", "–"],
    ["2", "987", "500", "–", "–", "–"],
  ]);
});

test("shows a match that the player won, one without a winner, and one without events", async () => {
  const you = place(1, { you: true });
  answer = newResults({
    ranking: [you],
    events: [],
    days: [{ tick: 5, totals: [{ seat_no: 1, total: 0 }] }],
  });
  await open();
  expect(document.body.textContent).toContain("Ming has won, led by you.");
  expect(document.body.textContent).toContain("No nation lost, and the Congress adopted nothing.");
  expect(document.querySelectorAll("circle")).toHaveLength(1);
  cleanup();
  answer = newResults({ winner: null, ended_by: "nobody", days: [], duration_days: null });
  await open();
  expect(document.body.textContent).toContain("Nobody has won. No nation was left.");
  expect(document.body.textContent).toContain("No end · Ended on");
  expect(screen.queryByRole("img")).toBeNull();
});

test("waits for results that are not written yet", async () => {
  answer = new ApiError("no_results");
  await open();
  expect(screen.getByRole("status").textContent).toMatch("Loading the results");
  await wait(1000);
  answer = new TypeError("offline"); // Also while the server restarts.
  await wait(1000);
  expect(screen.queryByRole("alert")).toBeNull();
  answer = newResults();
  await wait(1000);
  expect(asked()).toHaveLength(4);
  expect(screen.getByRole("heading", { name: "Results of Friday game" })).toBeTruthy();
  await wait(60_000);
  expect(asked()).toHaveLength(4);
});

test.each([
  [new ApiError("no_results"), "still goes on"],
  [new TypeError("offline"), "cannot be reached"],
])("stops to ask in the end, and asks again on request: %s", async (error, text) => {
  answer = error;
  await open();
  await wait(60_000);
  expect(asked()).toHaveLength(30);
  expect(screen.getByRole("alert").textContent).toContain(text);
  answer = newResults();
  fireEvent.click(screen.getByRole("button", { name: "Try again" }));
  expect(screen.getByRole("status")).toBeTruthy();
  await wait(0);
  expect(screen.getByRole("heading", { name: "Results of Friday game" })).toBeTruthy();
});

test.each([
  ["not_found", "Only those who played"],
  ["premium_required", "for 30 days after its end"],
])("does not ask again when the player may not see them: %s", async (code, text) => {
  answer = new ApiError(code);
  await open();
  await wait(5000);
  expect(asked()).toHaveLength(1);
  expect(screen.getByRole("alert").textContent).toContain(text);
  expect(screen.queryByRole("button")).toBeNull();
  const link = screen.queryByRole("link", { name: "What a free and a premium account give" });
  expect(link?.getAttribute("href")).toBe(code === "premium_required" ? "/store" : undefined);
});

test("stops when it is closed", async () => {
  const { unmount } = render(<ResultsScreen id={ID} />);
  unmount();
  await wait(5000);
  answer = new ApiError("no_results");
  render(<ResultsScreen id={ID} />).unmount();
  await wait(5000);
  expect(asked()).toHaveLength(2);
});

test("a player without a rank is still in the table", async () => {
  answer = newResults({ ranking: [place(1), place(2, { rank: null }), place(3)] });
  await open();
  const table = within(screen.getByRole("region", { name: "Ranking, table" }));
  const ranks = table.getAllByRole("row").map((row) => row.firstElementChild?.textContent);
  expect(ranks).toEqual(["Rank", "1", "Not ranked", "3"]);
});
