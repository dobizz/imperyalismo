import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { measureBar } from "./measureBar";
import { FakeResizeObserver } from "./testResizeObserver";

beforeEach(() => void vi.stubGlobal("ResizeObserver", FakeResizeObserver));
afterEach(() => void vi.unstubAllGlobals());

test("the bar says how high it is until it goes away", () => {
  const bar = document.createElement("header");
  let height = 60;
  bar.getBoundingClientRect = () => new DOMRect(8, 8, 300, height);
  const told = () => bar.style.getPropertyValue("--match-bar-height");
  const stop = measureBar(bar);
  expect(told()).toBe("60px");
  height = 108.5;
  FakeResizeObserver.change();
  expect(told()).toBe("108.5px");
  stop();
  expect(FakeResizeObserver.all.size).toBe(0);
});
