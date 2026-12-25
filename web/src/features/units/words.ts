/** Says in plain words how units are, what they do and why an order did not work. */
import {
  CommandResultCode,
  OrderKind,
  Stance,
  SupplyStage,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome, Intention } from "../../net/matchStore";
import type { Unit } from "../../net/view";

const REST = "or the units are routed or aboard a ship";
/** The server says only that it is not possible, so these name what the reason may be. */
const NOT_ABLE: Partial<Record<string, string>> = {
  moveUnits: `None of those units can go: the way there is closed to them, ${REST}.`,
  stopUnits: "None of those units takes orders: they are routed or aboard a ship.",
  attackUnit: `None of those units can attack it: your nation is not at war with its owner, they cannot fight or get there, ${REST}.`,
  patrolUnits: `None of those units can patrol there: they cannot fight or get there, ${REST}.`,
  guardUnits: `None of those units can guard that: they cannot get there, ${REST}.`,
  embarkUnits: `Nobody can go aboard: the ship is full or carries no units, nobody can walk to it, ${REST}.`,
  disembarkShips: "Nobody can go ashore: no unit is aboard, or no ship can lie next to that hex.",
  disbandUnit:
    "The unit was not disbanded. Units aboard and ships with units aboard cannot be, nor those of a nation without a province.",
  declareWar:
    "War was not declared. You are at war already, a truce holds, you have given notice before, or your nation is bankrupt.",
};

const INVALID_TARGET: Partial<Record<string, string>> = {
  attackUnit: "The attack was not ordered. You no longer see that unit, or some of yours are gone.",
  embarkUnits: "The order was not given. The ship or some of the units are gone.",
  declareWar: "War was not declared, because that nation is not in this match.",
};

/** Says why an order to units did not work, or nothing if it did. */
export function describeRefusal(kind: Intention["case"], outcome: CommandOutcome): string {
  switch (outcome.status) {
    case "accepted":
      return "";
    case "unanswered":
      return "The connection was lost, so the order may not have arrived.";
    case "not-sent":
      return "The order could not be sent.";
    case "rejected":
      switch (outcome.code) {
        case CommandResultCode.INVALID_TARGET:
          return INVALID_TARGET[kind ?? ""] ?? "Some of those units can no longer be given orders.";
        case CommandResultCode.NOT_ABLE:
          return NOT_ABLE[kind ?? ""] ?? "None of those units can do that now.";
        case CommandResultCode.RATE_LIMITED:
          return "You are giving orders too fast.";
        default:
          return "The server refused the order.";
      }
  }
}

const ORDERS: Partial<Record<OrderKind, string>> = {
  [OrderKind.MOVE]: "Moves",
  [OrderKind.ATTACK_MOVE]: "Moves and attacks on the way",
  [OrderKind.ATTACK]: "Attacks",
  [OrderKind.PATROL]: "Patrols",
  [OrderKind.GUARD]: "Guards",
  [OrderKind.EMBARK]: "Goes aboard",
  [OrderKind.DISEMBARK]: "Lands units",
};

/** What the player's own unit is doing. */
export function describeOrder({ routed, aboard, order }: Unit): string {
  if (aboard !== undefined) {
    return "Aboard a ship";
  }
  if (routed) {
    return "Routed: it flees and takes no orders until it has rallied";
  }
  return order ? (ORDERS[order.kind] ?? "Has an order") : "No order";
}

export const STANCES = [Stance.HOLD, Stance.DEFENSIVE, Stance.AGGRESSIVE] as const;

const STANCE_NAMES: Partial<Record<Stance, string>> = {
  [Stance.HOLD]: "Hold",
  [Stance.DEFENSIVE]: "Defensive",
  [Stance.AGGRESSIVE]: "Aggressive",
};

export function describeStance(stance: Stance | undefined): string {
  return STANCE_NAMES[stance ?? Stance.UNSPECIFIED] ?? "Unknown";
}

const STAGES: Partial<Record<SupplyStage, string>> = {
  [SupplyStage.RATIONS]: "On rations: food is short",
  [SupplyStage.SHORT]: "Short of food: morale falls and it fights worse",
  [SupplyStage.STARVING]: "Starving: it loses strength and morale",
};

/** How the player's own unit is supplied. `goods` are what its type uses besides food. */
export function describeSupply({ supply, lacksGoods }: Unit, goods: string): string {
  const food = supply === undefined ? "" : (STAGES[supply] ?? "Short of supply");
  const other = lacksGoods ? `Lacks ${goods || "supplies"}: it deals less` : "";
  return [food, other].filter(Boolean).join(". ") || "Supplied";
}

/** How much is left of the strength of a foreign unit, which is known only in quarters. */
export function describeQuarters(strength: number): string {
  return `about ${strength} of 4 quarters of its strength`;
}
