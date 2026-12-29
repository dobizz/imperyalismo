import { newCatalogue } from "../economy/catalogue";
import { ID } from "../lobby/testMatch";
import type { Names, Place, Results } from "./results";

export const names: Names = {
  catalogue: newCatalogue({
    goods: [],
    provinces: [{ key: "luzon", name: "Luzon" }],
    buildings: [],
    artisan_cost: [],
    master_cost: [],
    survey_cost: [],
    survey_minutes: 0,
    capital_move_cost: [],
    capital_move_minutes: 0,
    calendar: { first_year: 1500, year_ticks: { "0": 43_200, "7": 10_080 } },
  }),
  nationName: (key) => key.toUpperCase(),
};

export function place(seat_no: number, changes: Partial<Place> = {}): Place {
  return {
    seat_no,
    rank: seat_no,
    player: `Player ${seat_no}`,
    you: false,
    controller: "human",
    bot_level: null,
    nation: `n${seat_no}`,
    economy: 0,
    diplomacy: 0,
    military: 0,
    total: 0,
    elimination: null,
    eliminated_tick: null,
    ...changes,
  };
}

/** The results of a match of five nations. The player came second. */
export function newResults(changes: Partial<Results> = {}): Results {
  return {
    id: ID,
    name: "Friday game",
    duration_days: 7,
    ended_by: "time",
    end_tick: 3_024_000,
    winner: 1,
    ranking: [
      place(1, { economy: 900, diplomacy: 80, military: 7, total: 987 }),
      place(2, { you: true, player: "Alice", economy: 500, total: 500 }),
      place(3, {
        controller: "bot",
        bot_level: "hard",
        player: null,
        elimination: "economic",
        eliminated_tick: 500_000,
      }),
      place(4, { player: null, elimination: "diplomatic", eliminated_tick: 700 }),
      place(5, { rank: 4, elimination: "military", eliminated_tick: 700 }),
    ],
    events: [
      { tick: 700, kind: "annexation", seat_no: 4, other_seat: 1, province: null },
      { tick: 800, kind: "claim", seat_no: 1, other_seat: 2, province: "luzon" },
      { tick: 900, kind: "embargo", seat_no: 2, other_seat: 1, province: null },
      { tick: 600_000, kind: "condemnation", seat_no: 1, other_seat: 3, province: null },
    ],
    days: [
      {
        tick: 432_000,
        totals: [
          { seat_no: 1, total: 300 },
          { seat_no: 2, total: 600 },
          { seat_no: 3, total: 100 },
        ],
      },
      {
        tick: 864_000,
        totals: [
          { seat_no: 1, total: 987 },
          { seat_no: 2, total: 500 },
        ],
      },
    ],
    ...changes,
  };
}
