import { expect, test, vi } from "vitest";
import { FakeResizeObserver } from "../match/testResizeObserver";
import { measureGuide } from "./measureGuide";

test("keeps the height of the guide on what lies around it, for as long as it is there", () => {
  vi.stubGlobal("ResizeObserver", FakeResizeObserver);
  const around = document.createElement("div");
  const guide = around.appendChild(document.createElement("section"));
  let height = 120.5;
  guide.getBoundingClientRect = () => ({ height }) as DOMRect;
  const stop = measureGuide(guide);
  const kept = () => around.style.getPropertyValue("--guide-height");
  expect(kept()).toBe("120.5px");
  height = 80;
  FakeResizeObserver.change();
  expect(kept()).toBe("80px");
  stop();
  expect(kept()).toBe("");
  expect(FakeResizeObserver.all.size).toBe(0);
  vi.unstubAllGlobals();
});
