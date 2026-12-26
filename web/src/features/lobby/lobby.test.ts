import { expect, test } from "vitest";
import { ApiError } from "../../net/api";
import { explain, isRefusal, isUnderWay, lengthText, news, seatName } from "./lobby";
import { match, seat } from "./testMatch";

// Every code in the error table of docs/design/architecture.md that a player can cause.
test.each([
  ["invalid_name", "3 to 60"],
  ["invalid_duration", "length"],
  ["invalid_seats", "2 to 16"],
  ["invalid_bots", "too many bots"],
  ["unknown_nation", "from the list"],
  ["not_signed_in", "no longer signed in"],
  ["foreign_origin", "address"],
  ["premium_required", "premium"],
  ["not_host", "Only the host"],
  ["not_found", "No such match"],
  ["match_closed", "too late"],
  ["left_match", "You have left"],
  ["match_full", "no free seat"],
  ["too_many_matches", "as many active matches"],
  ["nation_taken", "Another player"],
  ["too_few_players", "at least 2"],
  ["too_few_nations", "enough nations"],
  ["internal", "Please try again"],
  ["bad_request", "Please try again"],
])("explains %s", (code, text) => {
  expect(explain(new ApiError(code))).toContain(text);
});

test("explains what is not an answer, and prefers better words", () => {
  expect(explain(new TypeError("offline"))).toMatch("Please try again");
  expect(explain(new ApiError("not_host"), { not_host: "No." })).toBe("No.");
});

test("tells a refusal from a failure", () => {
  expect(isRefusal(new ApiError("not_found"))).toBe(true);
  expect(isRefusal(new ApiError("internal"))).toBe(false);
  expect(isRefusal(new TypeError("offline"))).toBe(false);
  expect(isRefusal(new ApiError("not_found"), "not_found")).toBe(true);
  expect(isRefusal(new ApiError("not_host"), "not_found")).toBe(false);
});

test("knows which matches have a map", () => {
  const all = ["lobby", "starting", "running", "paused", "finished", "cancelled"] as const;
  expect(all.filter(isUnderWay)).toEqual(["starting", "running", "paused"]);
});

test("names lengths and seats", () => {
  expect(lengthText(14)).toBe("14 days");
  expect(lengthText(null)).toBe("No end");
  expect(seatName(seat(1, { player: "Bob" }))).toBe("Bob");
  expect(seatName(seat(1, { player: null }))).toBe("Player without a name");
  expect(seatName(seat(1, { player: null, controller: "bot", bot_level: "hard" }))).toBe(
    "Bot (hard)",
  );
});

test("reports who came, went and reserved", () => {
  const you = seat(1, { player: "Alice", you: true });
  const before = match({ seats: [you, seat(2), seat(3)] });
  const after = match({
    seats: [
      { ...you, nation: "ming", picked: true },
      seat(2, { player: "Bob" }),
      seat(3),
      seat(4, { nation: "mali", picked: true }),
    ],
  });
  expect(news(before, after, (key) => key.toUpperCase())).toBe(
    "Player 2 left. You reserved MING. Bob joined. Player 4 joined. Player 4 reserved MALI.",
  );
  expect(news(after, after, String)).toBe("");
  // Assigned at the start, not reserved.
  const assigned = match({ seats: [{ ...you, nation: "ming" }, seat(2), seat(3)] });
  expect(news(before, assigned, String)).toBe("");
});
