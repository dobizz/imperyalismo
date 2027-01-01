/** The results of a match that is over, from `GET /api/matches/{id}/results`, and the words for them. */

import { formatFacts, type Line, type MessageKey, t } from "../../i18n";
import type { Catalogue } from "../economy/catalogue";
import { type Elimination, matchApi, type Seat, seatName } from "../lobby/lobby";
import { yearText } from "../technology/time";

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
  return year === undefined
    ? t("results.day4", { day: dayOf(tick) })
    : t("results.dayIn", { day: dayOf(tick), year: yearText(year) });
}

export function nationOf(place: Place | undefined, { nationName }: Names): string {
  if (place?.nation) {
    return nationName(place.nation);
  }
  return place ? t("results.seat", { seat: place.seat_no }) : t("results.seatWithoutANation");
}

export const playerOf = (place: Place) => seatName(place);

/** How a nation lost, alone and as a sentence about it. */
const LOST = {
  military: ["results.lostItsLastProvince", "results.lostItsLastProvince2"],
  economic: ["results.wentBankrupt", "results.wentBankrupt2"],
  diplomatic: ["results.becameAPartOfAnotherNation", "results.becameAPartOfAnotherNation2"],
  resigned: ["results.resigned", "results.resigned2"],
} as const satisfies Record<Elimination, readonly [MessageKey, MessageKey]>;
// The server may be newer than this page.
const lostAs = (how: Elimination) => LOST[how] ?? (["results.lost", "results.lost2"] as const);

/** How and when a nation lost: "Went bankrupt. Day 3, in 1512". */
export function howLost(place: Place, days: number | null, names: Names): string {
  const { elimination, eliminated_tick: tick } = place;
  if (!elimination || tick === null) {
    return "";
  }
  return formatFacts([t(lostAs(elimination)[0]), when(tick, days, names)], ". ");
}

export function howItEnded({ ended_by }: Results): string {
  switch (ended_by) {
    case "time":
      return t("results.theTimeOfTheMatchWas");
    case "last_nation":
      return t("results.allOtherNationsHadLostThe");
    default:
      return t("results.noNationWasLeft");
  }
}

export interface Entry extends Line {
  readonly tick: number;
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
    return [
      {
        key: `lost ${seat_no}`,
        tick,
        text: t(lostAs(elimination)[1], { nation: nation(seat_no) }),
      },
    ];
  });
  const happened = events.map(
    (event, i): Entry => ({
      key: `event ${i}`, // The list of a match that is over never changes.
      tick: event.tick,
      text: describe(event, nation, names),
    }),
  );
  return [...happened, ...lost].sort((a, b) => a.tick - b.tick);
}

function describe(event: MatchEvent, nation: (seat: number) => string, names: Names): string {
  const [seat, other] = [nation(event.seat_no), nation(event.other_seat)];
  switch (event.kind) {
    case "annexation":
      return t("results.becameAPartOf", { seat, other });
    case "embargo":
      return t("results.theCongressAdoptedAnEmbargoOn", { other, seat });
    case "claim":
      return t("results.theCongressAdoptedTheClaimOf", {
        seat,
        province: names.catalogue.province(event.province ?? ""),
        other,
      });
    case "condemnation":
      return t("results.theCongressAdoptedACondemnationOf", { other, seat });
    default:
      return t("results.somethingHappenedThatThisVersionOf");
  }
}
