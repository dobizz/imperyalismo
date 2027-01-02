import type { Details, Seat } from "./lobby";

export const ID = "01890a5d-ac96-774b-bcce-b302099a8057";

/** A seat for tests. */
export function seat(seat_no: number, changes: Partial<Seat> = {}): Seat {
  return {
    seat_no,
    player: `Player ${seat_no}`,
    you: false,
    controller: "human",
    bot_level: null,
    nation: null,
    picked: false,
    agent: false,
    eliminated: false,
    elimination: null,
    eliminated_tick: null,
    ...changes,
  };
}

/** A match for tests, in which the player is the host and one other player waits. */
export function match(changes: Partial<Details> = {}): Details {
  const seats = changes.seats ?? [seat(1, { player: "Alice", you: true }), seat(2)];
  return {
    id: ID,
    name: "Friday game",
    host: "Alice",
    is_host: true,
    status: "lobby",
    duration_days: 7,
    max_seats: 4,
    seats_taken: seats.length,
    bots: 0,
    private: false,
    tutorial: false,
    late_join: false,
    suspended: false,
    winner: null,
    ended_by: null,
    ...changes,
    seats,
  };
}
