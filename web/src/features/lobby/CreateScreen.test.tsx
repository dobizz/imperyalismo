import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { CreateScreen } from "./CreateScreen";
import { ID, match } from "./testMatch";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

beforeEach(() => {
  vi.mocked(request).mockReset();
  vi.mocked(request).mockResolvedValue(match());
  render(<CreateScreen playerName="Alice" />);
});

afterEach(() => {
  cleanup();
  window.history.replaceState(null, "", "/");
});

const button = () => screen.getByRole<HTMLButtonElement>("button", { name: "Create match" });
const submit = () => act(async () => void fireEvent.click(button()));
const choose = (label: string | RegExp, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });

test("creates a public match from the suggested settings", async () => {
  await submit();
  expect(request).toHaveBeenCalledExactlyOnceWith("POST", "/api/matches", {
    name: "Match of Alice",
    duration_days: 7,
    max_seats: 8,
    private: false,
    bots: [],
  });
  expect(window.location.pathname).toBe(`/lobby/${ID}`);
});

test("sends every choice", async () => {
  choose("Name of the match", " Mine ");
  choose("Length", "");
  choose(/^Seats/, "16");
  fireEvent.click(screen.getByLabelText("Only people with the invite link"));
  choose("Easy", "1");
  choose("Insane", "2");
  await submit();
  expect(request).toHaveBeenCalledExactlyOnceWith("POST", "/api/matches", {
    name: " Mine ",
    duration_days: null,
    max_seats: 16,
    private: true,
    bots: ["easy", "insane", "insane"],
  });
});

test.each([
  ["premium_required", "without an end"],
  ["invalid_bots", "too many bots"],
  ["too_many_matches", "as many active matches"],
])("explains %s and lets the player try again", async (code, text) => {
  vi.mocked(request).mockRejectedValue(new ApiError(code));
  await submit();
  expect(screen.getByRole("alert").textContent).toMatch(text);
  expect(button().disabled).toBe(false);
  expect(window.location.pathname).toBe("/");
  const link = screen.queryByRole("link", { name: "What a free and a premium account give" });
  expect(link?.getAttribute("href")).toBe(code === "premium_required" ? "/store" : undefined);
});
