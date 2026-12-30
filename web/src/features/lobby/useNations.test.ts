import { act, renderHook } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { request } from "../../net/api";
import { mark } from "../encyclopedia/names";
import { useNations } from "./useNations";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

test("names minor nations, and does not offer them", async () => {
  vi.mocked(request).mockResolvedValue({
    nations: [{ key: "mali", name: "Mali" }],
    minor: [{ key: "kilwa", name: "Kilwa Sultanate" }],
  });
  const { result } = renderHook(useNations);
  await act(async () => {});
  expect(result.current.nations.map(({ key }) => key)).toEqual(["mali"]);
  expect(["mali", "kilwa", "hungary"].map(result.current.nationName)).toEqual([
    mark("nation", "mali", "Mali"),
    mark("nation", "kilwa", "Kilwa Sultanate"),
    "hungary",
  ]);
  expect(result.current.nations[0]?.name).toBe(mark("nation", "mali", "Mali"));
});

test("cancels the request when the page goes", async () => {
  vi.mocked(request).mockReturnValue(new Promise(() => {}));
  const { unmount } = renderHook(useNations);
  const signal = vi.mocked(request).mock.lastCall?.[3];
  expect(signal?.aborted).toBe(false);
  unmount();
  expect(signal?.aborted).toBe(true);
});
