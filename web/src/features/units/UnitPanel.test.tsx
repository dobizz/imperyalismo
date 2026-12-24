import { create } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge, type GameEvents } from "../../game/bridge";
import { hexIndex } from "../../game/worldMap";
import { request } from "../../net/api";
import { CommandResultCode, ViewSnapshotSchema } from "../../net/gen/imperyalismo/v1/server_pb";
import { fromSnapshot, type Unit } from "../../net/view";
import { FakeStore } from "../economy/testEconomy";
import { UnitPanel } from "./UnitPanel";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const sent = {
  movement: {
    land_costs: [0, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 0, 0],
    sea_costs: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 100, 100],
    ships: ["junks"],
    units_per_order: 2,
  },
};

const unit = (id: bigint, column: number, more: Partial<Unit> = {}): Unit => ({
  ...{ id, column, row: 0, owner: "ming", type: "militia" },
  ...more,
});
const ONE = unit(1n, 0);
const TWO = unit(2n, 1);
const THREE = unit(3n, 2);

let fake: FakeStore;
let bridge: EventBridge;
let selected: bigint[];
let ways: GameEvents["ways"];
let boxMode: boolean;

beforeEach(() => {
  vi.mocked(request).mockResolvedValue(sent);
  fake = new FakeStore();
  bridge = new EventBridge();
  const { signal } = new AbortController();
  bridge.on("selected", (ids) => (selected = [...ids]), signal);
  bridge.on("ways", (now) => (ways = now), signal);
  bridge.on("boxMode", (on) => (boxMode = on), signal);
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.restoreAllMocks();
});

/** Gives the panel a view with these units on a strip of ten hexes of plains. */
const show = (...units: Unit[]) =>
  act(() => {
    const view = fromSnapshot(
      create(ViewSnapshotSchema, {
        nation: "ming",
        hexes: [{ column: 0, row: 0, terrain: new Array(10).fill(1) }],
      }),
    );
    fake.set({ view: { ...view, units: new Map(units.map((u) => [u.id, u])) } });
  });

async function open(...units: Unit[]) {
  render(<UnitPanel store={fake.store} bridge={bridge} />, { wrapper: StrictMode });
  await show(...units);
}

const click = async (clicked: Partial<GameEvents["hexClicked"]>) =>
  act(async () =>
    bridge.emit("hexClicked", {
      ...{ hex: 0, own: [], second: false, add: false, touch: false },
      ...clicked,
    }),
  );
const hover = (hex: number | undefined, second = false) =>
  act(() => bridge.emit("hexHovered", { hex, second }));
const box = (ids: bigint[], add = false) => act(() => bridge.emit("unitsBoxed", { ids, add }));
const key = async (code: string, more: KeyboardEventInit = {}, target: Element = document.body) =>
  act(async () => fireEvent.keyDown(target, { code, key: code, ...more }));
const press = async (name: string) =>
  act(async () => fireEvent.click(screen.getByRole("button", { name })));
const answer = async (code?: CommandResultCode) =>
  act(async () =>
    fake.answer(code === undefined ? undefined : { status: "rejected", code, tick: 1 }),
  );
const orders = () => fake.sent.map(({ case: kind, value }) => ({ kind, ...value }));

test("has no part before there is a view", () => {
  render(<UnitPanel store={fake.store} bridge={bridge} />);
  expect(screen.queryByRole("region")).toBeNull();
});

test("asks for the costs of movement only once a unit is selected, and only once", async () => {
  await open(ONE);
  expect(request).not.toHaveBeenCalled();
  await click({ own: [1n] });
  expect(request).toHaveBeenCalled();
  vi.mocked(request).mockClear();
  await click({});
  await click({ own: [1n] });
  expect(request).not.toHaveBeenCalled();
});

