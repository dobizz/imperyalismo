import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { CasesScreen } from "./CasesScreen";
import type { CaseSummary } from "./moderation";
import { ACCOUNT } from "./testModeration";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

let answers: Record<string, unknown>;
const one: CaseSummary = {
  account: ACCOUNT,
  name: "Mallory",
  reports: 2,
  signals: 1,
  weight: 40,
  appeals: 1,
  since: "2026-10-05T10:00:00Z",
};

beforeEach(() => {
  answers = { "/api/admin/cases": { cases: [] } };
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

const open = () => act(async () => render(<CasesScreen />));
const click = (name: string) =>
  act(async () => fireEvent.click(screen.getByRole("button", { name })));

test("lists what is waiting, and looks again only when asked", async () => {
  await open();
  expect(screen.getByText("Nothing is waiting.")).toBeTruthy();
  answers["/api/admin/cases"] = {
    cases: [one, { ...one, account: "x", name: null, reports: 0, signals: 0, appeals: 2 }],
  };
  await click("Look again");
  const items = screen.getAllByRole("listitem").map((item) => item.textContent);
  expect(items[0]).toMatch(/^Mallory1 appeal · 2 reports · 1 signal of weight 40 · since /);
  expect(items[1]).toMatch(/^Player without a name2 appeals · since /);
  expect(screen.getByRole("link", { name: "Open the case: Mallory" }).getAttribute("href")).toBe(
    `/admin/cases/${ACCOUNT}`,
  );
});

test("finds a player by name", async () => {
  await open();
  answers["/api/admin/accounts/find"] = new ApiError("not_found");
  fireEvent.change(screen.getByLabelText("Name of a player"), { target: { value: "Mallory" } });
  await click("Find");
  expect(screen.getByText(/no such player/)).toBeTruthy();
  answers["/api/admin/accounts/find"] = { account: ACCOUNT };
  await click("Find");
  expect(request).toHaveBeenLastCalledWith("POST", "/api/admin/accounts/find", {
    name: "Mallory",
  });
  expect(window.location.pathname).toBe(`/admin/cases/${ACCOUNT}`);
});

test("says that the server cannot be reached", async () => {
  answers["/api/admin/cases"] = new TypeError("offline");
  await open();
  expect(screen.getByText(/cannot be reached/)).toBeTruthy();
});
