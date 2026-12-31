import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "./bridge";
import { GameView } from "./GameView";
import type { MapSource } from "./mapSource";

const { startGame } = vi.hoisted(() => ({
  startGame: vi.fn<typeof import("./startGame").startGame>(),
}));
vi.mock("./startGame", () => ({ startGame }));

beforeEach(() => {
  startGame.mockReset();
  startGame.mockImplementation((parent) => parent.append(document.createElement("canvas")));
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

// Lets the import of ./startGame finish.
const settle = () => act(async () => void (await vi.dynamicImportSettled()));
const source: MapSource = async () => {};
const canvases = () => document.querySelectorAll("canvas").length;

test("shows progress until the game is ready", async () => {
  const bridge = new EventBridge();
  render(<GameView bridge={bridge} source={source} />);
  expect(screen.getByRole("status")).toBeTruthy();
  await settle();
  expect(startGame).toHaveBeenCalledOnce();
  expect(startGame.mock.lastCall?.[2]).toBe(source);
  expect(canvases()).toBe(1);
  expect(screen.getByRole("status")).toBeTruthy();

  act(() => bridge.emit("ready"));
  expect(screen.queryByRole("status")).toBeNull();
});

test("says so when the map cannot load", async () => {
  const bridge = new EventBridge();
  render(<GameView bridge={bridge} source={source} />);
  await settle();
  act(() => bridge.emit("failed"));
  expect(screen.getByRole("alert")).toBeTruthy();
  expect(screen.queryByRole("status")).toBeNull();
});

test("starts one game in StrictMode", async () => {
  render(
    <StrictMode>
      <GameView bridge={new EventBridge()} source={source} />
    </StrictMode>,
  );
  await settle();
  expect(startGame).toHaveBeenCalledOnce();
  expect(startGame.mock.lastCall?.[3].aborted).toBe(false);
});

test("stops the game and removes its canvas on unmount", async () => {
  const { unmount } = render(<GameView bridge={new EventBridge()} source={source} />);
  await settle();
  unmount();
  expect(startGame.mock.lastCall?.[3].aborted).toBe(true);
  expect(canvases()).toBe(0);
});

test("starts nothing when unmounted before the game has loaded", async () => {
  const { unmount } = render(<GameView bridge={new EventBridge()} source={source} />);
  unmount();
  await settle();
  expect(startGame).not.toHaveBeenCalled();
});

test("replaces the game when the bridge changes", async () => {
  const { rerender } = render(<GameView bridge={new EventBridge()} source={source} />);
  await settle();
  const next = new EventBridge();
  rerender(<GameView bridge={next} source={source} />);
  await settle();
  expect(startGame).toHaveBeenCalledTimes(2);
  expect(startGame.mock.calls[0]?.[3].aborted).toBe(true);
  expect(startGame.mock.lastCall?.[1]).toBe(next);
  expect(canvases()).toBe(1);
});

test("says so when the game cannot start", async () => {
  const log = vi.spyOn(console, "error").mockImplementation(() => {});
  const error = new Error("no WebGL");
  startGame.mockImplementation(() => {
    throw error;
  });
  render(<GameView bridge={new EventBridge()} source={source} />);
  await settle();
  expect(screen.getByRole("alert")).toBeTruthy();
  expect(screen.queryByRole("status")).toBeNull();
  expect(log).toHaveBeenCalledWith("The map could not start.", error);
});

test("stays quiet when a game that is no longer wanted fails", async () => {
  const log = vi.spyOn(console, "error").mockImplementation(() => {});
  let unmount = () => {};
  startGame.mockImplementation(() => {
    unmount();
    throw new Error("too late");
  });
  ({ unmount } = render(<GameView bridge={new EventBridge()} source={source} />));
  await settle();
  expect(startGame).toHaveBeenCalledOnce();
  expect(log).not.toHaveBeenCalled();
});

test("the map has a name, says its keys, and hands them to the scene", () => {
  const bridge = new EventBridge();
  render(<GameView bridge={bridge} source={source} />);
  const map = screen.getByRole("application", { name: "Map" });
  expect(map.tabIndex).toBe(0);
  const id = map.getAttribute("aria-describedby") as string;
  expect(document.getElementById(id)?.textContent).toContain("Space clicks the middle of the map");

  const heard: unknown[] = [];
  const { signal } = new AbortController();
  for (const name of ["zoom", "step", "clickMiddle", "aiming"] as const) {
    bridge.on(name, (data) => heard.push([name, data]), signal);
  }
  const outside = vi.fn();
  window.addEventListener("keydown", outside);
  /** What the scene hears, and whether the panels hear the key too. */
  const press = (key: string, rest = {}) => {
    heard.length = 0;
    outside.mockClear();
    fireEvent.keyDown(map, { key, ...rest });
    return [...heard, outside.mock.calls.length];
  };
  expect(press("+")).toEqual([["zoom", 1.25], ["aiming", true], 0]);
  expect(press("-")).toEqual([["zoom", 0.8], ["aiming", true], 0]);
  expect(press(" ", { shiftKey: true })).toEqual([
    ...[
      ["clickMiddle", { add: true }],
      ["aiming", true],
    ],
    0,
  ]);
  expect(press("ArrowUp", { shiftKey: true })).toEqual([
    ...[
      ["step", { x: 0, y: -1 }],
      ["aiming", true],
    ],
    0,
  ]);
  // The scene pans for as long as an arrow is down, and the units have keys of their own.
  expect(press("ArrowUp")).toEqual([["aiming", true], 1]);
  expect(press("m")).toEqual([1]);
  expect(press("Tab")).toEqual([1]);
  expect(press("+", { ctrlKey: true })).toEqual([1]);
  heard.length = 0;
  fireEvent.pointerDown(map);
  fireEvent.blur(map);
  expect(heard).toEqual([
    ["aiming", false],
    ["aiming", false],
  ]);
  window.removeEventListener("keydown", outside);
});