test("selects by clicks and boxes, and clears by a click on nothing", async () => {
  await open(ONE, TWO, THREE);
  expect(screen.queryByRole("status")).toBeNull();
  await click({ own: [1n] });
  expect(screen.getByRole("status").textContent).toBe("1 unit selected");
  await click({ own: [2n], add: true });
  expect(selected).toEqual([1n, 2n]);
  expect(screen.getByRole("status").textContent).toBe("2 units selected");
  await click({ add: true }); // Shift on nothing keeps them.
  expect(selected).toEqual([1n, 2n]);
  await click({});
  expect(selected).toEqual([]);
  await box([2n, 3n]);
  await box([1n], true);
  expect(selected).toEqual([2n, 3n, 1n]);
  await press("Clear");
  expect(selected).toEqual([]);
});

test("says that a routed unit takes no orders", async () => {
  await open(ONE, unit(2n, 1, { routed: true }));
  const words = "A routed unit takes no orders until it has rallied.";
  await box([1n]);
  expect(screen.queryByText(words)).toBeNull();
  await box([2n], true);
  expect(screen.getByText(words)).toBeTruthy();
});

test("box mode lasts for one box", async () => {
  await open(ONE);
  await press("Select area");
  expect(boxMode).toBe(true);
  await box([1n]);
  expect(boxMode).toBe(false);
  await press("Select area");
  await press("Select area");
  expect(boxMode).toBe(false);
});

test("orders a move with the second button, in parts of the size that the server takes", async () => {
  await open(ONE, TWO, THREE);
  await click({ second: true, hex: 5 }); // Nothing is selected.
  expect(fake.sent).toEqual([]);
  await box([1n, 2n, 3n]);
  await click({ second: true, hex: hexIndex(5, 0) });
  expect(orders()).toEqual([
    { kind: "moveUnits", units: [1n, 2n], column: 5, row: 0 },
    { kind: "moveUnits", units: [3n], column: 5, row: 0 },
  ]);
  await answer(CommandResultCode.NOT_ABLE);
  await answer();
  expect(screen.getByRole("alert").textContent).toMatch("ever get there");
  await click({ own: [1n] });
  expect(screen.queryByRole("alert")).toBeNull();
});

test("shows the way while a target is chosen, and then the route of the server", async () => {
  await open(ONE);
  await click({ own: [1n] });
  await hover(5);
  expect(ways.preview).toEqual([]); // Not choosing yet.
  await hover(3, true);
  expect(ways.preview).toEqual([[0, 1, 2, 3]]);
  await hover(undefined);
  expect(ways.preview).toEqual([]);

  await press("Move");
  expect(screen.getByText("Choose where to go.")).toBeTruthy();
  await hover(2);
  expect(ways.preview).toEqual([[0, 1, 2]]);
  await hover(hexIndex(20, 0));
  expect(screen.getByText("No known way there.")).toBeTruthy();
  await click({ hex: 2 });
  expect(orders()).toEqual([{ kind: "moveUnits", units: [1n], column: 2, row: 0 }]);
  expect(ways.preview).toEqual([]);
  await answer();
  await show(unit(1n, 0, { route: [1, 2] }));
  expect(ways.routes).toEqual([[0, 1, 2]]);

  await press("Move");
  await press("Move"); // Thought better of it.
  expect(screen.queryByText("Choose where to go.")).toBeNull();
});

test("a tap shows the way, and another on the same hex or Go orders it", async () => {
  await open(ONE);
  await click({ own: [1n], touch: true });
  await press("Move");
  await click({ hex: 3, touch: true });
  expect(fake.sent).toEqual([]);
  expect(ways.preview).toEqual([[0, 1, 2, 3]]);
  await click({ hex: 4, touch: true });
  expect(fake.sent).toEqual([]);
  await click({ hex: 4, touch: true });
  expect(fake.sent).toHaveLength(1);
  await press("Move");
  await click({ hex: 5, touch: true });
  await press("Go");
  expect(orders().at(-1)).toMatchObject({ column: 5 });
});

