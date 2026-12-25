/** The part of `GET /api/catalogue` about units and war, for display. */
import type { Movement } from "../../game/selection";
import { type Amount, amounts, type SentAmount } from "../economy/catalogue";

/** A unit type. A server that is older than the client sends only the first two. */
export interface SentUnitType {
  key: string;
  name: string;
  class?: string;
  upkeep?: number;
  food?: number;
  supplies?: SentAmount[];
  requires?: string[];
}

export interface SentMilitary {
  units?: SentUnitType[];
  /** How many land units each type of ship takes aboard, for those that take any. */
  carries?: Record<string, number>;
  movement?: {
    land_costs: number[];
    sea_costs: number[];
    ships: string[];
    units_per_order: number;
    waypoints_per_order: number;
  };
  war?: {
    relation: number;
    relation_no_cause: number;
    reputation_no_cause: number;
    unrest_no_cause: number;
    relation_treaty_broken: number;
    reputation_treaty_broken: number;
  };
}

export interface UnitType {
  /** Empty for civilians. */
  readonly class: string;
  /** Per minute, of money and of any food. */
  readonly upkeep: bigint;
  readonly food: bigint;
  /** What else it uses in a minute. */
  readonly supplies: readonly Amount[];
  /** The keys of the technologies that it needs. */
  readonly requires: readonly string[];
}

/** The points that a declaration of war changes, all of them signed. */
export interface WarCosts {
  readonly relation: number;
  readonly relationNoCause: number;
  readonly reputationNoCause: number;
  readonly unrestNoCause: number;
  readonly relationTreatyBroken: number;
  readonly reputationTreatyBroken: number;
}

export interface MilitaryData {
  /** By key. Empty until the data has loaded. */
  readonly units: ReadonlyMap<string, UnitType>;
  readonly carries: ReadonlyMap<string, number>;
  /** Undefined until the data has loaded. */
  readonly movement: Movement | undefined;
  readonly war: WarCosts | undefined;
}

export function newMilitaryData(sent?: SentMilitary): MilitaryData {
  const { movement, war } = sent ?? {};
  return {
    units: new Map(
      sent?.units?.map((unit) => [
        unit.key,
        {
          class: unit.class ?? "",
          upkeep: BigInt(unit.upkeep ?? 0),
          food: BigInt(unit.food ?? 0),
          supplies: amounts(unit.supplies ?? []),
          requires: unit.requires ?? [],
        },
      ]),
    ),
    carries: new Map(Object.entries(sent?.carries ?? {})),
    movement: movement && {
      landCosts: movement.land_costs,
      seaCosts: movement.sea_costs,
      ships: new Set(movement.ships),
      unitsPerOrder: movement.units_per_order,
      waypointsPerOrder: movement.waypoints_per_order,
    },
    war: war && {
      relation: war.relation,
      relationNoCause: war.relation_no_cause,
      reputationNoCause: war.reputation_no_cause,
      unrestNoCause: war.unrest_no_cause,
      relationTreatyBroken: war.relation_treaty_broken,
      reputationTreatyBroken: war.reputation_treaty_broken,
    },
  };
}
