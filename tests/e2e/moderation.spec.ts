import type { Page } from "@playwright/test";
import { chooseName, expect, signIn, test } from "./fixtures";
import { another, call, makeModerator } from "./players";
import { screenReady } from "./ready";

// A player reports another one, a moderator suspends that one, and the player reads why and appeals.

async function enter(page: Page, username: "alice" | "bob" | "carol", name: string) {
  await page.goto("/");
  await signIn(page, username);
  await chooseName(page, name);
}

test("a report leads to a sanction, which the player sees and appeals against", async ({
  page: carol,
  browser,
  baseURL: url,
}, testInfo) => {
  test.setTimeout(120_000);
  const baseURL = url ?? "";
  const [first, second] = [await another(browser, baseURL), await another(browser, baseURL)];
  const [alice, bob] = [first.page, second.page];
  await enter(carol, "carol", "Sulayman");
  await enter(alice, "alice", "Lapulapu");
  await enter(bob, "bob", "Humabon");
  const { id } = await call(carol, baseURL, "post", "/api/matches", {
    name: "Rude words",
    duration_days: 7,
    max_seats: 3,
    bots: [],
  });
  await call(alice, baseURL, "post", `/api/matches/${id}/join`);
  // A page that keeps asking for the matches would report the refusals after the suspension as errors.
  await alice.goto("about:blank");

  await carol.goto(`/lobby/${id}`);
  await carol.getByText("Report a player").click();
  await carol.getByLabel("Player", { exact: true }).selectOption("Lapulapu");
  await carol.getByLabel("What is wrong?").selectOption("Insults or harassment");
  await carol.getByLabel(/What happened/).fill("Insulted everybody");
  await carol.getByRole("button", { name: "Send the report" }).click();
  await expect(carol.getByText("The moderators will look at your report")).toBeVisible();

  await expect(bob.getByRole("link", { name: "Cases" })).toHaveCount(0);
  await makeModerator(bob);
  await bob.reload();
  await bob.getByRole("link", { name: "Cases" }).click();
  await bob.getByRole("link", { name: "Open the case: Lapulapu" }).click();
  const reports = bob.getByRole("region", { name: "Reports" });
  await expect(reports.getByText("Insulted everybody")).toBeVisible();
  await bob.getByRole("button", { name: "Show the evidence from Rude words" }).click();
  await expect(bob.getByText("Match: lobby, tick 0. Seat 2, no nation yet.")).toBeVisible();
  // Whoever has seen the case cannot play in the match any more.
  const join = await bob.request.post(`/api/matches/${id}/join`, {
    data: {},
    headers: { Origin: baseURL },
  });
  expect([join.status(), await join.json()]).toEqual([409, { error: "inspected_match" }]);

  await bob.getByLabel("Sanction", { exact: true }).selectOption("Suspended");
  await bob.getByLabel("Days", { exact: true }).fill("7");
  await bob.getByLabel("Reason").fill("Insults in the chat");
  await bob.getByRole("button", { name: "Issue the sanction" }).click();
  await expect(bob.getByText("The sanction is in force.")).toBeFocused();
  await bob.getByRole("button", { name: "Acted on: the report by Sulayman" }).click();
  await expect(reports.getByRole("button")).toHaveCount(0);
  await bob.screenshot({ path: testInfo.outputPath("case.png"), fullPage: true });

  await alice.setViewportSize({ width: 390, height: 844 });
  await alice.goto("/");
  await screenReady(alice.getByRole("heading", { name: "You cannot play now" }), "the sanction");
  await expect(alice.getByText("Reason: Insults in the chat")).toBeVisible();
  await alice.screenshot({ path: testInfo.outputPath("suspended.png"), fullPage: true });
  await alice.getByText("Appeal against this").click();
  await alice.getByLabel("Why is this decision wrong?").fill("It was my brother");
  await alice.getByRole("button", { name: "Send the appeal" }).click();
  await expect(alice.getByText("Your appeal was sent.")).toBeFocused();

  // The moderator who issued a sanction cannot decide about the appeal, but can lift the sanction.
  await bob.getByRole("link", { name: "All cases" }).click();
  await bob.getByRole("link", { name: "Open the case: Lapulapu" }).click();
  const sanctions = bob.getByRole("region", { name: "Sanctions" });
  await expect(sanctions.getByText("It was my brother")).toBeVisible();
  await expect(sanctions.getByRole("button", { name: /^(Grant|Reject)/ })).toHaveCount(0);
  await sanctions.getByRole("button", { name: "Lift the sanction: Suspended" }).click();
  await expect(bob.getByText("The sanction is lifted.")).toBeVisible();

  await alice.goto("/account");
  await screenReady(alice.getByText("Your appeal was granted."), "the answer to the appeal");
  await alice.getByRole("link", { name: "Home" }).click();
  await expect(alice.getByRole("heading", { name: "Matches", exact: true })).toBeVisible();
  await first.close();
  await second.close();
});
