import { expect, test } from "./fixtures";
import { another, call, player } from "./players";

// Carol leaves a match that goes on, and Bob takes over the nation from the computer player.

const SECOND = 1000;
const PATIENCE = 30 * SECOND;

test.use({ actionTimeout: PATIENCE });
const patiently = expect.configure({ timeout: PATIENCE });

test("a player leaves a match for good and another one joins it late", async ({
  page: carol,
  browser,
  baseURL: url,
}, testInfo) => {
  test.setTimeout(180 * SECOND);
  const baseURL = url ?? "";
  const other = await another(browser, baseURL);
  const bob = other.page;
  await carol.setViewportSize({ width: 390, height: 844 });
  await player(carol, "carol", "Sulayman");
  await player(bob, "bob", "Humabon");
  const name = `Changing hands ${testInfo.repeatEachIndex}`;
  const { id } = await call(carol, baseURL, "post", "/api/matches", {
    name,
    duration_days: 7,
    max_seats: 2,
    bots: ["easy"],
  });
  await call(carol, baseURL, "put", `/api/matches/${id}/nation`, { nation: "portugal" });
  await call(carol, baseURL, "post", `/api/matches/${id}/start`);
  await carol.goto(`/match/${id}`);
  await patiently(carol.getByRole("button", { name: "Leave match…" })).toBeVisible();

  // Enter in the question keeps the seat.
  await carol.getByRole("button", { name: "Leave match…" }).click();
  await expect(carol.getByRole("button", { name: "Keep playing" })).toBeFocused();
  await carol.screenshot({ path: testInfo.outputPath("question-small.png") });
  await carol.keyboard.press("Enter");
  await expect(carol.getByRole("alertdialog")).toHaveCount(0);
  await carol.getByRole("button", { name: "Leave match…" }).click();
  await carol.getByRole("button", { name: "Yes, leave" }).click();
  await patiently(carol.getByRole("heading", { name: "Matches", exact: true })).toBeVisible();
  await patiently(carol.getByRole("heading", { name: "Open matches" })).toBeVisible();
  await expect(carol.getByText(name)).toHaveCount(0);

  // Bob finds the match in the list, and lands on its map.
  await bob.goto("/");
  const listed = bob.getByRole("listitem").filter({ hasText: name });
  await patiently(listed).toContainText("In progress, you take over a nation of a computer player");
  await bob.screenshot({ path: testInfo.outputPath("list.png") });
  await bob.getByRole("button", { name: `Join ${name}` }).click();
  await patiently(bob).toHaveURL(new RegExp(`/match/${id}$`));
  await patiently(bob.getByText(/^You play /)).toBeVisible();
  await patiently(bob.getByRole("button", { name: "Resign…" })).toBeVisible(); // The view has come.

  // Carol has no way back, not even to the seat that a computer player still has.
  for (const [path, status, error] of [
    ["join", 409, "left_match"],
    ["ticket", 404, "not_found"],
  ] as const) {
    const refused = await carol.request.post(`/api/matches/${id}/${path}`, {
      headers: { Origin: baseURL },
      ...(path === "join" && { data: {} }),
    });
    expect(refused.status()).toBe(status);
    expect(await refused.json()).toEqual({ error });
  }
  expect((await carol.request.get(`/api/matches/${id}`)).status()).toBe(404);
  await other.close();
});
