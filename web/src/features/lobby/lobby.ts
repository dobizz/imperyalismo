import { formatFacts, t } from "../../i18n";
import { ApiError } from "../../net/api";

/** Types of the lobby API, see docs/design/architecture.md. */
export type MatchStatus = "lobby" | "starting" | "running" | "paused" | "finished" | "cancelled";

export interface Summary {
  id: string;
  name: string;
  /** Null if the host has no name or deleted the account. */
  host: string | null;
  is_host: boolean;
  status: MatchStatus;
  /** Null for a match without an end. */
  duration_days: number | null;
  max_seats: number;
  seats_taken: number;
  bots: number;
  private: boolean;
  /** The player learns the game in it, and it counts for nothing. */
  tutorial: boolean;
  /** It runs, and a player can still take over a nation of a computer player. */
  late_join: boolean;
  /** The game was updated since it began, so it stands still until the operator does something. */
  suspended: boolean;
}

/** How a nation lost the game. */
export type Elimination = "military" | "economic" | "diplomatic" | "resigned";

export interface Seat {
  seat_no: number;
  /** Null for a bot and for a deleted account. */
  player: string | null;
  you: boolean;
  controller: "human" | "bot";
  bot_level: string | null;
  /** The key of a nation, or null until one is reserved or assigned. */
  nation: string | null;
  /** The player reserved the nation. */
  picked: boolean;
  /** The player lets an AI agent play. It says nothing of whether one is there. */
  agent: boolean;
  /** The nation has lost the game. */
  eliminated: boolean;
  /** How and when, in ticks. Null for the seats of others, too. */
  elimination: Elimination | null;
  eliminated_tick: number | null;
}

export interface Details extends Summary {
  seats: Seat[];
  /** The number of the seat that has won, or null. */
  winner: number | null;
  /** Why the match ended. Null while it goes on, and for a match from before there were results. */
  ended_by: "time" | "last_nation" | "nobody" | null;
  /** Only for the host of a private match. */
  invite_code?: string;
}

export const MATCHES = "/api/matches";
export const matchApi = (id: string) => `${MATCHES}/${id}`;
export const lobbyPage = (id: string) => `/lobby/${id}`;
export const mapPage = (id: string) => `/match/${id}`;

/** Where a player goes who has just joined. */
export const matchPage = ({ id, status }: Summary) =>
  (isUnderWay(status) ? mapPage : lobbyPage)(id);

/** Whether the match has a map to open. */
export function isUnderWay(status: MatchStatus): boolean {
  return status === "starting" || status === "running" || status === "paused";
}

export function lengthText(days: number | null): string {
  return days === null ? t("lobby.noEnd") : t("lobby.days", { days });
}

/** The levels of bots, from the weakest to the strongest. */
export const LEVELS = [
  { level: "easy", name: t("lobby.easy") },
  { level: "medium", name: t("lobby.medium") },
  { level: "hard", name: t("lobby.hard") },
  { level: "insane", name: t("lobby.insane") },
] as const;

const levelName = (level: string | null) =>
  LEVELS.find((one) => one.level === level)?.name ?? t("lobby.unknownLevel");

export function seatName(seat: Pick<Seat, "controller" | "bot_level" | "player">): string {
  if (seat.controller === "bot") {
    return t("lobby.bot", { level: levelName(seat.bot_level) });
  }
  return seat.player ?? t("lobby.playerWithoutAName");
}

// The server decides. These texts only explain its answers.
const refusals = new Map([
  ["invalid_name", t("lobby.theNameNeeds3To60")],
  ["invalid_duration", t("lobby.thatLengthIsNotPossible")],
  ["invalid_seats", t("lobby.aMatchHas2To16")],
  ["invalid_bots", t("lobby.thereAreTooManyBotsLeave")],
  ["unknown_nation", t("lobby.chooseANationFromTheList")],
  ["not_signed_in", t("lobby.youAreNoLongerSignedIn")],
  ["foreign_origin", t("lobby.theGameWasOpenedAtAn")],
  ["premium_required", t("lobby.thatIsAPremiumFeatureWhich")],
  ["not_host", t("lobby.onlyTheHostCanStartThe")],
  ["not_found", t("lobby.noSuchMatchWasFoundThe")],
  ["match_closed", t("lobby.itIsTooLateForThat")],
  ["eliminated", t("lobby.youHaveLostThisMatchSo")],
  ["left_match", t("lobby.youHaveLeftThisMatchSo")],
  ["inspected_match", t("lobby.asAModeratorYouHaveOpened")],
  ["match_full", t("lobby.thisMatchHasNoFreeSeat")],
  ["too_many_matches", t("lobby.youAreInAsManyActive")],
  ["nation_taken", t("lobby.anotherPlayerHasJustReservedThat")],
  ["too_few_players", t("lobby.aMatchNeedsAtLeast2")],
  ["too_few_nations", t("lobby.theGameDoesNotHaveEnough")],
]);

/** Whether the server gave a definite answer, so asking again would not change it. */
export function isRefusal(error: unknown, code?: string): boolean {
  return error instanceof ApiError && (code ? error.code === code : error.code !== "internal");
}

/** Says why a request did not work. `texts` has better words for some codes. */
export function explain(error: unknown, texts: Record<string, string> = {}): string {
  const code = error instanceof ApiError ? error.code : "";
  return texts[code] ?? refusals.get(code) ?? t("lobby.thatDidNotWorkPleaseTry");
}

/** What other players did between two looks at a match, as sentences. */
export function news(before: Details, after: Details, nationName: (key: string) => string): string {
  const same = (a: Seat, b: Seat) => a.seat_no === b.seat_no && a.player === b.player;
  const sentences: string[] = [];
  for (const seat of before.seats) {
    if (!after.seats.some((other) => same(seat, other))) {
      sentences.push(
        seat.you ? t("lobby.youLeft") : t("lobby.leftMatch", { name: seatName(seat) }),
      );
    }
  }
  for (const seat of after.seats) {
    const old = before.seats.find((other) => same(seat, other));
    if (!old) {
      sentences.push(seat.you ? t("lobby.youJoined") : t("lobby.joined", { name: seatName(seat) }));
    }
    if (seat.picked && seat.nation && seat.nation !== old?.nation) {
      const nation = nationName(seat.nation);
      sentences.push(
        seat.you
          ? t("lobby.youReserved", { nation })
          : t("lobby.reserved", { name: seatName(seat), nation }),
      );
    }
  }
  return formatFacts(sentences, " ");
}
