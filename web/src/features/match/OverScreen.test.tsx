import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import { ID } from "../lobby/testMatch";
import { OverScreen } from "./OverScreen";
import type { Outcome } from "./outcome";

afterEach(cleanup);

function text(changes: Partial<Outcome> & Pick<Outcome, "kind">) {
  const outcome = { finished: false, winner: "", ...changes };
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
