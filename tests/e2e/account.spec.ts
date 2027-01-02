import { readFile } from "node:fs/promises";
import type { Request } from "@playwright/test";
import { chooseName, expect, signIn, test, withoutProvider } from "./fixtures";
import { screenReady } from "./ready";

test("alice signs in and out", async ({ page }) => {
  await page.goto("/");
  await screenReady(page.getByRole("link", { name: "Continue with Google" }), "the way to sign in");
  await signIn(page, "alice");
  await expect(page).toHaveURL("/");

  const session = (await page.context().cookies()).find((cookie) => cookie.name === "session");
  expect(session).toMatchObject({ httpOnly: true, sameSite: "Lax" });
  await chooseName(page, "Lapulapu");
  await page.reload();
  await screenReady(page.getByRole("navigation").getByText("Lapulapu"), "the name of the player");

  await page.getByRole("button", { name: "Sign out" }).click();
  // Keycloak asks before it ends its own session.
  await page.getByRole("button", { name: "Logout" }).click();
  await expect(page).toHaveURL("/");
  await screenReady(page.getByRole("link", { name: "Continue with Google" }), "the way to sign in");
});

test("signing out while the page still asks for the matches leaves no failed request", async ({
  page,
}) => {
  await page.goto("/");
  await signIn(page, "alice");
  await chooseName(page, "Lapulapu");

  // The server gets the request for the matches only once the session is over. The answer to signing
  // out waits for that, because it takes the player to another page.
  const held = Promise.withResolvers<void>();
  const signedOut = Promise.withResolvers<void>();
  const asked: Request[] = [];
  await page.route("**/api/matches", async (route) => {
    asked.push(route.request());
    held.resolve();
    await signedOut.promise;
    await route.continue();
  });
  await page.route("**/api/auth/logout", async (route) => {
    const response = await route.fetch();
    signedOut.resolve();
    // A request that the page has cancelled has no response.
    await Promise.all(asked.map((request) => request.response()));
    await route.fulfill({ response });
  });
  await page.reload();
  await held.promise;
  await page.getByRole("button", { name: "Sign out" }).click();
  await page.getByRole("button", { name: "Logout" }).click();
  await screenReady(page.getByRole("link", { name: "Continue with Google" }), "the way to sign in");
});

test("a provider that is not set up leads to the ordinary login page", async ({ page }) => {
  await withoutProvider(page, "google");
  await page.goto("/");
  await page.getByRole("link", { name: "Continue with Google" }).click();
  await screenReady(page.getByLabel("Username or email"), "the login page");
});

// Keep this the only test of carol: it deletes her account.
test("carol takes her data and deletes her account", async ({ page }) => {
  await page.goto("/account");
  await signIn(page, "carol");
  await expect(page).toHaveURL("/account");
  await page.getByRole("link", { name: "Home" }).click();
  await chooseName(page, "Carol of Cebu");
  await page.getByRole("link", { name: "Account" }).click();

  // Nothing is chosen until she does so, and what she saves is still there later.
  const email = page.getByRole("group", { name: "Email me while I am away" });
  await expect(email.getByRole("checkbox", { checked: true })).toHaveCount(0);
  await email.getByLabel("Sieges of your towns").check();
  await page.getByLabel("Send nothing at night").check();
  await page.getByLabel("Time zone").selectOption("Asia/Manila");
  await page.getByRole("button", { name: "Save alerts" }).click();
  await expect(page.getByText("Saved.")).toBeVisible();
  await page.reload();
  await screenReady(email, "the account");
  await expect(email.getByLabel("Sieges of your towns")).toBeChecked();
  await expect(page.getByLabel("Until")).toHaveValue("07:00");

  const downloading = page.waitForEvent("download");
  await page.getByRole("link", { name: "Download my data" }).click();
  const file = await downloading;
  expect(file.suggestedFilename()).toBe("imperyalismo-account.json");
  const data = JSON.parse(await readFile(await file.path(), "utf8"));
  expect(data.account).toMatchObject({ display_name: "Carol of Cebu", email: "carol@example.com" });
  expect(data.alerts).toMatchObject({ email_kinds: ["siege"], time_zone: "Asia/Manila" });

  await page.getByLabel("Type DELETE to confirm").fill("DELETE");
  await page.getByRole("button", { name: "Delete my account" }).click();
  await page.getByRole("link", { name: "Finish signing out" }).click();
  await page.getByRole("button", { name: "Logout" }).click();
  await expect(page).toHaveURL("/");
  await signIn(page, "carol");
  await screenReady(page.getByRole("heading", { name: "Choose your name" }), "the first page");
});

for (const colorScheme of ["light", "dark"] as const) {
  test(`the login screen works by keyboard and shows the focus in ${colorScheme} mode`, async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme });
    await withoutProvider(page, "google");
    await page.goto("/");
    const google = page.getByRole("link", { name: "Continue with Google" });
    await screenReady(google, "the way to sign in");
    await page.keyboard.press("Tab"); // The link that skips to the content.
    await page.keyboard.press("Tab");
    await expect(google).toBeFocused();
    await expect(google).toHaveCSS("outline-style", "solid");
    const background = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
    expect(background).toBe(colorScheme === "dark" ? "rgb(22, 25, 29)" : "rgb(250, 247, 240)");
    await page.keyboard.press("Enter");
    await screenReady(page.getByLabel("Username or email"), "the login page");
  });
}
