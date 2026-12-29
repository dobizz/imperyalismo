/** The results of a match that is over, from `GET /api/matches/{id}/results`, and the words for them. */
import type { Catalogue } from "../economy/catalogue";
import { type Elimination, matchApi, type Seat, seatName } from "../lobby/lobby";

export interface Place extends Pick<Seat, "seat_no" | "player" | "you" | "controller"> {
  /** 1 is the best. Nations that lost at the same moment share one. Null for a player who is not ranked. */
  rank: number | null;
  bot_level: string | null;
  nation: string | null;
  economy: number;
  diplomacy: number;
  military: number;
  total: number;
  /** How and when the nation lost, or null. */
  elimination: Elimination | null;
  eliminated_tick: number | null;
}

export interface MatchEvent {
  tick: number;
  kind: "annexation" | "embargo" | "claim" | "condemnation";
  /** The nation that was annexed, or that brought a resolution. */
  seat_no: number;
  /** The overlord, or the nation that the resolution is against. */
  other_seat: number;
  /** The key of a claimed province, otherwise null. */
  province: string | null;
}

export interface Day {
  tick: number;
  totals: { seat_no: number; total: number }[];
}

export interface Results {
  id: string;
  name: string;
  /** Null for a match without an end. */
  duration_days: number | null;
  ended_by: "time" | "last_nation" | "nobody";
  end_tick: number;
  /** The number of a seat, or null. */
  winner: number | null;
  /** The best first. */
  ranking: Place[];
  events: MatchEvent[];
  days: Day[];
}

export interface Names {
  readonly catalogue: Catalogue;
  readonly nationName: (key: string) => string;
}

export const resultsApi = (id: string) => `${matchApi(id)}/results`;
export const resultsPage = (id: string) => `/results/${id}`;

/** The server runs 5 ticks a second. */
const TICKS_PER_DAY = 432_000;

/** The day of the match in which a tick was, from 1. */
export function dayOf(tick: number): number {
  return Math.max(1, Math.ceil(tick / TICKS_PER_DAY));
}

/** Writes when something happened: "Day 3, in 1512". */
export function when(tick: number, days: number | null, { catalogue }: Names): string {
  const year = catalogue.knowledge.year(tick, days);
  return year === undefined ? `Day ${dayOf(tick)}` : `Day ${dayOf(tick)}, in ${year}`;
}

export function nationOf(place: Place | undefined, { nationName }: Names): string {
  return place?.nation ? nationName(place.nation) : `Seat ${place?.seat_no ?? "without a nation"}`;
}

export const playerOf = (place: Place) => seatName(place);

const LOST: Readonly<Record<Elimination, string>> = {
  military: "Lost its last province",
  economic: "Went bankrupt",
  diplomatic: "Became a part of another nation",
  resigned: "Resigned",
};

/** How and when a nation lost: "Went bankrupt. Day 3, in 1512". */
export function howLost(place: Place, days: number | null, names: Names): string {
  const { elimination, eliminated_tick: tick } = place;
  if (!elimination || tick === null) {
    return "";
  }
  return `${LOST[elimination] ?? "Lost"}. ${when(tick, days, names)}`;
}

export function howItEnded({ ended_by }: Results): string {
  switch (ended_by) {
    case "time":
      return "The time of the match was up, so the scores decided.";
    case "last_nation":
      return "All other nations had lost. The scores of the winner compare it with nobody but itself.";
    default:
      return "No nation was left.";
  }
}

export interface Entry {
  tick: number;
  text: string;
}

/** What everybody could see happen in the match, in order: the nations that lost, and what the Congress adopted. */
export function timeline({ ranking, events }: Results, names: Names): Entry[] {
  const seats = new Map(ranking.map((place) => [place.seat_no, place]));
  const nation = (seat: number) => nationOf(seats.get(seat), names);
  const annexed = new Set(events.flatMap((e) => (e.kind === "annexation" ? [e.seat_no] : [])));
  const lost = ranking.flatMap((place): Entry[] => {
    const { elimination, eliminated_tick: tick, seat_no } = place;
    // The annexation says more.
    if (!elimination || tick === null || (elimination === "diplomatic" && annexed.has(seat_no))) {
      return [];
    }
    const text = LOST[elimination] ?? "Lost";
    return [{ tick, text: `${nation(seat_no)} ${text[0]?.toLowerCase()}${text.slice(1)}.` }];
  });
  const happened = events.map(
    (event): Entry => ({ tick: event.tick, text: describe(event, nation, names) }),
  );
  return [...happened, ...lost].sort((a, b) => a.tick - b.tick);
}

function describe(event: MatchEvent, nation: (seat: number) => string, names: Names): string {
  const [seat, other] = [nation(event.seat_no), nation(event.other_seat)];
  switch (event.kind) {
    case "annexation":
      return `${seat} became a part of ${other}.`;
    case "embargo":
      return `The Congress adopted an embargo on ${other}, brought by ${seat}.`;
    case "claim":
      return `The Congress adopted the claim of ${seat} to ${names.catalogue.province(event.province ?? "")}, against ${other}.`;
    case "condemnation":
      return `The Congress adopted a condemnation of ${other}, brought by ${seat}.`;
    default:
      return "Something happened that this version of the game does not know.";
  }
}
