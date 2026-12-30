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
  return days === null ? "No end" : `${days} days`;
}

export function seatName(seat: Pick<Seat, "controller" | "bot_level" | "player">): string {
  if (seat.controller === "bot") {
    return `Bot (${seat.bot_level})`;
  }
  return seat.player ?? "Player without a name";
}

// The server decides. These texts only explain its answers.
const refusals = new Map([
  ["invalid_name", "The name needs 3 to 60 ordinary characters."],
  ["invalid_duration", "That length is not possible."],
  ["invalid_seats", "A match has 2 to 16 seats."],
  ["invalid_bots", "There are too many bots. Leave at least the seat that you take."],
  ["unknown_nation", "Choose a nation from the list."],
  ["not_signed_in", "You are no longer signed in. Reload the page."],
  ["foreign_origin", "The game was opened at an address that the server does not accept."],
  ["premium_required", "That is a premium feature, which your account does not have."],
  ["not_host", "Only the host can start the match."],
  ["not_found", "No such match was found. The invite code may be wrong or the match may be gone."],
  ["match_closed", "It is too late for that: the match has started or was cancelled."],
  ["eliminated", "You have lost this match, so you cannot join it again."],
  ["left_match", "You have left this match, so you cannot join it again."],
  [
    "inspected_match",
    "As a moderator you have opened the case of a player in this match, so you cannot join it.",
  ],
  ["match_full", "This match has no free seat left."],
  [
    "too_many_matches",
    "You are in as many active matches as your account allows. Leave one, or wait until one ends.",
  ],
  ["nation_taken", "Another player has just reserved that nation. Choose a different one."],
  ["too_few_players", "A match needs at least 2 players. Bots count too."],
  ["too_few_nations", "The game does not have enough nations for that many seats."],
]);

/** Whether the server gave a definite answer, so asking again would not change it. */
export function isRefusal(error: unknown, code?: string): boolean {
  return error instanceof ApiError && (code ? error.code === code : error.code !== "internal");
}

/** Says why a request did not work. `texts` has better words for some codes. */
export function explain(error: unknown, texts: Record<string, string> = {}): string {
  const code = error instanceof ApiError ? error.code : "";
  return texts[code] ?? refusals.get(code) ?? "That did not work. Please try again.";
}

/** What other players did between two looks at a match, as sentences. */
export function news(before: Details, after: Details, nationName: (key: string) => string): string {
  const who = (seat: Seat) => (seat.you ? "You" : seatName(seat));
  const same = (a: Seat, b: Seat) => a.seat_no === b.seat_no && a.player === b.player;
  const sentences: string[] = [];
  for (const seat of before.seats) {
    if (!after.seats.some((other) => same(seat, other))) {
      sentences.push(`${who(seat)} left.`);
    }
  }
  for (const seat of after.seats) {
    const old = before.seats.find((other) => same(seat, other));
    if (!old) {
      sentences.push(`${who(seat)} joined.`);
    }
    if (seat.picked && seat.nation && seat.nation !== old?.nation) {
      sentences.push(`${who(seat)} reserved ${nationName(seat.nation)}.`);
    }
  }
  return sentences.join(" ");
}
