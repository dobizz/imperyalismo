import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { CaseScreen } from "./CaseScreen";
import type { Appeal, Case, Evidence } from "./moderation";
import { ACCOUNT, MATCH, newCase, report, sanction, signal } from "./testModeration";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const API = `/api/admin/cases/${ACCOUNT}`;
const NOW = "2026-10-05T10:00:00Z";
let shown: Case | Error;
let evidence: Evidence | Error;
let refusal: Error | undefined;

beforeEach(() => {
  shown = newCase();
  evidence = {
    match: MATCH,
    tick: 900,
    log_gone: false,
    seat_no: 2,
    nation: "ming",
    hashes: 3,
    commands: [
      {
        source: "browser",
        count: 1200,
        first_tick: 5,
        last_tick: 800,
        first_at: NOW,
        last_at: NOW,
      },
    ],
    chat: [
      { private: true, text: "I know where you live", sent_at: NOW },
      { private: false, text: "<b>Hello</b>", sent_at: NOW },
    ],
  };
  refusal = undefined;
  vi.mocked(request).mockImplementation(async (method, path) => {
    if (path === "/api/nations") {
      return { nations: [{ key: "ming", name: "Ming" }] };
    }
    const answer = method === "POST" ? refusal : path === API ? shown : evidence;
    if (answer instanceof Error) {
      throw answer;
    }
    return answer;
  });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

const open = () => act(async () => render(<CaseScreen account={ACCOUNT} />));
const click = (name: string | RegExp) =>
  act(async () => fireEvent.click(screen.getByRole("button", { name })));
const posted = () => vi.mocked(request).mock.calls.filter(([method]) => method === "POST");
const appeal = (changes: Partial<Appeal> = {}): Appeal => ({
  id: "a1",
  text: "Not me",
  status: "open",
  created_at: NOW,
  decided_at: null,
  ...changes,
});

test("shows a case with nothing in it", async () => {
  await open();
  expect(document.activeElement?.textContent).toBe("Case of Mallory");
  expect(screen.getByText(/^Can play · Account since/)).toBeTruthy();
  expect(screen.queryByRole("heading", { name: "Evidence" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Mark all as looked at" })).toBeNull();
});

test("a case that is missing and one that is not for this moderator look the same", async () => {
  shown = new ApiError("not_found");
  await open();
  expect(screen.getByRole("alert").textContent).toMatch("no such player, or you cannot open");
});

test("closes a report, and tells the outcome", async () => {
  shown = newCase({ reports: [report(), report({ id: "r2", own: true, reporter: null })] });
  await open();
  const reports = within(screen.getByRole("region", { name: "Reports" }));
  expect(reports.getAllByRole("button")).toHaveLength(2);
  expect(reports.getByText(/You made this report/)).toBeTruthy();
  shown = newCase({ reports: [report({ status: "dismissed" })] });
  await click("Dismiss: the report by Bob");
  expect(posted()).toEqual([["POST", `${API}/reports/r1/decision`, { actioned: false }]]);
  expect(document.activeElement?.textContent).toBe("The report is closed.");
  expect(reports.queryAllByRole("button")).toHaveLength(0);
  expect(reports.getByText("Dismissed")).toBeTruthy();
});

test("explains a refusal, and keeps the case", async () => {
  shown = newCase({ reports: [report()] });
  refusal = new ApiError("already_decided");
  await open();
  await click("Acted on: the report by Bob");
  expect(screen.getByRole("alert").textContent).toMatch("decided this already");
  refusal = undefined;
  shown = new TypeError("offline");
  await click("Acted on: the report by Bob");
  expect(screen.getByRole("alert").textContent).toMatch(/may be old.*cannot be reached/);
  expect(screen.getByRole("heading", { name: "Case of Mallory" })).toBeTruthy();
});

test("marks the new signals as looked at", async () => {
  shown = newCase({
    signals: [signal(), signal({ id: "g2", reviewed: true, match: null }), signal({ id: "g3" })],
  });
  await open();
  const signals = within(screen.getByRole("region", { name: "Signals" }));
  expect(signals.getAllByText("hours: 72, commands: 1,234")).toHaveLength(3);
  expect(signals.getByText(/The match is gone/)).toBeTruthy();
  await click("Mark all as looked at");
  expect(posted()).toEqual([["POST", `${API}/signals/review`, { signals: ["g1", "g3"] }]]);
});

test("loads the evidence of a match only when asked", async () => {
  shown = newCase({ reports: [report()], signals: [signal()] });
  await open();
  const asked = () =>
    vi.mocked(request).mock.calls.filter(([, path]) => path === `${API}/matches/${MATCH.id}`);
  expect(asked()).toHaveLength(0);
  await click("Show the evidence from Friday game");
  expect(asked()).toHaveLength(1);
  const region = screen.getByRole("region", { name: "Evidence from Friday game" });
  expect(region.textContent).toContain("Match: finished, tick 900. Seat 2, Ming.");
  expect(region.textContent).toContain("1,200 orders by browser, from tick 5");
  expect(region.textContent).toContain(`go run ./cmd/replay ${MATCH.id}`);
  expect(region.textContent).toMatch(/ · Private I know where you live/);
  expect(region.textContent).toContain("<b>Hello</b>"); // As text.
  await click("Hide the evidence from Friday game");
  expect(screen.queryByRole("region", { name: "Evidence from Friday game" })).toBeNull();
});

test.each([
  [
    "a match long over",
    { log_gone: true, seat_no: null, chat: [], commands: [] },
    /left it.*removed/,
  ],
  ["a match in the lobby", { nation: null, chat: [] }, /Seat 2, no nation yet/],
])("shows the evidence of %s", async (_, changes, text) => {
  shown = newCase({ reports: [report()] });
  evidence = { ...(evidence as Evidence), ...changes };
  await open();
  await click(/^Show the evidence/);
  const region = screen.getByRole("region", { name: "Evidence from Friday game" });
  expect(region.textContent).toMatch(text);
  expect(region.textContent).toContain("None.");
});

test("says that the evidence cannot be shown", async () => {
  shown = newCase({ reports: [report()] });
  evidence = new ApiError("not_found");
  await open();
  await click(/^Show the evidence/);
  expect(screen.getByText(/no such player, or you cannot open/)).toBeTruthy();
});

const choose = (kind: string) =>
  fireEvent.change(screen.getByLabelText("Sanction"), { target: { value: kind } });
const reason = () => screen.getByLabelText<HTMLTextAreaElement>("Reason");

test("issues a sanction with a length only where one fits", async () => {
  await open();
  expect(screen.queryByLabelText(/^Days/)).toBeNull();
  choose("suspension");
  expect(screen.getByLabelText<HTMLInputElement>("Days").required).toBe(true);
  fireEvent.change(screen.getByLabelText("Days"), { target: { value: "7" } });
  fireEvent.change(reason(), { target: { value: "Cheating" } });
  refusal = new ApiError("invalid_sanction");
  await click("Issue the sanction");
  expect(screen.getByRole("alert").textContent).toMatch("1 to 365 days");
  expect(reason().value).toBe("Cheating");
  refusal = undefined;
  await click("Issue the sanction");
  expect(posted().at(-1)).toEqual([
    "POST",
    `${API}/sanctions`,
    { kind: "suspension", reason: "Cheating", days: 7 },
  ]);
  expect(reason().value).toBe("");

  choose("unranked");
  expect(screen.getByLabelText<HTMLInputElement>(/^Days, or empty/).required).toBe(false);
  fireEvent.change(reason(), { target: { value: "Bots" } });
  await click("Issue the sanction");
  expect(posted().at(-1)?.[2]).toEqual({ kind: "unranked", reason: "Bots", days: null });
});

test("lifts a sanction and decides about an appeal, but not one against an own sanction", async () => {
  shown = newCase({
    status: "banned",
    sanctions: [
      sanction({ kind: "ban", appeal: appeal() }),
      sanction({ id: "s2", kind: "unranked", own: true, appeal: appeal({ id: "a2" }) }),
      sanction({ id: "s3", kind: "warning", in_force: false, lifted_at: NOW, issued_by: null }),
    ],
  });
  await open();
  const sanctions = within(screen.getByRole("region", { name: "Sanctions" }));
  expect(sanctions.getAllByRole("button", { name: /^Lift/ })).toHaveLength(2);
  expect(sanctions.getAllByRole("button", { name: /^(Grant|Reject)/ })).toHaveLength(2);
  expect(sanctions.getByText(/You issued this sanction/)).toBeTruthy();
  await click("Grant and lift the sanction: the appeal against: Banned");
  await click("Reject: the appeal against: Banned");
  await click("Lift the sanction: Removed from the ranking");
  expect(posted().map(([, path, body]) => [path, body])).toEqual([
    [`${API}/appeals/a1/decision`, { granted: true }],
    [`${API}/appeals/a1/decision`, { granted: false }],
    [`${API}/sanctions/s2/lift`, {}],
  ]);
});

test("shows the history", async () => {
  shown = newCase({
    history: [
      {
        action: "sanction.issue",
        actor: "Mod",
        details: { kind: "ban", days: 0 },
        created_at: NOW,
      },
      { action: "role.set", actor: null, details: { role: "player" }, created_at: NOW },
      {
        action: "entitlement.grant",
        actor: null,
        details: { key: "nation_pick", ends_at: null },
        created_at: NOW,
      },
    ],
  });
  await open();
  const lines = within(screen.getByRole("region", { name: "History" })).getAllByRole("listitem");
  expect(lines[0]?.textContent).toMatch(/Mod: Issued a sanction kind: Banned, days: 0$/);
  expect(lines[1]?.textContent).toMatch(/–: An operator changed the role role: player$/);
  expect(lines[2]?.textContent).toMatch(/–: An operator gave a paid right key: nation pick$/);
});
