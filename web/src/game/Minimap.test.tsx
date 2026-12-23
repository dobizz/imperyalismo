import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { EventBridge } from "./bridge";
import { Minimap } from "./Minimap";

afterEach(cleanup);

function show() {
  const bridge = new EventBridge();
  const onCentre = vi.fn();
  bridge.on("centreOn", onCentre, new AbortController().signal);
  const { unmount } = render(<Minimap bridge={bridge} />);
  act(() => bridge.emit("overview", "data:image/png;base64,AA"));
  const minimap = screen.getByLabelText("Minimap");
  minimap.setPointerCapture = vi.fn();
  minimap.getBoundingClientRect = () => new DOMRect(100, 50, 200, 100);
  return { bridge, minimap, onCentre, unmount };
}

test("is hidden until there is a map", () => {
  render(<Minimap bridge={new EventBridge()} />);
  expect(screen.queryByLabelText("Minimap")).toBeNull();
});

test("shows the parts of the map on the screen", () => {
  const { bridge } = show();
  act(() =>
    bridge.emit("view", [
      { left: 0.9, top: 0.25, width: 0.1, height: 0.5 },
      { left: 0, top: 0.25, width: 0.2, height: 0.5 },
    ]),
  );
  const boxes = screen.getAllByTestId("minimap-view").map(({ style }) => style);
  expect(boxes.map(({ left, width }) => [left, width])).toEqual([
    ["90%", "10%"],
    ["0%", "20%"],
  ]);
  expect(boxes[0]?.top).toBe("25%");
  expect(boxes[0]?.height).toBe("50%");
});

test("moves the camera by click and drag, but not when the pointer only passes", () => {
  const { minimap, onCentre } = show();
  fireEvent.pointerMove(minimap, { clientX: 110, clientY: 60, buttons: 0 });
  expect(onCentre).not.toHaveBeenCalled();
  fireEvent.pointerDown(minimap, { clientX: 150, clientY: 100, buttons: 1, pointerId: 1 });
  expect(onCentre).toHaveBeenLastCalledWith({ x: 0.25, y: 0.5 });
  fireEvent.pointerMove(minimap, { clientX: 200, clientY: 75, buttons: 1 });
  expect(onCentre).toHaveBeenLastCalledWith({ x: 0.5, y: 0.25 });
  expect(minimap.setPointerCapture).toHaveBeenCalledWith(1);
});

test("stops listening when it is removed", () => {
  const { bridge, unmount } = show();
  unmount();
  expect(() => bridge.emit("view", [])).not.toThrow();
});
