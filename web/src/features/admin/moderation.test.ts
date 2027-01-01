import { expect, test } from "vitest";
import { facts, lasts, moment, wordsFor } from "./moderation";

test("has words for the keys of the server, and shows newer ones as they are", () => {
  expect(["chat_mute", "abuse", "no_rest", "case.open", "brand_new"].map(wordsFor)).toEqual([
    "Muted in the chat",
    "Insults or harassment",
    "Days of play without a rest",
    "Opened the case",
    "brand new",
  ]);
});

test("writes facts in one line without IDs", () => {
  expect(facts({ sanction: "x", match: "y", kind: "ban", days: 1200, none: null, empty: "" })).toBe(
    "kind: Banned, days: 1,200",
  );
  expect(facts({})).toBe("");
  const ends = "2026-10-05T10:00:00Z";
  expect(facts({ key: "mcp_access", source: "admin:x", ends_at: ends })).toBe(
    `key: mcp access, ends at: ${moment(ends)}`,
  );
});

test("says how long a sanction lasts", () => {
  const end = "2026-10-05T10:00:00Z";
  const one = { kind: "ban", ends_at: null, lifted_at: null } as const;
  expect(lasts(one)).toBe("Without an end");
  expect(lasts({ ...one, kind: "warning" })).toBe("");
  expect(lasts({ ...one, ends_at: end })).toBe(`Until ${moment(end)}`);
  expect(lasts({ ...one, ends_at: end, lifted_at: end })).toBe(`Lifted on ${moment(end)}`);
});
