import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import type { OwnSanction } from "./moderation";
import { OwnSanctions } from "./OwnSanctions";
import { ownSanction } from "./testModeration";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

let sanctions: OwnSanction[];
let refusal: Error | undefined;

beforeEach(() => {
  sanctions = [];
  refusal = undefined;
  vi.mocked(request).mockImplementation(async (method) => {
    if (refusal) {
      throw refusal;
    }
    return method === "GET" ? { sanctions } : undefined;
  });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const open = (all = false) => act(async () => render(<OwnSanctions all={all} />));
const shown = () => screen.queryAllByRole("article").map((one) => one.getAttribute("aria-label"));

test("shows nothing to a player without a sanction", async () => {
  await open(true);
  expect(document.body.textContent).toBe("");
});

test("the home page shows what is in force, and a warning only for a while", async () => {
  sanctions = [
    ownSanction({ id: "a" }),
    ownSanction({ id: "b", kind: "ban", in_force: false }),
    ownSanction({ id: "c", kind: "warning", starts_at: new Date().toISOString() }),
    ownSanction({ id: "d", kind: "warning", starts_at: "2020-01-01T00:00:00Z" }),
  ];
  await open();
  expect(shown()).toEqual(["Muted in the chat", "Warning"]);
  expect(document.body.textContent).toContain("Reason: Insults");
  expect(document.body.textContent).toContain("You cannot send messages in matches.");
  cleanup();
  await open(true);
  expect(shown()).toHaveLength(4);
  expect(document.body.textContent).toContain("This is over.");
});

test.each([
  ["open", /will look at it/],
  ["granted", /was granted/],
  ["rejected", /final/],
] as const)("tells that an appeal is %s, and takes no second one", async (appeal, text) => {
  sanctions = [ownSanction({ appeal })];
  await open();
  expect(screen.getByText(text)).toBeTruthy();
  expect(screen.queryByText("Appeal against this")).toBeNull();
});

test("sends an appeal, or explains why not", async () => {
  sanctions = [ownSanction()];
  await open();
  fireEvent.click(screen.getByText("Appeal against this"));
  fireEvent.change(screen.getByLabelText(/Why is this/), { target: { value: "Not me" } });
  const send = () =>
    act(async () => fireEvent.click(screen.getByRole("button", { name: "Send the appeal" })));
  refusal = new ApiError("not_in_force");
  await send();
  expect(screen.getByRole("alert").textContent).toMatch("over already");
  refusal = undefined;
  await send();
  expect(request).toHaveBeenCalledWith("POST", "/api/account/sanctions/s1/appeal", {
    text: "Not me",
  });
  expect(document.activeElement?.textContent).toBe("Your appeal was sent.");
  expect(screen.queryByRole("button", { name: "Send the appeal" })).toBeNull();
});

test("says so when the decisions cannot be loaded", async () => {
  refusal = new ApiError("internal");
  await open();
  expect(screen.getByRole("alert").textContent).toMatch("could not be loaded");
  refusal = undefined;
  sanctions = [ownSanction()];
  await act(async () => fireEvent.click(screen.getByRole("button")));
  expect(shown()).toHaveLength(1);
});
