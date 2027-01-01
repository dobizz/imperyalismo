import { act, cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import type { Agents } from "./agents";
import { GuideScreen } from "./GuideScreen";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

beforeEach(() => {
  vi.useFakeTimers();
});
afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

const ADDRESS = "https://play.example/mcp";
async function open(answer: Partial<Agents> | Error) {
  vi.mocked(request).mockImplementation(async () => {
    if (answer instanceof Error) {
      throw answer;
    }
    return { address: ADDRESS, client: "some-agent", access: true, matches: [], ...answer };
  });
  render(<GuideScreen />);
  expect(screen.getByRole("status").textContent).toMatch("Loading the guide");
  await act(() => vi.advanceTimersByTimeAsync(0));
}
const textOf = (name: string) => screen.getByRole("region", { name }).textContent;

test("has the address and the client ID of the server, also in the commands", async () => {
  await open({});
  expect(document.activeElement?.textContent).toBe("Let an AI agent play for you");
  const cells = screen.getAllByRole("cell").map((cell) => cell.textContent);
  expect(cells).toEqual(expect.arrayContaining([ADDRESS, "some-agent"]));
  const connect = textOf("Connect your agent");
  expect(connect).toContain(
    `claude mcp add-json --scope user imperyalismo '{"type":"http","url":"${ADDRESS}","oauth":{"clientId":"some-agent","scopes":"game:read game:economy"}}'`,
  );
  expect(connect).toContain(
    `codex mcp add imperyalismo --url ${ADDRESS} --oauth-client-id some-agent`,
  );
  expect(connect).toContain(`--server-url ${ADDRESS} --transport http --client-id some-agent`);
  expect(document.body.textContent).not.toContain("imperyalismo-agent");
  expect(screen.queryByText(/is switched off\. You can still/, { selector: ".notice" })).toBeNull();
});

test("every link inside leads to a heading that can take the focus", async () => {
  await open({});
  const inside = [...document.querySelectorAll<HTMLAnchorElement>('a[href^="#"]')];
  expect(inside.length).toBeGreaterThan(12);
  for (const link of inside) {
    const target = document.getElementById(link.hash.slice(1));
    expect(target?.textContent).toBe(link.textContent);
    expect(target?.tabIndex).toBe(-1);
  }
  const first = screen.getAllByRole("link", { name: "AI agents" })[0];
  expect(first?.getAttribute("href")).toBe("/agents");
  expect(screen.getByRole("link", { name: "Store" }).getAttribute("href")).toBe("/store");
});

test("has the limits, the refusals and an example to copy", async () => {
  await open({});
  const limits = within(screen.getByRole("region", { name: "Limits" }));
  expect(limits.getAllByRole("row").map((row) => row.textContent)).toEqual(
    expect.arrayContaining([
      "Questions, which are all tools that only read20every second",
      "Calls of any kind, over all your matches40every 0.25 seconds",
    ]),
  );
  expect(textOf("The game refuses a call")).toContain("403 foreign_origin, 413 too_large");
  const lines = textOf("An example to begin with")?.split("\n") ?? [];
  expect(lines).toContain("- Try an order with dry_run before you give it.");
  expect(lines).toContain("4. Tell me in two sentences what you did and why.");
});

test("says nothing of what only developers can do", async () => {
  await open({});
  expect(document.body.textContent).not.toMatch(
    /\bmake (setup|dev|up|identity)\b|localhost|\.env|go run|USER_ID/,
  );
});

test("can be read while agent access is switched off, without an address", async () => {
  await open({ address: null, access: false });
  expect(document.querySelector(".notice")?.textContent).toMatch("agent access is switched off");
  expect(textOf("Connect your agent")).toContain("--url ADDRESS-FOR-AGENTS");
});

test.each([
  [new TypeError("offline"), "cannot be reached"],
  [new ApiError("not_signed_in"), "no longer signed in"],
])("says why there is no guide: %s", async (error, words) => {
  await open(error);
  expect(screen.getByRole("alert").textContent).toMatch(words);
  expect(screen.queryByRole("heading", { name: "Limits" })).toBeNull();
});
