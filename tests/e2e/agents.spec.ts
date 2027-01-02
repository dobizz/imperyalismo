import type { Page } from "@playwright/test";
import { chooseName, expect, signIn, test } from "./fixtures";
import { another, call, giveAgentAccess } from "./players";
import { screenReady } from "./ready";

// A player lets an agent play, pauses it and takes it back. The others see that one may play, and nothing else.

const LABEL = "May use an AI agent";
const AGENT = "imperyalismo-agent";

async function enter(page: Page, username: "alice" | "bob", name: string) {
  await page.goto("/");
  await signIn(page, username);
  await chooseName(page, name);
}

test("alice lets an agent play, and bob sees only that she may", async ({
  page: alice,
  browser,
  baseURL: url,
}, testInfo) => {
  test.setTimeout(120_000);
  const baseURL = url ?? "";
  const other = await another(browser, baseURL);
  const bob = other.page;
  await enter(alice, "alice", "Lapulapu");
  await enter(bob, "bob", "Humabon");
  const settings = { name: "With agents", duration_days: 7, max_seats: 3, bots: ["easy"] };
  const { id } = await call(alice, baseURL, "post", "/api/matches", settings);
  await call(bob, baseURL, "post", `/api/matches/${id}/join`);

  // Without having paid she can only read about it. Nobody told her to.
  await alice.goto(`/lobby/${id}`);
  await alice.getByRole("link", { name: "AI agents in your matches" }).click();
  await expect(alice.getByRole("heading", { name: "AI agents" })).toBeFocused();
  await expect(alice.getByText("Your account does not have agent access")).toBeVisible();
  await expect(alice.getByRole("link", { name: "Go to the store" })).toBeVisible();
  await expect(alice.getByText("Allow an agent")).toHaveCount(0);

  // The guide has the address and the client ID of this server, and its links lead to its parts and back.
  await alice.getByRole("link", { name: "Let an AI agent play for you" }).click();
  await expect(alice).toHaveURL(/\/agents\/guide$/);
  await expect(alice.getByRole("heading", { name: "Let an AI agent play for you" })).toBeFocused();
  const connect = alice.getByRole("region", { name: "Connect your agent" });
  await expect(connect.getByRole("row", { name: /The address for agents/ })).toContainText("/mcp");
  await expect(connect.getByRole("row", { name: /client ID/ })).toContainText(AGENT);
  await alice.getByRole("listitem").getByRole("link", { name: "Limits" }).first().click();
  await expect(alice.getByRole("heading", { name: "Limits" })).toBeFocused();
  await expect(alice.getByRole("heading", { name: "Limits" })).toBeInViewport();
  for (const [kind, width] of [
    ["phone", 320],
    ["desktop", 1280],
  ] as const) {
    await alice.setViewportSize({ width, height: 800 });
    await alice.screenshot({ path: testInfo.outputPath(`guide-${kind}.png`), fullPage: true });
  }
  await alice.getByRole("link", { name: "AI agents" }).first().click();

  await giveAgentAccess(alice);
  await alice.reload();
  await screenReady(alice.getByLabel("Address for agents"), "the page for agents");
  await expect(alice.getByLabel("Address for agents")).toHaveValue(/^http.*\/mcp$/);
  await expect(alice.getByLabel("Client ID")).toHaveValue(AGENT);
  const match = alice.getByRole("article", { name: "With agents" });
  await match.getByText("Allow an agent").click();
  await match.getByLabel("Run your economy").check();
  await match.getByLabel("For how long?").selectOption("7 days");
  await bob.goto(`/lobby/${id}`);
  const seat = bob.getByRole("listitem").filter({ hasText: "Lapulapu" });
  await screenReady(seat, "the match");
  await expect(bob.getByText(LABEL)).toHaveCount(0);

  await match.getByRole("button", { name: "Allow this agent" }).click();
  await expect(match.getByText("It may play now.")).toBeVisible();
  await expect(seat.getByText(LABEL)).toBeVisible();
  await expect(bob.getByText(LABEL)).toHaveCount(1);
  await bob.screenshot({ path: testInfo.outputPath("label.png"), fullPage: true });

  await match.getByRole("button", { name: `Pause ${AGENT}` }).click();
  await expect(match.getByText("It is paused.")).toBeVisible();
  // Bob does not learn of the pause, on a page that has just asked.
  await bob.reload();
  await screenReady(seat, "the match");
  await expect(seat.getByText(LABEL)).toBeVisible();
  await match.getByRole("button", { name: `Resume ${AGENT}` }).click();
  await expect(match.getByText("It may play now.")).toBeVisible();

  await alice.reload();
  await match.getByText("What you allowed, and when").click();
  await expect(match.getByText(`You paused ${AGENT}.`)).toBeVisible();
  // The log comes from the real server. No agent has called here: `make agents` has that.
  await match.getByText("What your agents did").click();
  await expect(match.getByText("There is nothing here yet.")).toBeVisible();
  for (const [kind, width] of [
    ["phone", 320],
    ["desktop", 1280],
  ] as const) {
    await alice.setViewportSize({ width, height: 800 });
    await alice.screenshot({ path: testInfo.outputPath(`agents-${kind}.png`), fullPage: true });
  }

  await match.getByRole("button", { name: `Revoke ${AGENT}` }).click();
  await expect(match.getByText("No agent may play in this match.")).toBeVisible();
  await expect(bob.getByText(LABEL)).toHaveCount(0);
  await other.close();
});
