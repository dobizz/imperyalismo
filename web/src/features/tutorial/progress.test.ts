import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { isOffered, stopOffering, useProgress } from "./progress";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  window.localStorage.clear();
});

const start = (match = "a") => renderHook(() => useProgress(match)).result;

test("comes back after a reload, for the same match only", () => {
  const first = start();
  act(() => first.current.finish(["welcome", "trade"]));
  act(() => first.current.hide(true));
  const again = start().current;
  expect([...again.done]).toEqual(["welcome", "trade"]);
  expect(again.hidden).toBe(true);
  const other = start("b").current;
  expect([other.done.size, other.hidden]).toEqual([0, false]);
});

test.each(["{", "null", '{"match":"a"}', '{"match":"a","done":["gone"]}'])(
  "begins anew with %s in the storage",
  (text) => {
    window.localStorage.setItem("imperyalismo.tutorial", text);
    expect([start().current.done.size, start().current.hidden]).toEqual([0, false]);
  },
);

test("works in a browser that refuses storage", () => {
  const refuse = () => {
    throw new Error("refused");
  };
  vi.spyOn(Storage.prototype, "getItem").mockImplementation(refuse);
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(refuse);
  const progress = start();
  act(() => progress.current.finish(["welcome"]));
  expect(progress.current.done.has("welcome")).toBe(true);
  stopOffering();
  expect(isOffered()).toBe(true);
});

test("offers the tutorial until the player has answered", () => {
  expect(isOffered()).toBe(true);
  stopOffering();
  expect(isOffered()).toBe(false);
});
