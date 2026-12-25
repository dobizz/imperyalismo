import { expect, test } from "vitest";
import {
  CommandResultCode,
  OrderKind,
  Stance,
  SupplyStage,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { Intention } from "../../net/matchStore";
import type { Unit } from "../../net/view";
import {
  describeOrder,
  describeQuarters,
  describeRefusal,
  describeStance,
  describeSupply,
} from "./words";

const NEWER = 99;
const unit = (more: Partial<Unit> = {}): Unit => ({
  ...{ id: 1n, column: 0, row: 0, owner: "ming", type: "archers" },
  ...more,
});
const order = (kind: OrderKind) => ({ kind }) as NonNullable<Unit["order"]>;
const refused = (kind: Intention["case"], code: CommandResultCode) =>
  describeRefusal(kind, { status: "rejected", code, tick: 1 });

test("says why an order did not work", () => {
  expect(describeRefusal("moveUnits", { status: "accepted", tick: 1 })).toBe("");
  expect(describeRefusal("moveUnits", { status: "unanswered" })).toMatch("connection");
  expect(describeRefusal("moveUnits", { status: "not-sent", reason: "closed" })).toMatch(
    "could not be sent",
  );
  expect(refused("moveUnits", CommandResultCode.RATE_LIMITED)).toMatch("too fast");
  expect(refused("moveUnits", CommandResultCode.MALFORMED)).toMatch("refused");
});

test("says what may be wrong with an order that is not possible", () => {
  const { NOT_ABLE, INVALID_TARGET } = CommandResultCode;
  expect(refused("moveUnits", NOT_ABLE)).toMatch("routed or aboard");
  expect(refused("attackUnit", NOT_ABLE)).toMatch("not at war with its owner");
  expect(refused("declareWar", NOT_ABLE)).toMatch("a truce holds");
  expect(refused("setStance", NOT_ABLE)).toMatch("can do that now");
  expect(refused(undefined, NOT_ABLE)).toMatch("can do that now");
  expect(refused("attackUnit", INVALID_TARGET)).toMatch("no longer see that unit");
  expect(refused("moveUnits", INVALID_TARGET)).toMatch("no longer be given orders");
  expect(refused(undefined, INVALID_TARGET)).toMatch("no longer be given orders");
});

test("says what a unit does", () => {
  expect(describeOrder(unit())).toBe("No order");
  expect(describeOrder(unit({ order: order(OrderKind.PATROL) }))).toBe("Patrols");
  expect(describeOrder(unit({ order: order(NEWER as OrderKind) }))).toBe("Has an order");
  expect(describeOrder(unit({ routed: true }))).toMatch("Routed");
  expect(describeOrder(unit({ aboard: 5n }))).toBe("Aboard a ship");
});

test("names the stances", () => {
  expect(describeStance(Stance.HOLD)).toBe("Hold");
  expect(describeStance(undefined)).toBe("Unknown");
});

test("says how a unit is supplied and what it lacks", () => {
  expect(describeSupply(unit(), "gunpowder")).toBe("Supplied");
  expect(describeSupply(unit({ supply: SupplyStage.RATIONS }), "")).toMatch("On rations");
  expect(describeSupply(unit({ supply: NEWER as SupplyStage }), "")).toBe("Short of supply");
  expect(describeSupply(unit({ lacksGoods: true }), "gunpowder")).toMatch("Lacks gunpowder");
  expect(describeSupply(unit({ supply: SupplyStage.STARVING, lacksGoods: true }), "")).toBe(
    "Starving: it loses strength and morale. Lacks supplies: it deals less",
  );
});

test("says the strength of foreign units only in quarters", () => {
  expect(describeQuarters(3)).toBe("about 3 of 4 quarters of its strength");
});
