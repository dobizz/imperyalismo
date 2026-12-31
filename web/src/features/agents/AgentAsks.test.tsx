import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { request } from "../../net/api";
import { AgentAsks } from "./AgentAsks";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

afterEach(cleanup);

test.each([
  [0, null],
  [2, "/agents"],
])("points to the page where %i requests wait", async (waiting, page) => {
  vi.mocked(request).mockResolvedValue({ waiting });
  render(<AgentAsks match="m1" />);
  await vi.waitFor(() => expect(request).toHaveBeenCalled());
  const link = page
    ? await screen.findByRole("link", { name: "Your agent asks you something" })
    : screen.queryByRole("link");
  expect(link?.getAttribute("href") ?? null).toBe(page);
  expect(vi.mocked(request).mock.calls[0]?.[1]).toBe("/api/agents/matches/m1/requests");
});
