import { chooseName, expect, nationsByLength, signIn, test } from "./fixtures";
import { look } from "./look";
import { screenReady } from "./ready";

test("every good, nation, technology, event and topic has a page with an address", async ({
  page,
}, testInfo) => {
  test.skip(testInfo.project.name !== "production", "the same in both builds");
  test.setTimeout(180_000);
  await page.goto("/");
  await signIn(page, "bob");
  await chooseName(page, "Humabon");
  await page.getByRole("navigation").getByRole("link", { name: "Encyclopedia" }).click();
  await expect(page.getByRole("searchbox", { name: "Search" })).toBeVisible();
  const links = page.getByRole("article").getByRole("link");
  const all = await links.evaluateAll((list) =>
    list.map((link) => [link.getAttribute("href") ?? "", link.textContent ?? ""] as const),
  );
  // What the game shows, from the answers that it takes its names from.
  const catalogue = await (await page.request.get("/api/catalogue")).json();
  const nations = await (await page.request.get("/api/nations")).json();
  const { topics } = await (await page.request.get("/api/encyclopedia")).json();
  expect(topics.length).toBeGreaterThan(0);
  const paths = [
    ...catalogue.goods.map(({ key }: { key: string }) => `/encyclopedia/good/${key}`),
    ...[...nations.nations, ...nations.minor].map(({ key }) => `/encyclopedia/nation/${key}`),
    ...catalogue.techs.map(({ key }: { key: string }) => `/encyclopedia/technology/${key}`),
    ...catalogue.events.map(({ key }: { key: string }) => `/encyclopedia/event/${key}`),
    ...topics.map(({ key }: { key: string }) => `/encyclopedia/topic/${key}`),
  ];
  expect(all.map(([path]) => path).sort()).toEqual(paths.sort());
  await look(page, "index", (file) => testInfo.outputPath(file));

  // By the address, as a link from elsewhere would. One of each kind is loaded anew.
  for (const [path, name] of [
    ["/encyclopedia/good/silver", "Silver"],
    ["/encyclopedia/technology/janissary_corps", "Janissary corps"],
    ["/encyclopedia/event/silver_of_potosi", ""],
    ["/encyclopedia/topic/trade_in_enslaved_people", ""],
    [`/encyclopedia/nation/${(await nationsByLength(page))[0].key}`, ""],
  ] as const) {
    await page.goto(path);
    await screenReady(page.getByRole("article"), `the page ${path}`);
    const heading = page.getByRole("heading", { level: 2 });
    await expect(heading).not.toHaveText("There is no such page");
    await expect(page.getByRole("article")).toContainText("ources");
    if (name) {
      await expect(heading).toHaveText(name);
    }
    await look(page, path.split("/").at(-1) ?? "", (file) => testInfo.outputPath(file));
  }

  for (const [path, name] of all) {
    await page.evaluate((to) => {
      window.history.pushState(null, "", to);
      window.dispatchEvent(new PopStateEvent("popstate"));
    }, path);
    await expect(page.getByRole("heading", { level: 2 }), path).toHaveText(name);
    // A page has more than its name: the sources that the content gives, or that it gives none.
    const text = await page.getByRole("article").innerText();
    expect(text, path).toMatch(/sources/i);
    // Addresses of sources may hold an underscore; a key that nobody named shows one elsewhere.
    expect(text.replace(/https?:\S+/g, ""), path).not.toMatch(/undefined|NaN|\[object|_/);
    for (const href of await page
      .getByRole("article")
      .locator("a[target]")
      .evaluateAll((list) => list.map((link) => link.getAttribute("href") ?? ""))) {
      expect(href, path).toMatch(/^https?:\/\/[^\s]+[^.,;]$/);
    }
  }

  await page.getByRole("link", { name: "All pages and search" }).click();
  const search = page.getByRole("searchbox", { name: "Search" });
  await search.fill("potosi");
  await expect(page.getByRole("article").getByRole("link", { name: /Potosí/ })).toBeVisible();
  await look(page, "search", (file) => testInfo.outputPath(file));
  await search.fill("qwertz");
  await expect(page.getByText("Nothing found for “qwertz”.")).toBeVisible();
  await look(page, "nothing", (file) => testInfo.outputPath(file));
});
