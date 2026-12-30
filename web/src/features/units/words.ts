/** Says in plain words how units are, what they do and why an order did not work. */

import { formatFacts, t } from "../../i18n";
import {
  CommandResultCode,
  OrderKind,
  Stance,
  SupplyStage,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome, Intention } from "../../net/matchStore";
import type { Unit } from "../../net/view";

/** The server says only that it is not possible, so these name what the reason may be. */
const NOT_ABLE: Partial<Record<string, string>> = {
  moveUnits: t("units.noneOfThoseUnitsCanGo"),
  stopUnits: t("units.noneOfThoseUnitsTakesOrders"),
  attackUnit: t("units.noneOfThoseUnitsCanAttack"),
  patrolUnits: t("units.noneOfThoseUnitsCanPatrol"),
  guardUnits: t("units.noneOfThoseUnitsCanGuard"),
  embarkUnits: t("units.nobodyCanGoAboardTheShip"),
  disembarkShips: t("units.nobodyCanGoAshoreNoUnit"),
  disbandUnit: t("units.theUnitWasNotDisbandedUnits"),
  declareWar: t("units.warWasNotDeclaredYouAre"),
};

const INVALID_TARGET: Partial<Record<string, string>> = {
  attackUnit: t("units.theAttackWasNotOrderedYou"),
  embarkUnits: t("units.theOrderWasNotGivenThe"),
  declareWar: t("units.warWasNotDeclaredBecauseThat"),
};

/** Says why an order to units did not work, or nothing if it did. */
export function describeRefusal(kind: Intention["case"], outcome: CommandOutcome): string {
  switch (outcome.status) {
    case "accepted":
      return "";
    case "unanswered":
      return t("units.theConnectionWasLostSoThe");
    case "not-sent":
      return t("units.theOrderCouldNotBeSent");
    case "rejected":
      switch (outcome.code) {
        case CommandResultCode.INVALID_TARGET:
          return INVALID_TARGET[kind ?? ""] ?? t("units.someOfThoseUnitsCanNo");
        case CommandResultCode.NOT_ABLE:
          return NOT_ABLE[kind ?? ""] ?? t("units.noneOfThoseUnitsCanDo");
        case CommandResultCode.RATE_LIMITED:
          return t("units.youAreGivingOrdersTooFast");
        default:
          return t("units.theServerRefusedTheOrder");
      }
  }
}

const ORDERS: Partial<Record<OrderKind, string>> = {
  [OrderKind.MOVE]: t("units.moves"),
  [OrderKind.ATTACK_MOVE]: t("units.movesAndAttacksOnTheWay"),
  [OrderKind.ATTACK]: t("units.attacks"),
  [OrderKind.PATROL]: t("units.patrols"),
  [OrderKind.GUARD]: t("units.guards"),
  [OrderKind.EMBARK]: t("units.goesAboard"),
  [OrderKind.DISEMBARK]: t("units.landsUnits"),
};

/** What the player's own unit is doing. */
export function describeOrder({ routed, aboard, order }: Unit): string {
  if (aboard !== undefined) {
    return t("units.aboardAShip");
  }
  if (routed) {
    return t("units.routedItFleesAndTakesNo");
  }
  return order ? (ORDERS[order.kind] ?? t("units.hasAnOrder")) : t("units.noOrder");
}

export const STANCES = [Stance.HOLD, Stance.DEFENSIVE, Stance.AGGRESSIVE] as const;

const STANCE_NAMES: Partial<Record<Stance, string>> = {
  [Stance.HOLD]: t("units.hold"),
  [Stance.DEFENSIVE]: t("units.defensive"),
  [Stance.AGGRESSIVE]: t("units.aggressive"),
};

export function describeStance(stance: Stance | undefined): string {
  return STANCE_NAMES[stance ?? Stance.UNSPECIFIED] ?? t("units.unknown");
}

const STAGES: Partial<Record<SupplyStage, string>> = {
  [SupplyStage.RATIONS]: t("units.onRationsFoodIsShort"),
  [SupplyStage.SHORT]: t("units.shortOfFoodMoraleFallsAnd"),
  [SupplyStage.STARVING]: t("units.starvingItLosesStrengthAndMorale"),
};

/** How the player's own unit is supplied. `goods` are what its type uses besides food. */
export function describeSupply({ supply, lacksGoods }: Unit, goods: string): string {
  const food = supply === undefined ? "" : (STAGES[supply] ?? t("units.shortOfSupply"));
  const other = lacksGoods
    ? t("units.lacksItDealsLess", { goods: goods || t("units.supplies") })
    : "";
  return formatFacts([food, other], ". ") || t("units.supplied");
}

/** How much is left of the strength of a foreign unit, which is known only in quarters. */
export function describeQuarters(strength: number): string {
  return t("units.aboutOf4QuartersOfIts", { strength });
}
