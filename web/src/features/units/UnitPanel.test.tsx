import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { StrictMode } from "react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge, type GameEvents } from "../../game/bridge";
import { hexCentre, WORLD_HEIGHT, WORLD_TOP, WORLD_WIDTH } from "../../game/hex";
import { hexIndex } from "../../game/worldMap";
import { request } from "../../net/api";
import {
  CommandResultCode,
  ObligationsSchema,
  PactKind,
  Stance,
  SupplyStage,
  ViewSnapshotSchema,
  WarfareSchema,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { fromSnapshot, type Hex, type Unit, type View } from "../../net/view";
import { FakeStore, sentCatalogue } from "../economy/testEconomy";
import { UnitPanel } from "./UnitPanel";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const sent = {
  ...sentCatalogue,
  units: [
    { key: "pikemen", name: "Pikemen", class: "infantry" },
    {
      key: "arquebusiers",
      name: "Arquebusiers",
      class: "ranged",
      supplies: [{ good: "gunpowder", amount: 50 }],
    },
    { key: "junks", name: "Junks", class: "navy" },
  ],
  goods: [{ key: "gunpowder", name: "Gunpowder" }],
  provinces: [
    { key: "paris", name: "Paris" },
    { key: "vienna", name: "Vienna" },
  ],
  carries: { junks: 2 },
  war: {
    relation: -80,
    relation_no_cause: -100,
    reputation_no_cause: -15,
    unrest_no_cause: 10,
    relation_treaty_broken: -60,
    reputation_treaty_broken: -20,
  },
  movement: {
    land_costs: [0, 100, 100, 100, 100, 100, 100, 100, 100, 100, 100, 0, 0],
    sea_costs: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 100, 100],
    ships: ["junks"],
    units_per_order: 2,
    waypoints_per_order: 3,
  },
};

const unit = (id: bigint, column: number, more: Partial<Unit> = {}): Unit => ({
  ...{ id, column, row: 0, owner: "ming", type: "militia" },
  ...more,
});
const ONE = unit(1n, 0);
const TWO = unit(2n, 1);
const THREE = unit(3n, 2);

const nationName = (key: string) => key.toUpperCase();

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

/** Gives the panel a view with these units on a strip of ten hexes of plains, and with what the last orders did. */
const show = (...units: Unit[]) =>
  act(() => {
    const view = fromSnapshot(
      create(ViewSnapshotSchema, {
        nation: "ming",
        tick: Math.max(0, ...fake.getState().pending.map(({ shownAt = 0 }) => shownAt)),
        hexes: [{ column: 0, row: 0, terrain: new Array(10).fill(1) }],
      }),
    );
    fake.set({ view: { ...view, units: new Map(units.map((u) => [u.id, u])) } });
  });

