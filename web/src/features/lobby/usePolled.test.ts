import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { usePolled } from "./usePolled";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

let hidden = false;

beforeEach(() => {
  vi.useFakeTimers();
  hidden = false;
  vi.spyOn(document, "hidden", "get").mockImplementation(() => hidden);
  let n = 0;
  vi.mocked(request).mockImplementation(async () => ++n);
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.mocked(request).mockReset();
});

const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
const calls = () => vi.mocked(request).mock.calls.length;
const poll = () => renderHook(() => usePolled<number>("/api/x", 1000));

function show(visible: boolean) {
  hidden = !visible;
  return act(async () => void document.dispatchEvent(new Event("visibilitychange")));
}

test("asks again after each pause", async () => {
  const { result, unmount } = poll();
  expect(result.current.data).toBeUndefined();
  await pass(0);
  expect(result.current.data).toBe(1);
  await pass(999);
  expect(calls()).toBe(1);
  await pass(1);
  expect(result.current.data).toBe(2);
  unmount();
  await pass(5000);
  expect(calls()).toBe(2);
});

test("rests while the tab is hidden and asks at once when it is back", async () => {
  const { result } = poll();
  await pass(0);
  await show(false);
  await pass(60_000);
  expect(calls()).toBe(1);
  await show(true);
  expect(result.current.data).toBe(2);
  await pass(1000);
  expect(calls()).toBe(3);
});

test("stops when the tab is hidden during a request", async () => {
  poll();
  hidden = true;
  await pass(60_000);
  expect(calls()).toBe(1);
});

test("keeps the last answer and goes on when the server cannot be reached", async () => {
  const { result } = poll();
  await pass(0);
  const error = new TypeError("offline");
  vi.mocked(request).mockRejectedValueOnce(error);
  await pass(1000);
  expect(result.current).toMatchObject({ data: 1, error });
  await pass(1000);
  expect(result.current).toMatchObject({ data: 2 });
  expect(result.current.error).toBeUndefined();
});

test("stops after a refusal", async () => {
  vi.mocked(request).mockRejectedValueOnce(new ApiError("not_found"));
  const { result } = poll();
  await pass(60_000);
  expect(calls()).toBe(1);
  expect(result.current.error).toEqual(new ApiError("not_found"));
});

test("an update wins over a request that was already under way", async () => {
  const { result } = poll();
  await pass(0);
  let answer = (_: number) => {};
  vi.mocked(request).mockReturnValueOnce(
    new Promise((resolve) => {
      answer = resolve;
    }),
  );
  await pass(1000);
  act(() => result.current.update(50));
  await act(async () => answer(40));
  expect(result.current.data).toBe(50);
  await pass(1000);
  expect(result.current.data).toBe(2);
});

test("cancels a request that nobody waits for any more, and ignores its answer", async () => {
  const signals: (AbortSignal | undefined)[] = [];
  vi.mocked(request).mockImplementation((_, __, ___, signal) => {
    signals.push(signal);
    return new Promise((_, reject) => {
      signal?.addEventListener("abort", () => reject(signal.reason));
    });
  });
  const aborted = () => signals.map((signal) => signal?.aborted);
  const { result, unmount } = poll();
  expect(aborted()).toEqual([false]);
  await show(true);
  expect(aborted()).toEqual([true, false]);
  await act(async () => result.current.update(50));
  expect(aborted()).toEqual([true, true]);
  expect(result.current).toMatchObject({ data: 50 });
  expect(result.current.error).toBeUndefined();
  await pass(1000);
  unmount();
  expect(aborted()).toEqual([true, true, true]);
  await pass(60_000);
  expect(signals).toHaveLength(3);
});
