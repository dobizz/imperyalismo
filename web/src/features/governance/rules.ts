/**
 * The arithmetic of the Governance section of docs/design/gameplay.md, to estimate what another province would
 * add. The server decides what a nation's load really is, see server/internal/sim/economy/governance.go.
 * governanceCases.json checks that both agree. Everything is in whole numbers and rounded down, as there.
 */
import { distance } from "../../game/path";

/** The part of `GET /api/catalogue` with the numbers of content/balance/governance.yaml. */
export interface SentRules {
  load_per_province: number;
  load_per_population: number;
  load_distance_hexes: number;
  load_new_province: number;
  load_foreign_culture: number;
  capacity_per_governor_seat: number;
  tax_efficiency_minimum_percent: number;
  overextension_per_unrest: number;
  overextension_per_upkeep_percent: number;
  unrest_rebellion: number;
  /** What every province but a capital starts with, in thousandths. */
  start_population_province: number;
}

/** The public content that the governance page needs. */
export interface GovernanceData {
  readonly rules: SentRules;
  /** The main culture of a land province, and that of a nation, which is the only one that it accepts. */
  readonly provinceCulture: (province: string) => string;
  readonly nationCulture: (nation: string) => string;
}

/** Nothing if the server is older than the client and sends no numbers. */
export function newGovernanceData(sent?: {
  governance?: SentRules;
  provinces?: readonly { key: string; culture?: string }[];
  nations?: readonly { key: string; culture: string }[];
}): GovernanceData | undefined {
  if (!sent?.governance) {
    return undefined;
  }
  const provinces = new Map(sent.provinces?.map(({ key, culture }) => [key, culture]));
  const nations = new Map(sent.nations?.map(({ key, culture }) => [key, culture]));
  return {
    rules: sent.governance,
    provinceCulture: (key) => provinces.get(key) ?? "",
    nationCulture: (key) => nations.get(key) ?? "",
  };
}

/** The load of a province by what it comes from, in points. */
export interface Load {
  readonly base: number;
  readonly population: number;
  readonly distance: number;
  readonly new: number;
  readonly culture: number;
}

export const totalLoad = (load: Load): number =>
  load.base + load.population + load.distance + load.new + load.culture;

/** What a load means for a nation with a capacity. */
export interface Judgement {
  readonly load: number;
  readonly capacity: number;
  /** By how much the load exceeds the capacity, in percent of it. */
  readonly overextension: number;
  /** The percentages of the taxes that come in, and of the upkeep of soldiers and ships. */
  readonly taxEfficiency: number;
  readonly armyUpkeep: number;
  /** By how many points an hour the unrest of every province rises. */
  readonly unrestPerHour: number;
}

/** The quotient of two whole numbers that are not negative, rounded down. */
const quotient = (a: number, b: number) => (a - (a % b)) / b;

/** Far beyond anything that a match can reach, as on the server. */
const MOST_OVEREXTENSION = 1_000_000;

export function judge(load: number, capacity: number, rules: SentRules): Judgement {
  const room = Math.max(1, capacity);
  const overextension = Math.min(
    MOST_OVEREXTENSION,
    quotient(Math.max(0, load - room) * 100, room),
  );
  return {
    load,
    capacity,
    overextension,
    taxEfficiency: Math.max(rules.tax_efficiency_minimum_percent, 100 - overextension),
    armyUpkeep: 100 + quotient(overextension, rules.overextension_per_upkeep_percent),
    unrestPerHour: quotient(overextension, rules.overextension_per_unrest),
  };
}

/** In how many hours a province with this unrest rebels, if it goes on rising. */
export function hoursToRebellion(unrest: number, perHour: number, rules: SentRules): number {
  return Math.max(1, quotient(rules.unrest_rebellion - unrest + perHour - 1, perHour));
}

/** What the player's view says of a province of the nation. */
export interface OwnProvince {
  readonly province: string;
  /** The hex of its town: row times the width of the map, plus column. */
  readonly town: number;
  readonly capital: boolean;
  readonly load: Load;
}

/** A province that the nation does not have. */
export interface Candidate {
  readonly province: string;
  readonly town: number;
  readonly culture: string;
}

export interface Question {
  readonly rules: SentRules;
  readonly nationCulture: string;
  /** The load and capacity of the nation now, as the server says. */
  readonly nation: { readonly load: number; readonly capacity: number };
  readonly own: readonly OwnProvince[];
  readonly candidate: Candidate;
  /** Whole population units. The nation cannot know those of a province that is not its own. */
  readonly population: number;
}

export interface Estimate {
  /** The load of the province that is added. */
  readonly added: Load;
  /** The load of each province of the nation after that, by key, also the new one. */
  readonly loads: ReadonlyMap<string, number>;
  readonly before: Judgement;
  readonly after: Judgement;
}

/**
 * What the nation would look like with one more province, which is not connected to its capital yet and has no
 * governor's seat, as far as the client can tell. Nothing else about the nation changes.
 */
export function estimate(question: Question): Estimate {
  const { rules, own, candidate, nation, population } = question;
  // A nation without its capital measures from the first of its provinces. The server numbers them in the
  // order of their keys, so the new one may come first and move everything.
  const capital = own.find((province) => province.capital);
  const first = own.reduce<{ province: string; town: number }>(
    (least, province) => (province.province < least.province ? province : least),
    candidate,
  );
  const home = capital ?? first;
  const toHome = (town: number) => quotient(distance(home.town, town), rules.load_distance_hexes);
  const added: Load = {
    base: rules.load_per_province,
    population: population * rules.load_per_population,
    distance: toHome(candidate.town),
    new: rules.load_new_province,
    culture: candidate.culture === question.nationCulture ? 0 : rules.load_foreign_culture,
  };
  const loads = new Map<string, number>();
  let load = nation.load + totalLoad(added);
  for (const province of own) {
    const now = totalLoad(province.load);
    const then = home === candidate ? now - province.load.distance + toHome(province.town) : now;
    loads.set(province.province, then);
    load += then - now;
  }
  loads.set(candidate.province, totalLoad(added));
  return {
    added,
    loads,
    before: judge(nation.load, nation.capacity, rules),
    after: judge(load, nation.capacity, rules),
  };
}
