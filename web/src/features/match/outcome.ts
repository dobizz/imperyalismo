/** How a match ended for the player, from the last message of the socket or from the lobby API. */
import { EliminationRoute, type GameOver } from "../../net/gen/imperyalismo/v1/server_pb";
import type { Details, Elimination } from "../lobby/lobby";

export interface Outcome {
  /** Unknown is only for a moment: the socket has ended, and the server has not written down why. */
  readonly kind: "won" | "lost" | "over" | "unknown";
  /** How the player lost. Missing if a newer server knows another way. */
  readonly route?: Elimination | undefined;
  /** The match is over for everybody. */
  readonly finished: boolean;
  /** The key of the nation that won, or empty. */
  readonly winner: string;
  /** The match ended because its time was up, so the scores decided. */
  readonly timeUp: boolean;
}

const ROUTES: Partial<Record<EliminationRoute, Elimination>> = {
  [EliminationRoute.MILITARY]: "military",
  [EliminationRoute.ECONOMIC]: "economic",
  [EliminationRoute.DIPLOMATIC]: "diplomatic",
  [EliminationRoute.RESIGNED]: "resigned",
};

/** `ended` says that the server has closed the socket for good because the match is over for the player. */
export function outcomeOf(
  match: Details | undefined,
  over: GameOver | null,
  ended: boolean,
): Outcome | undefined {
  const own = match?.seats.find((seat) => seat.you);
  const first = match?.seats.find((seat) => seat.seat_no === match.winner);
  const finished = over?.matchOver === true || match?.status === "finished";
  const rest = {
    finished,
    winner: over?.winner || (first?.nation ?? ""),
    timeUp: over?.timeUp === true || match?.ended_by === "time",
  };
  if (over?.won || first?.you) {
    return { kind: "won", ...rest };
  }
  if (own?.eliminated || (over && over.route !== EliminationRoute.UNSPECIFIED)) {
    return {
      kind: "lost",
      route: (over && ROUTES[over.route]) ?? own?.elimination ?? undefined,
      ...rest,
    };
  }
  if (finished) {
    return { kind: "over", ...rest };
  }
  return ended ? { kind: "unknown", ...rest } : undefined;
}
