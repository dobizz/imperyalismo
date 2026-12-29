import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { AlertsForm } from "./AlertsForm";
import type { SentAlertSettings } from "./alertKinds";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const nothing: SentAlertSettings = {
  ...{ email: [], browser: [], quiet: null, time_zone: "" },
  ...{ quiet_seconds: 0, sends_email: true },
};
let sent: SentAlertSettings;
const browser = { permission: "default", requestPermission: vi.fn() };

beforeEach(() => {
  sent = nothing;
  browser.permission = "default";
  browser.requestPermission.mockImplementation(async () => (browser.permission = "granted"));
  vi.stubGlobal("Notification", browser);
  vi.mocked(request).mockImplementation(async (method) => (method === "GET" ? sent : undefined));
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.resetAllMocks();
});

const open = async (email = "alice@example.com") => {
  await act(async () => render(<AlertsForm email={email} />));
};
const group = (name: string) => within(screen.getByRole("group", { name }));
const EMAIL = "Email me while I am away";
const BROWSER = "Notify me in this browser";
const click = (element: HTMLElement) => act(async () => fireEvent.click(element));
const tick = (name: string, words: RegExp) =>
  click(group(name).getByRole("checkbox", { name: words }));
const save = () => click(screen.getByRole("button", { name: "Save alerts" }));
const saved = () =>
  vi
    .mocked(request)
    .mock.calls.filter(([method]) => method === "PUT")
    .at(-1)?.[2];

test("a new player gets nothing, and is not asked for permission", async () => {
  await open();
  const boxes = screen.getAllByRole<HTMLInputElement>("checkbox");
  expect(boxes).toHaveLength(9);
  expect(boxes.some(({ checked }) => checked)).toBe(false);
  expect(group(EMAIL).getByText(/To alice@example.com/)).toBeTruthy();
  expect(browser.requestPermission).not.toHaveBeenCalled();
});

test("saves what the player chooses for each channel", async () => {
  await open();
  await tick(EMAIL, /Wars/);
  await tick(EMAIL, /Sieges/);
  await tick(EMAIL, /Wars/);
  expect(browser.requestPermission).not.toHaveBeenCalled();
  await tick(BROWSER, /Proposals/);
  await tick(BROWSER, /Insolvency/);
  expect(browser.requestPermission).toHaveBeenCalledOnce();
  await save();
  const time_zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  expect(saved()).toEqual({
    email: ["siege"],
    browser: ["proposal", "insolvency"],
    quiet: null,
    time_zone,
  });
  expect(screen.getByRole("status").textContent).toBe("Saved.");
  await tick(BROWSER, /Proposals/);
  expect(screen.getByRole("status").textContent).toBe("");
  expect(browser.requestPermission).toHaveBeenCalledOnce();
});

test("saves quiet hours in the time zone of the player", async () => {
  sent = { ...nothing, time_zone: "Asia/Manila" };
  await open();
  await click(screen.getByRole("checkbox", { name: "Send nothing at night" }));
  fireEvent.change(screen.getByLabelText("From"), { target: { value: "23:30" } });
  fireEvent.change(screen.getByLabelText("Until"), { target: { value: "06:15" } });
  await save();
  const quiet = { from: "23:30", until: "06:15" };
  expect(saved()).toEqual({ email: [], browser: [], quiet, time_zone: "Asia/Manila" });
  fireEvent.change(screen.getByLabelText("Time zone"), { target: { value: "UTC" } });
  await save();
  expect(saved()).toMatchObject({ quiet, time_zone: "UTC" });
  await click(screen.getByRole("checkbox", { name: "Send nothing at night" }));
  await save();
  expect(saved()).toMatchObject({ quiet: null });
});

test("says why a channel does not work", async () => {
  sent = { ...nothing, sends_email: false };
  browser.requestPermission.mockImplementation(async () => (browser.permission = "denied"));
  await open();
  expect(group(EMAIL).getByText(/does not send emails yet/)).toBeTruthy();
  await tick(BROWSER, /Wars/);
  expect(group(BROWSER).getByText(/blocks notifications/)).toBeTruthy();
  cleanup();
  sent = { ...nothing, browser: ["war"] };
  browser.permission = "default";
  await open("");
  expect(group(EMAIL).getByText(/no email address/)).toBeTruthy();
  expect(group(BROWSER).getByText(/has not allowed/)).toBeTruthy();
  cleanup();
  // @ts-expect-error: a browser without notifications has no such name.
  delete window.Notification;
  await open();
  expect(group(BROWSER).getByText(/cannot show/)).toBeTruthy();
});

test.each([
  [new ApiError("invalid_settings"), "two different times"],
  [new ApiError("not_signed_in"), "no longer signed in"],
  [new TypeError("offline"), "could not be saved"],
])("explains %s", async (error, text) => {
  await open();
  vi.mocked(request).mockRejectedValue(error);
  await save();
  expect(screen.getByRole("alert").textContent).toMatch(text);
  expect(screen.getByRole<HTMLButtonElement>("button").disabled).toBe(false);
});

test("says when the choices cannot be loaded, but not when the page has gone", async () => {
  vi.mocked(request).mockRejectedValue(new ApiError("internal"));
  await open();
  expect(screen.getByRole("alert").textContent).toMatch("could not be loaded");
  const answer = Promise.withResolvers<never>();
  vi.mocked(request).mockReturnValue(answer.promise);
  await open();
  cleanup();
  await act(async () => answer.reject(new DOMException("gone", "AbortError")));
  expect(screen.queryByRole("alert")).toBeNull();
});
