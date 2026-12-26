import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import { ID } from "../lobby/testMatch";
import { OverScreen } from "./OverScreen";
import type { Outcome } from "./outcome";

afterEach(cleanup);

function text(changes: Partial<Outcome> & Pick<Outcome, "kind">) {
  const outcome = { finished: false, winner: "", timeUp: false, ...changes };
  render(
    <OverScreen id={ID} name="Friday" outcome={outcome} nationName={(key) => key.toUpperCase()} />,
  );
  return document.body.textContent;
}

test.each([
  ["military", "lost its last province"],
  ["economic", "went bankrupt"],
  ["diplomatic", "a part of its overlord"],
  ["resigned", "You resigned"],
] as const)("says why the player lost: %s", (route, reason) => {
  const words = text({ kind: "lost", route });
  expect(document.activeElement?.textContent).toBe("You have lost");
  expect(words).toContain(reason);
  expect(words).toContain("The match goes on without you. You cannot join it again.");
  expect(words.includes("minor nation")).toBe(route === "economic" || route === "resigned");
  expect(screen.getByRole("link", { name: "Players" }).getAttribute("href")).toBe(`/lobby/${ID}`);
});

test("says who has won", () => {
  expect(text({ kind: "won", finished: true, winner: "ming" })).toContain("last one standing");
  cleanup();
  const lost = text({ kind: "lost", finished: true, winner: "mali" });
  expect(lost).toContain("MALI has won.");
  expect(lost).toContain("The match is over. You cannot join it again.");
  cleanup();
  expect(text({ kind: "over", finished: true })).toContain("Nobody has won.");
  cleanup();
  expect(text({ kind: "unknown" })).toContain("The match is over for you");
});

test("says that the time was up", () => {
  const won = text({ kind: "won", finished: true, timeUp: true, winner: "ming" });
  expect(won).toContain("The time of the match was up");
  expect(won).toContain("Your nation has the highest score.");
  expect(won).not.toContain("last one standing");
  cleanup();
  const over = text({ kind: "over", finished: true, timeUp: true, winner: "mali" });
  expect(over).toContain("The time of the match was up");
  expect(over).toContain("MALI has won.");
});

test("leads to the results only once the match is over for everybody", () => {
  text({ kind: "lost" });
  expect(screen.queryByRole("link", { name: "Results" })).toBeNull();
  cleanup();
  text({ kind: "lost", finished: true });
  expect(screen.getByRole("link", { name: "Results" }).getAttribute("href")).toBe(`/results/${ID}`);
});
