import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { STOP_PAGE, StopAlerts } from "./StopAlerts";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
  window.history.replaceState(null, "", "/");
});

const click = () => act(async () => fireEvent.click(screen.getByRole("button")));

test("stops the emails with the secret of the link, once the player says so", async () => {
  window.history.replaceState(null, "", `${STOP_PAGE}#TOKEN`);
  render(<StopAlerts />);
  expect(request).not.toHaveBeenCalled();
  await click();
  expect(request).toHaveBeenCalledExactlyOnceWith("POST", "/api/alerts/stop", { token: "TOKEN" });
  expect(screen.getByRole("status").textContent).toMatch("no more alerts by email");
  expect(screen.queryByRole("button")).toBeNull();
});

test.each([
  [new ApiError("not_found"), "not complete"],
  [new TypeError("offline"), "Please try again"],
])("explains %s", async (error, text) => {
  vi.mocked(request).mockRejectedValue(error);
  render(<StopAlerts />);
  await click();
  expect(screen.getByRole("alert").textContent).toMatch(text);
  expect(screen.getByRole<HTMLButtonElement>("button").disabled).toBe(false);
});
