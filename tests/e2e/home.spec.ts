import { expect, test } from "./fixtures";

test("the home page loads and its /api reaches the game server", async ({ page, request }) => {
  await page.goto("/");
  await expect(page).toHaveTitle("Imperyalismo");
  await expect(page.getByRole("heading", { name: "Imperyalismo" })).toBeVisible();

  // No API route has this address, so the answer is the game server's own 404. Only the
  // game server sends a request ID: the client's web server answers 502 when it
  // cannot reach it, and with the home page when the path is not forwarded.
  const api = await request.get("/api/");
  expect(api.status()).toBe(404);
  expect(api.headers()["x-request-id"]).toBeTruthy();
});
