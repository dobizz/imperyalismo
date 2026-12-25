import { act, renderHook } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { request } from "../../net/api";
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
    "Mali",
    "Kilwa Sultanate",
    "hungary",
  ]);
});
