import type { Page, TestInfo } from "@playwright/test";
import { chooseName, expect, signIn, test } from "./fixtures";

// A new player plays the tutorial from the first click to the end, and does only what the guide says: the test reads the
// sentence of the guide, and uses the control that it puts a frame around. It knows no button and no field by itself. The
// match is a real one with the real game data, against the computer player.

const SECOND = 1000;
const PATIENCE = 30 * SECOND;

test.use({ actionTimeout: PATIENCE });
const patiently = expect.configure({ timeout: PATIENCE });

const guide = (page: Page) => page.getByRole("region", { name: /^Tutorial, step/ });
const target = (page: Page) => page.locator("[data-guide-target]");
/** What the guide says to do, or nothing in a step that only tells something. */
const saying = async (page: Page) =>
  (await guide(page).locator(".next").getByRole("status").allInnerTexts())[0] ?? "";
const step = async (page: Page) =>
  Number(/step (\d+) of/.exec(await guide(page).getByRole("heading").innerText())?.[1]);

/** The guide and what it points at never lie over each other. */
async function expectNothingCovered(page: Page) {
  const covered = await page.evaluate(() => {
    const next = document.querySelector("[data-guide-target]");
    const box = document.querySelector(".guide")?.getBoundingClientRect();
    if (!next || !box) {
      return "there is no guide or no target";
    }
    const { left, right, top, bottom } = next.getBoundingClientRect();
    const over = left < box.right && right > box.left && top < box.bottom && bottom > box.top;
    // What the player sees in the middle of the control must be the control.
    const seen = document.elementFromPoint((left + right) / 2, (top + bottom) / 2);
    const free = seen !== null && (next.contains(seen) || seen.contains(next));
    return over || !free ? `${next.outerHTML.slice(0, 200)} is covered` : "";
  });
  expect(covered).toBe("");
}

/** Does one thing that the guide says, and waits until it says another. */
async function follow(page: Page, act: (text: string) => Promise<void>) {
  const text = await saying(page);
  await expectNothingCovered(page);
  await act(text);
  await expect(async () => {
    expect(await saying(page)).not.toBe(text);
  }).toPass({ timeout: PATIENCE, intervals: [100] });
  if ((await step(page)) < 9) {
    await expect(
      target(page)
        .or(page.getByRole("button", { name: "Go on" }))
        .first(),
    ).toBeVisible();
  }
}

/** With the mouse, straight on the control in the frame. */
const byMouse = (page: Page) => async (text: string) => {
  const control = target(page);
  const tag = await control.evaluate((one) =>
    one instanceof HTMLInputElement && one.type !== "radio" ? "TEXT" : one.tagName,
  );
  if (tag === "SELECT") {
    await control.selectOption(await named(page, text));
  } else if (tag === "TEXT") {
    await control.fill(/Type (\d+)/.exec(text)?.[1] ?? "");
  } else {
    await control.click();
  }
};

/** With the keyboard alone: the guide has a button that puts the focus on the control. */
const byKeyboard = (page: Page) => async (text: string) => {
  if (!(await target(page).evaluate((one) => one === document.activeElement))) {
    await guide(page).getByRole("button", { name: "Take me there" }).focus();
    await page.keyboard.press("Enter");
  }
  if (/^(Open|Go to the page)/.test(text)) {
    return; // The button has opened it.
  }
  await expect(target(page)).toBeFocused();
  const tag = await target(page).evaluate((one) =>
    one instanceof HTMLInputElement ? one.type : one.tagName,
  );
  if (tag === "SELECT") {
    // Typing the beginning of a name chooses it, and the exact way differs between systems.
    await target(page).selectOption(await named(page, text));
  } else if (tag === "text") {
    await page.keyboard.type(/Type (\d+)/.exec(text)?.[1] ?? "");
  } else {
    await page.keyboard.press(tag === "radio" ? "Space" : "Enter");
  }
};

