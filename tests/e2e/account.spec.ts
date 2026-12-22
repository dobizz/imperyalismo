import { chooseName, expect, signIn, test } from "./fixtures";

test("alice signs in and out", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("link", { name: "Continue with Google" })).toBeVisible();
  await signIn(page, "alice");
  await expect(page).toHaveURL("/");

  const session = (await page.context().cookies()).find((cookie) => cookie.name === "session");
  expect(session).toMatchObject({ httpOnly: true, sameSite: "Lax" });
  await chooseName(page, "Lapulapu");
  await page.reload();
  await expect(page.getByRole("navigation").getByText("Lapulapu")).toBeVisible();

  await page.getByRole("button", { name: "Sign out" }).click();
  // Keycloak asks before it ends its own session.
  await page.getByRole("button", { name: "Logout" }).click();
  await expect(page).toHaveURL("/");
  await expect(page.getByRole("link", { name: "Continue with Google" })).toBeVisible();
});

test("a provider that is not set up leads to the ordinary login page", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Continue with Google" }).click();
  await expect(page.getByLabel("Username or email")).toBeVisible();
});
