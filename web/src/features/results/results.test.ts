import { expect, test } from "vitest";
import { newCatalogue } from "../economy/catalogue";
import { dayOf, howItEnded, howLost, type MatchEvent, nationOf, timeline, when } from "./results";
import { names, newResults, place } from "./testResults";

test("counts days from the start of the match", () => {
  // The first totals are taken when the first day is over.
  expect([0, 1, 432_000, 432_001, 3_024_000].map(dayOf)).toEqual([1, 1, 1, 2, 7]);
  expect(when(432_000, 7, names)).toBe("Day 1, in 1542");
  expect(when(432_000, null, names)).toBe("Day 1, in 1510");
  expect(when(5, 7, { ...names, catalogue: newCatalogue() })).toBe("Day 1");
});

test("tells what happened in order, and each loss once", () => {
  expect(timeline(newResults(), names).map(({ text }) => text)).toEqual([
    "N4 became a part of N1.",
    "N5 lost its last province.",
    "The Congress adopted the claim of N1 to Luzon, against N2.",
    "The Congress adopted an embargo on N1, brought by N2.",
    "N3 went bankrupt.",
    "The Congress adopted a condemnation of N3, brought by N1.",
  ]);
  // An annexation that fell off the list.
  const [first] = timeline(newResults({ events: [] }), names);
  expect(first?.text).toBe("N4 became a part of another nation.");
});

test("copes with what a newer server says", () => {
  const event = { tick: 1, kind: "eclipse", seat_no: 1, other_seat: 9, province: null };
  const results = newResults({ events: [event as unknown as MatchEvent] });
  expect(timeline(results, names)[0]?.text).toContain("does not know");
  const odd = place(1, { elimination: "boredom" as "military", eliminated_tick: 3, nation: null });
  expect(howLost(odd, 7, names)).toBe("Lost. Day 1, in 1500");
  expect(timeline(newResults({ ranking: [odd], events: [] }), names)[0]?.text).toBe("Seat 1 lost.");
  expect(nationOf(undefined, names)).toBe("Seat without a nation");
});

test("says how it ended", () => {
  expect(howItEnded(newResults())).toContain("time");
  expect(howItEnded(newResults({ ended_by: "last_nation" }))).toContain("nobody but itself");
  expect(howItEnded(newResults({ ended_by: "nobody" }))).toBe("No nation was left.");
});