/** The choice whose name the guide says. */
async function named(page: Page, text: string): Promise<{ label: string }> {
  const labels = await target(page).locator("option").allTextContents();
  // “Choose” is also how the empty choice begins, but all of its text is not in the sentence.
  const label = labels.filter((one) => text.includes(one.replace(/ \(.*\)$/, "")));
  expect(label, `one of ${labels.join(", ")} for: ${text}`).toHaveLength(1);
  return { label: label[0] ?? "" };
}

async function play(page: Page, info: TestInfo, act: (text: string) => Promise<void>) {
  const shot = (name: string) => page.screenshot({ path: info.outputPath(`${name}.png`) });
  await expect(page.getByRole("region", { name: "New here?" })).toBeVisible();
  await shot("0-offer");
  await page.getByRole("button", { name: "Play the tutorial" }).click();
  await patiently(guide(page)).toBeVisible();
  await expect(page.getByText("Loading the map…")).toHaveCount(0);
  await shot("1-start");
  await guide(page).getByRole("button", { name: "Go on" }).click();

  let last = 1;
  for (let i = 0; i < 80 && last < 9; i++) {
    const now = await step(page);
    if (now !== last) {
      last = now;
      await shot(`${now}-start`);
      if (now === 4) {
        // A reload in the middle loses nothing.
        await page.reload();
        await patiently(guide(page)).toBeVisible();
        expect(await step(page)).toBe(4);
      }
      continue;
    }
    // The steps that only tell something, and the one that ends with a look at a page.
    const told = guide(page).getByRole("button", { name: "Go on" });
    if ((await told.count()) > 0) {
      const moves = (await saying(page)) !== "";
      if (!moves || /Then go on\.$/.test(await saying(page))) {
        if (moves) {
          await expectNothingCovered(page);
        }
        await shot(`${now}-end`);
        await told.click();
        await expect.poll(() => step(page)).toBeGreaterThan(now);
        continue;
      }
    }
    if (/^(Click|Type)/.test(await saying(page))) {
      await shot(`${now}-end`);
    }
    await follow(page, act);
  }
  expect(last).toBe(9);
  await expect(guide(page).getByRole("heading")).toContainText("You are ready");
}

for (const { name, user, player, width, height, act } of [
  { name: "the mouse", user: "bob", player: "Humabon", width: 1280, height: 800, act: byMouse },
  {
    name: "the keyboard",
    user: "carol",
    player: "Sulayman",
    width: 390,
    height: 844,
    act: byKeyboard,
  },
] as const) {
  test(`a new player finishes the tutorial with ${name}, doing only what the guide says`, async ({
    page,
  }, testInfo) => {
    test.setTimeout(240 * SECOND);
    await page.setViewportSize({ width, height });
    await page.goto("/");
    await signIn(page, user);
    await chooseName(page, player);
    const count = async () => {
      const { finished, mine } = await (await page.request.get("/api/matches")).json();
      const ids = (list: { id: string }[]) => list.map(({ id }) => id).sort();
      return { finished: ids(finished), tutorials: mine.filter((m: Listed) => m.tutorial).length };
    };
    const before = await count();
    expect(before.tutorials).toBe(0);

    await play(page, testInfo, act(page));
    const id = new URL(page.url()).pathname.split("/").at(-1);
    expect((await count()).tutorials).toBe(1);

    // The end leads on to a real match. The tutorial is gone, and counts for nothing.
    await guide(page).getByRole("button", { name: "End it and create a match" }).click();
    await patiently(page).toHaveURL(/\/lobby\/new$/);
    expect(await count()).toEqual({ finished: before.finished, tutorials: 0 });
    const results = await page.request.get(`/api/matches/${id}/results`);
    expect(results.ok()).toBe(false);
    await page.goto("/");
    await expect(page.getByRole("button", { name: "Play the tutorial" })).toBeVisible();
    await expect(page.getByRole("region", { name: "New here?" })).toHaveCount(0);
  });
}

interface Listed {
  tutorial: boolean;
}
