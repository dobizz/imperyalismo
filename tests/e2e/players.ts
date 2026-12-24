import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import type { Browser, Page } from "@playwright/test";
import { chooseName, collectErrors, expect, signIn } from "./fixtures";

// Several players in one match, each in a browser of their own, on the server with quick game data.

const program = fileURLToPath(new URL("../../server/bin/e2edb", import.meta.url));

/** Signs a player in on a page and lets them pick a nation later. */
export async function player(page: Page, username: "alice" | "bob" | "carol", name: string) {
  await page.goto("/");
  await signIn(page, username);
  await chooseName(page, name);
  const { account } = await (await page.request.get("/api/account/export")).json();
  // The game would sell this. The test writes it into its own database, which the server reads.
  const database = (JSON.parse(process.env.E2E_DATABASE_URLS ?? "") as string[]).at(-1) ?? "";
  execFileSync(program, ["premium", database, account.id]);
}

export async function another(browser: Browser, baseURL: string) {
  const context = await browser.newContext({ baseURL });
  const page = await context.newPage();
  const errors = collectErrors(page);
  return {
    page,
    async close() {
      await context.close();
      expect(errors, "the page reported errors").toEqual([]);
    },
  };
}

export async function call(
  page: Page,
  origin: string,
  method: "post" | "put",
  path: string,
  data = {},
) {
  const response = await page.request[method](path, { data, headers: { Origin: origin } });
  expect(response.ok(), await response.text()).toBe(true);
  return response.json();
}