async function open(...units: Unit[]) {
  render(<UnitPanel store={fake.store} bridge={bridge} nationName={nationName} />, {
    wrapper: StrictMode,
  });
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
const press = async (name: string | RegExp) =>
  act(async () => fireEvent.click(screen.getByRole("button", { name })));
const answer = async (code?: CommandResultCode) =>
  act(async () =>
    fake.answer(code === undefined ? undefined : { status: "rejected", code, tick: 1 }),
  );
const orders = () => fake.sent.map(({ case: kind, value }) => ({ kind, ...value }));

test("has no part before there is a view", () => {
  render(<UnitPanel store={fake.store} bridge={bridge} nationName={nationName} />);
  fireEvent.keyDown(window, { code: "KeyN" });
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
  expect(screen.getByRole("alert").textContent).toMatch("None of those units can go");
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
  vi.mocked(request).mockRejectedValue(new Error("down"));
  await open(ONE, TWO, THREE);
  await box([1n, 2n, 3n]);
  expect(screen.getByRole("alert").textContent).toMatch("names of units could not be loaded");
  await hover(3, true);
  expect(ways.preview).toEqual([]);
  await click({ second: true, hex: 3 });
  expect(fake.sent).toHaveLength(1);
  vi.mocked(request).mockResolvedValue(sent);
  await press("Try again");
  expect(screen.queryByRole("alert")).toBeNull();
});

test("says nothing when a load is left, and takes an answer without movement", async () => {
  const logged = vi.spyOn(console, "error").mockImplementation(() => {});
  vi.mocked(request).mockImplementation(
    (_method, _path, _body, signal) =>
      new Promise((_, reject) =>
        signal?.addEventListener("abort", () => reject(new Error("aborted"))),
      ),
  );
  const view = render(<UnitPanel store={fake.store} bridge={bridge} nationName={nationName} />);
  await show(ONE);
  await click({ own: [1n] });
  await act(async () => view.unmount());
  expect(logged).not.toHaveBeenCalled();
  vi.mocked(request).mockResolvedValue({ ...sent, movement: undefined });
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

/* Everything below needs a longer strip, with others on it. */

const MALI = { owner: "mali", strength: 3 };
const FIGHTER = { type: "arquebusiers", strength: 900, fullStrength: 1100, morale: 950 };
const JUNK = unit(5n, 4, { type: "junks", strength: 1000, fullStrength: 1000, morale: 1000 });
type Warfare = NonNullable<View["warfare"]>;
const warfare = (changes: MessageInitShape<typeof WarfareSchema> = {}) =>
  create(WarfareSchema, changes) as Warfare;
const AT_WAR = warfare({ wars: [{ aggressor: "mali", defender: "ming" }] });

const see = (changes: Partial<View>) =>
  act(async () => fake.set({ view: { ...(fake.getState().view as View), ...changes } }));
const button = (name: string | RegExp) => screen.queryByRole("button", { name });
const names = (role: string, name: string) =>
  within(screen.getByRole(role, { name }))
    .getAllByRole("button")
    .map((one) => one.textContent);
const text = () => screen.getByRole("region", { name: "Units" }).textContent;
const list = () => screen.getByLabelText("Or from a list") as HTMLSelectElement;
const fromList = (words: string) => {
  const option = [...list().options].find((one) => one.text.startsWith(words));
  act(() => void fireEvent.change(list(), { target: { value: option?.value } }));
};
/** Says that this hex of the first row is in the middle of the screen. */
const middle = (hex: number) =>
  act(() => {
    const { x, y } = hexCentre(hex, 0);
    const [left, top] = [x / WORLD_WIDTH, (y - WORLD_TOP) / WORLD_HEIGHT];
    bridge.emit("view", [{ left, top, width: 0, height: 0 }]);
  });
/** Makes hexes of the strip belong to others. */
const own = (changes: Record<number, Partial<Hex>>) => {
  const { hexes } = fake.getState().view as View;
  const row = hexes[0]?.map((hex, i) => (hex && changes[i] ? { ...hex, ...changes[i] } : hex));
  return see({ hexes: [row ?? [], ...hexes.slice(1)] });
};

test("the bar offers only what the selected units can do, each with its key", async () => {
  await open(unit(1n, 0), unit(2n, 1, FIGHTER));
  await click({ own: [1n] });
  expect(names("toolbar", "Orders")).toEqual([
    ...["MoveM", "GuardG", "StopX", "HoldH", "DefensiveJ", "AggressiveK", "DisbandB"],
  ]);
  await key("KeyT"); // It cannot attack.
  expect(screen.queryByText("Choose a foreign unit.")).toBeNull();
  await click({ own: [2n] });
  expect(names("toolbar", "Orders").slice(0, 5)).toEqual([
    ...["MoveM", "Attack-moveF", "AttackT", "PatrolP", "GuardG"],
  ]);
  expect(button("Attack")?.getAttribute("aria-keyshortcuts")).toBe("T");
  await key("KeyT");
  expect(screen.getByText("Choose a foreign unit.")).toBeTruthy();
  expect(button("Attack")?.getAttribute("aria-pressed")).toBe("true");
  await key("KeyT");
  expect(screen.queryByText("Choose a foreign unit.")).toBeNull();
});

test("says how a single unit is", async () => {
  await open(
    unit(1n, 0, { ...FIGHTER, supply: SupplyStage.RATIONS, lacksGoods: true, stance: Stance.HOLD }),
    JUNK,
    unit(6n, 4, { ...FIGHTER, aboard: 5n }),
  );
  const facts = () =>
    Object.fromEntries(
      [...document.querySelectorAll("dt")].map((dt) => [
        dt.textContent,
        dt.nextElementSibling?.textContent,
      ]),
    );
  await click({ own: [1n] });
  expect(facts()).toEqual({
    ...{ Unit: "Arquebusiers", Strength: "0.9 of 1.1", Morale: "95%", Stance: "Hold" },
    ...{ Supply: "On rations: food is short. Lacks gunpowder: it deals less", Order: "No order" },
  });
  await click({ own: [5n] });
  expect(facts()).toMatchObject({ Supply: "Supplied", Aboard: "1 of 2: Arquebusiers" });
  await click({ own: [6n] });
  expect(facts()).toMatchObject({ Order: "Aboard a ship: Junks" });
  expect(facts()).not.toHaveProperty("Stance");
  expect(screen.queryByRole("button", { name: "Stop" })).toBeNull();
  // A server that does not say the full strength, or the morale, and an empty ship.
  await show(unit(1n, 0, { type: "arquebusiers", strength: 900 }), JUNK);
  await click({ own: [1n] });
  expect(facts()).toMatchObject({ Strength: "0.9 of 0.9", Morale: "0%" });
  await click({ own: [5n] });
  expect(facts()).toMatchObject({ Aboard: "0 of 2" });
  await show(unit(1n, 0, { routed: true }));
  await click({ own: [1n] });
  expect(facts().Order).toMatch("Routed");
});

test("sums several units up by type", async () => {
  await open(
    unit(1n, 0),
    unit(2n, 0, { ...FIGHTER, routed: true, supply: SupplyStage.SHORT }),
    unit(3n, 0, { ...FIGHTER, morale: 850, lacksGoods: true }),
    unit(4n, 0, { type: "pikemen", strength: 500, lacksGoods: true }),
    unit(6n, 4, { type: "pikemen", strength: 500, morale: 1000, aboard: 5n }),
  );
  await box([1n, 2n, 3n, 4n, 6n]);
  const items = within(screen.getByRole("list", { name: "Selected units" })).getAllByRole(
    "listitem",
  );
  expect(items.map((item) => item.textContent)).toEqual([
    "1 × militia",
    "2 × Arquebusiers 1.8 of 2.2 strength, 90% morale (1 routed, 1 short of food, and 1 without gunpowder)",
    "2 × Pikemen 1 of 1 strength, 50% morale (1 without supplies and 1 aboard)",
  ]);
});

test("sets the stance, and shows the one that all have", async () => {
  await open(unit(1n, 0, { stance: Stance.HOLD }), unit(2n, 1, { stance: Stance.AGGRESSIVE }));
  await click({ own: [1n] });
  expect(button("Hold")?.getAttribute("aria-pressed")).toBe("true");
  await box([1n, 2n]);
  expect(button("Hold")?.getAttribute("aria-pressed")).toBe("false");
  await key("KeyJ");
  await press("Aggressive");
  expect(orders()).toEqual([
    { kind: "setStance", units: [1n, 2n], stance: Stance.DEFENSIVE },
    { kind: "setStance", units: [1n, 2n], stance: Stance.AGGRESSIVE },
  ]);
});

test("attacks an enemy with the second button, and walks to where there is none", async () => {
  await open(unit(1n, 0, FIGHTER), unit(8n, 3, MALI), unit(9n, 5, { ...MALI, owner: "korea" }));
  await see({ warfare: AT_WAR });
  await click({ own: [1n] });
  await click({ hex: 3, second: true });
  await click({ hex: 5, second: true }); // Its nation is at peace.
  expect(orders()).toEqual([
    { kind: "attackUnit", units: [1n], target: 8n },
    { kind: "moveUnits", units: [1n], column: 5, row: 0 },
  ]);
  await press("Attack");
  await click({ hex: 4 });
  expect(screen.getByRole("alert").textContent).toMatch("no foreign unit that you see");
  await click({ hex: 3 });
  expect(orders()[2]).toEqual({ kind: "attackUnit", units: [1n], target: 8n });
  await answer();
  await answer();
  await answer(CommandResultCode.INVALID_TARGET);
  expect(screen.getByRole("alert").textContent).toMatch("no longer see that unit");
});

test("gives an order without a pointer, from the list and by key", async () => {
  await open(unit(1n, 0, FIGHTER), JUNK, unit(8n, 3, MALI));
  await see({ warfare: AT_WAR, towns: new Set([7]) });
  await click({ own: [1n] });
  await key("KeyT");
  await key("Enter"); // Nothing is chosen.
  fromList("MALI: militia, 3 hexes away");
  expect(ways.preview).toEqual([[0, 1, 2, 3]]);
  fromList("On the map");
  expect(button("Go")).toBeNull();
  fromList("MALI");
  await key("Enter", {}, button("Go") as Element); // The button does that by itself.
  expect(fake.sent).toEqual([]);
  await key("Enter");
  expect(orders()).toEqual([{ kind: "attackUnit", units: [1n], target: 8n }]);

  await key("KeyE");
  fromList("Junks, 0 of 2 places taken");
  expect(ways.preview).toEqual([]); // The way to a ship ends beside it.
  await press("Go");
  expect(orders()[1]).toEqual({ kind: "embarkUnits", units: [1n], ship: 5n });

  await key("KeyM");
  fromList("The middle"); // The map has not said where it looks.
  expect(button("Go")).toBeNull();
  middle(6);
  fromList("On the map");
  fromList("The middle");
  await press("Go");
  expect(orders()[2]).toMatchObject({ kind: "moveUnits", column: 6 });
  await key("KeyT");
  fromList("The middle");
  expect(screen.getByRole("alert").textContent).toMatch("no foreign unit that you see");
  expect(button("Go")).toBeNull();
});

test("a patrol goes along the hexes that the player chooses, up to the most", async () => {
  await open(unit(1n, 0, FIGHTER));
  await click({ own: [1n] });
  await press("Patrol");
  await key("Enter");
  expect(fake.sent).toEqual([]);
  await click({ hex: 2 });
  expect(text()).toContain("1 waypoint");
  await hover(4);
  expect(ways.preview).toEqual([[2, 4]]);
  middle(6);
  fromList("The middle");
  await press("Add waypoint");
  expect(text()).toContain("2 waypoints");
  await click({ hex: 3, touch: true });
  await click({ hex: 4 });
  expect(screen.getByRole("alert").textContent).toBe("A patrol has at most 3 waypoints.");
  await press("Go");
  expect(orders()).toEqual([
    {
      ...{ kind: "patrolUnits", units: [1n] },
      waypoints: [2, 6, 3].map((column) => ({ column, row: 0 })),
    },
  ]);
  expect(ways.preview).toEqual([]);
});

test("a patrol has a limit also before the catalogue has loaded", async () => {
  vi.mocked(request).mockRejectedValue(new Error("down"));
  await open(unit(1n, 0, FIGHTER));
  await click({ own: [1n] });
  await press("Patrol");
  for (let hex = 0; hex < 9; hex++) {
    await click({ hex });
  }
  expect(text()).toContain("A patrol has at most 8 waypoints.");
});

test("an order that no longer fits is left", async () => {
  await open(unit(1n, 0, FIGHTER));
  await click({ own: [1n] });
  await press("Attack");
  await show(unit(1n, 0, { ...FIGHTER, routed: true }));
  expect(screen.queryByText("Choose a foreign unit.")).toBeNull();
});

test("disbands only after a question, one order for each unit", async () => {
  await open(ONE, TWO);
  await box([1n, 2n]);
  await key("KeyB");
  const question = screen.getByRole("group", { name: "Disband these 2 units for good?" });
  expect(question.textContent).toContain("what they cost is lost");
  expect(document.activeElement?.textContent).toBe("Keep");
  await press("Keep");
  await key("KeyB");
  await key("Escape");
  expect(selected).toEqual([1n, 2n]);
  expect(screen.queryByText(/for good/)).toBeNull();
  expect(fake.sent).toEqual([]);
  await press("Disband");
  await press("Disband these 2 units");
  expect(orders()).toEqual([
    { kind: "disbandUnit", unit: 1n },
    { kind: "disbandUnit", unit: 2n },
  ]);
  await click({ own: [1n] });
  await press("Disband");
  expect(screen.getByRole("group", { name: "Disband this unit for good?" })).toBeTruthy();
});

test("goes from one army to the next, and takes the map there", async () => {
  await open();
  let centre: GameEvents["centreOn"] | undefined;
  bridge.on("centreOn", (now) => (centre = now), new AbortController().signal);
  await press("Next army");
  expect(centre).toBeUndefined();
  await show(unit(1n, 0), unit(2n, 6), unit(3n, 6));
  await key("KeyN");
  expect(selected).toEqual([1n]);
  await key("KeyN");
  expect(selected).toEqual([2n, 3n]);
  expect(centre?.x).toBeCloseTo(hexCentre(6, 0).x / WORLD_WIDTH);
  await key("KeyN");
  expect(selected).toEqual([1n]);
});

test("says what is on a foreign hex, and only in quarters", async () => {
  await open(ONE, unit(8n, 3, MALI), unit(9n, 3, { owner: "mali", type: "settlers" }));
  await own({
    0: { owner: "ming" },
    3: { owner: "korea", occupier: "mali", province: "paris" },
    4: { owner: "ming", occupier: "ming", province: "vienna" },
  });
  await click({ hex: 3 });
  expect(text()).toContain("Paris, KOREA, occupied by MALI");
  const units = within(screen.getByRole("list", { name: "Foreign units" }));
  expect(units.getAllByRole("listitem").map((item) => item.textContent)).toEqual([
    "MALI: militia · about 3 of 4 quarters of its strength",
    "MALI: settlers",
  ]);
  expect(button("Declare war on KOREA…")).toBeTruthy();
  await see({ warfare: AT_WAR });
  expect(button("Declare war on MALI…")).toBeNull();
  expect(text()).toContain("You are at war with MALI.");
  await click({ hex: 4 });
  expect(button(/^Declare/)).toBeNull();
  await click({ hex: hexIndex(200, 0) }); // It is unexplored.
  expect(button(/^Declare/)).toBeNull();
  // The same for the middle of the screen, by key and by button.
  await press("Look");
  expect(button(/^Declare/)).toBeNull();
  middle(3);
  await key("KeyI");
  expect(button("Declare war on KOREA…")).toBeTruthy();
});

const dialog = () => screen.queryByRole("alertdialog");

test("a war is declared only through the dialog, which says what it costs", async () => {
  await open(ONE);
  await own({ 3: { owner: "korea", province: "paris" } });
  await click({ hex: 3 });
  const opener = button("Declare war on KOREA…") as HTMLElement;
  opener.focus();
  await press("Declare war on KOREA…");
  expect(dialog()?.textContent).toContain("You have no cause for this war");
  expect([...document.querySelectorAll("dd")].map((dd) => dd.textContent)).toEqual([
    ...["−100", "−15", "+10"],
  ]);
  expect(dialog()?.textContent).toContain("costs −20 reputation and −60 relation as well");
  expect(dialog()?.textContent).not.toContain("attack follows");

  // The focus stays inside, and the keys of the map rest.
  expect(document.activeElement?.textContent).toBe("Stay at peace");
  fireEvent.keyDown(dialog() as Element, { key: "Tab" });
  expect(document.activeElement?.textContent).toBe("Declare war");
  fireEvent.keyDown(dialog() as Element, { key: "Tab" });
  fireEvent.keyDown(dialog() as Element, { key: "Tab", shiftKey: true });
  expect(document.activeElement?.textContent).toBe("Declare war");
  fireEvent.keyDown(dialog() as Element, { key: "a" });
  fireEvent.keyDown(dialog() as Element, { key: "Escape" });
  expect(dialog()).toBeNull();
  expect(document.activeElement).toBe(opener);
  expect(fake.sent).toEqual([]);

  await see({ warfare: warfare({ causes: ["korea"] }) });
  await press("Declare war on KOREA…");
  expect(dialog()?.textContent).toContain("You have a cause for this war.");
  expect([...document.querySelectorAll("dd")].map((dd) => dd.textContent)).toEqual(["−80"]);
  await press("Declare war");
  await press("Declaring war…"); // Once is enough.
  expect(orders()).toEqual([{ kind: "declareWar", nation: "korea" }]);
  await answer(CommandResultCode.NOT_ABLE);
  expect(within(dialog() as HTMLElement).getByRole("alert").textContent).toMatch("a truce holds");
  await press("Declare war");
  await answer();
  expect(dialog()).toBeNull();
});

test("the dialog says until when a truce holds, and then declares nothing", async () => {
  await open(ONE);
  await own({ 3: { owner: "korea", province: "paris" } });
  await see({ warfare: warfare({ truces: [{ nation: "korea", untilTick: 600 }] }) });
  await click({ hex: 3 });
  await press("Declare war on KOREA…");
  expect(dialog()?.textContent).toContain("for another 2 min");
  expect(button("Declare war")).toBeNull();
  await see({ tick: 600 });
  expect(button("Declare war")).toBeTruthy();
  await press("Stay at peace");
  expect(dialog()).toBeNull();
});

const pacts = (kind: PactKind, times: { noticeTicks?: number; untilTick?: number }) => ({
  obligations: create(ObligationsSchema, { pacts: [{ nation: "korea", kind, ...times }] }),
});

test("with a pact the dialog says that a declaration only gives notice, and until when", async () => {
  await open(ONE);
  await own({ 3: { owner: "korea", province: "paris" } });
  await see(pacts(PactKind.NON_AGGRESSION, { noticeTicks: 216_000 }));
  await click({ hex: 3 });
  await press("Declare war on KOREA…");
  const text = () => dialog()?.textContent;
  expect(text()).toContain("Give KOREA notice of war?");
  expect(text()).toContain("You have a non-aggression pact with KOREA. So this only gives notice");
  expect(text()).toContain("the war starts by itself in 12 h");
  expect(text()).toContain("ends at once, without blame");
  expect(text()).toContain("whether you have one when the war starts");
  await see(pacts(PactKind.ALLIANCE, { noticeTicks: 216_000 }));
  expect(text()).toContain("You have an alliance with KOREA");
  expect(text()).toContain("breaks that treaty at once. That costs −20 reputation");
  await see({ tick: 100, ...pacts(PactKind.UNSPECIFIED, { untilTick: 400 }) });
  expect(text()).toContain("You left a pact with KOREA a short while ago");
  expect(text()).toContain("by itself in 1 min");
  await press("Give notice");
  await press("Giving notice…"); // Once is enough.
  expect(orders()).toEqual([{ kind: "declareWar", nation: "korea" }]);
  await answer();
  expect(dialog()).toBeNull();

  const notices = [{ nation: "korea", given: true, startTick: 700 }];
  await see({ obligations: create(ObligationsSchema, { notices }) });
  await press("Declare war on KOREA…");
  expect(text()).toContain("You have given KOREA notice of war");
  expect(text()).toContain("starts by itself in 2 min");
  expect(button("Give notice") ?? button("Declare war")).toBeNull();
  await press("Close");
  expect(dialog()).toBeNull();
});

test("an attack does not follow a notice, for the war is far away", async () => {
  await open(unit(1n, 0, FIGHTER), unit(8n, 3, { ...MALI, owner: "korea" }));
  await see(pacts(PactKind.DEFENSIVE, { noticeTicks: 600 }));
  await box([1n]);
  await press("Attack");
  await click({ hex: 3 });
  expect(dialog()?.textContent).toContain("Order it again once there is war");
  await press("Give notice");
  await answer();
  await see({ warfare: warfare({ wars: [{ aggressor: "ming", defender: "korea" }] }) });
  expect(orders().map(({ kind }) => kind)).toEqual(["declareWar"]);
});

test("an attack at peace asks for the war first, and follows once it has begun", async () => {
  await open(unit(1n, 0, FIGHTER), unit(2n, 0, FIGHTER), unit(8n, 3, { ...MALI, owner: "korea" }));
  const war = warfare({ wars: [{ aggressor: "ming", defender: "korea" }] });
  const declare = async () => {
    await box([1n, 2n]);
    await press("Attack");
    await click({ hex: 3 });
    expect(dialog()?.textContent).toContain("at peace with KOREA, so your units cannot attack");
    await press("Declare war");
    await answer();
  };
  await declare();
  expect(orders().map(({ kind }) => kind)).toEqual(["declareWar"]);
  await show(unit(2n, 0, FIGHTER), unit(8n, 3, { ...MALI, owner: "korea" }));
  expect(fake.sent).toHaveLength(1); // The war is not in the view yet.
  await see({ warfare: war });
  expect(orders()[1]).toEqual({ kind: "attackUnit", units: [2n], target: 8n });
  await answer();
  await see({ tick: 9 });
  expect(fake.sent).toHaveLength(2);

  // The target may be gone by then, or those who should attack it.
  await show(unit(1n, 0, FIGHTER), unit(2n, 0, FIGHTER), unit(8n, 3, { ...MALI, owner: "korea" }));
  await declare();
  await show(unit(1n, 0, FIGHTER));
  await see({ warfare: war });
  expect(orders().at(-1)?.kind).toBe("declareWar");
  await show(unit(1n, 0, FIGHTER), unit(2n, 0, FIGHTER), unit(8n, 3, { ...MALI, owner: "korea" }));
  await declare();
  await show(unit(8n, 3, { ...MALI, owner: "korea" }));
  await see({ warfare: war });
  expect(orders().at(-1)?.kind).toBe("declareWar");
});

test("the dialog does without the costs until they are there", async () => {
  vi.mocked(request).mockRejectedValue(new Error("down"));
  await open(ONE);
  await own({ 3: { owner: "korea", province: "paris" } });
  await click({ hex: 3 });
  await press("Declare war on KOREA…");
  expect(document.querySelectorAll("dd")).toHaveLength(0);
  expect(dialog()?.textContent).not.toContain("reputation");
  await see(pacts(PactKind.DEFENSIVE, { noticeTicks: 600 }));
  expect(dialog()?.textContent).toContain("breaks that treaty at once.");
  expect(dialog()?.textContent).not.toContain("reputation");
});

test("a war cannot be declared again before the view shows it", async () => {
  await open(ONE);
  await own({ 3: { owner: "korea", province: "paris" } });
  await click({ hex: 3 });
  await press("Declare war on KOREA…");
  await press("Declare war");
  await act(async () => fake.answer({ status: "accepted", tick: 500 }));
  expect(dialog()).toBeNull();
  await press("Declare war on KOREA…");
  await press("Declaring war…");
  expect(fake.sent).toHaveLength(1);
  await see({ tick: 500 });
  expect(button("Declare war")).toBeTruthy();
});
