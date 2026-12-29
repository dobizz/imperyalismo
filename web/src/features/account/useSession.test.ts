import { act, renderHook } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { useSession } from "./useSession";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

afterEach(() => vi.mocked(request).mockReset());

test.each([
  ["an answer", () => Promise.resolve({ user: { display_name: "Lapulapu", email: "" } })],
  ["a failure", () => Promise.reject(new ApiError("internal"))],
])("%s from before the end does not bring the session back", async (_, answer) => {
  const late = Promise.withResolvers<void>();
  vi.mocked(request).mockReturnValue(late.promise.then(answer));
  const { result } = renderHook(useSession);
  expect(result.current.session.status).toBe("loading");
  act(() => result.current.end());
  await act(async () => late.resolve());
  expect(result.current.session.status).toBe("signed-out");
});