test("X and the button stop the units, and Escape leaves the choice and then clears", async () => {
  await open(ONE);
  await key("KeyX");
  expect(fake.sent).toEqual([]);
  await click({ own: [1n] });
  await key("KeyX", { ctrlKey: true });
  await key("KeyX", { altKey: true });
  await key("KeyS"); // Moves the camera.
  expect(fake.sent).toEqual([]);
  await key("KeyX");
  await press("Stop");
  expect(orders()).toEqual([
    { kind: "stopUnits", units: [1n] },
    { kind: "stopUnits", units: [1n] },
  ]);
  await press("Move");
  await key("Escape");
  expect(selected).toEqual([1n]);
  await key("Escape");
  expect(selected).toEqual([]);
});

test("stores and recalls control groups, without the units that have gone", async () => {
  await open(ONE, TWO);
  await box([1n, 2n]);
  await key("Digit1", { ctrlKey: true });
  await box([2n]);
  await key("Digit2", { metaKey: true });
  await key("Digit1");
  expect(selected).toEqual([1n, 2n]);
  await key("Digit2");
  expect(selected).toEqual([2n]);
  await key("Digit9"); // Nothing is stored there.
  expect(selected).toEqual([2n]);
  await show(TWO);
  await key("Digit1");
  expect(selected).toEqual([2n]);
  await show();
  expect(selected).toEqual([]);
});

test("leaves keys to text fields and to panels", async () => {
  await open(ONE);
  await click({ own: [1n] });
  const field = document.body.appendChild(document.createElement("input"));
  await key("Escape", {}, field);
  field.remove();
  act(() => bridge.emit("inputEnabled", false));
  await key("Escape");
  expect(selected).toEqual([1n]);
  act(() => bridge.emit("inputEnabled", true));
  await key("Escape");
  expect(selected).toEqual([]);
});

test("tells a map that has just loaded what is selected", async () => {
  await open(ONE);
  await click({ own: [1n] });
  selected = [];
  act(() => bridge.emit("ready"));
  expect(selected).toEqual([1n]);
});

test("works without the costs, only with no way shown before the order", async () => {
  const logged = vi.spyOn(console, "error").mockImplementation(() => {});
  vi.mocked(request).mockRejectedValue(new Error("down"));
  await open(ONE, TWO, THREE);
  await box([1n, 2n, 3n]);
  expect(logged).toHaveBeenCalled();
  await hover(3, true);
  expect(ways.preview).toEqual([]);
  await click({ second: true, hex: 3 });
  expect(fake.sent).toHaveLength(1);
});

test("says nothing when a load is left, and takes an answer without movement", async () => {
  const logged = vi.spyOn(console, "error").mockImplementation(() => {});
  vi.mocked(request).mockImplementation(
    (_method, _path, _body, signal) =>
      new Promise((_, reject) =>
        signal?.addEventListener("abort", () => reject(new Error("aborted"))),
      ),
  );
  const view = render(<UnitPanel store={fake.store} bridge={bridge} />);
  await show(ONE);
  await click({ own: [1n] });
  await act(async () => view.unmount());
  expect(logged).not.toHaveBeenCalled();
  vi.mocked(request).mockResolvedValue({});
  await open(ONE);
  await click({ own: [1n] });
  await hover(3, true);
  expect(ways.preview).toEqual([]);
});

test("leaves a click alone while a province is chosen on the map", async () => {
  await open(ONE);
  await click({ own: [1n] });
  await press("Move");
  act(() => bridge.emit("picking", true));
  await click({ hex: 3 });
  expect(fake.sent).toEqual([]);
  expect(selected).toEqual([1n]);
  // The right button still gives orders.
  await click({ hex: 3, second: true });
  expect(fake.sent).toHaveLength(1);
  act(() => bridge.emit("picking", false));
  await click({ own: [] });
  expect(selected).toEqual([]);
});
