import type { Page, TestInfo } from "@playwright/test";
import { chooseName, expect, signIn, test } from "./fixtures";
import { screenReady } from "./ready";
import { calmLoadedMap } from "./tour";

// A new player plays the tutorial from the first click to the end, and does only what the guide says: the test reads the
// sentence of the guide, and uses the control that it puts a frame around. It knows no button and no field by itself. The
// match is a real one with the real game data, against the computer player.

const SECOND = 1000;
const PATIENCE = 30 * SECOND;

test.use({ actionTimeout: PATIENCE });
const patiently = expect.configure({ timeout: PATIENCE });

const guide = (page: Page) => page.getByRole("region", { name: /^Tutorial, step/ });
const target = (page: Page) => page.locator("[data-guide-target]");

/** All that the test wants to know of the guide, in one call: each call waits until the map has been drawn. */
interface Shown {
  step: number;
  /** What it says to do, or nothing in a step that only tells something. */
  text: string;
  goOn: boolean;
  target: boolean;
}
const look = (page: Page): Promise<Shown> =>
  guide(page).evaluate((element) => ({
    step: Number(/step (\d+) of/.exec(element.querySelector("h2")?.textContent ?? "")?.[1]),
    text: element.querySelector(".next [role=status]")?.textContent ?? "",
    goOn: [...element.querySelectorAll("button")].some((one) => one.textContent === "Go on"),
    target: document.querySelector("[data-guide-target]") !== null,
  }));

/** Waits until the guide shows something else, and says what. */
async function next(page: Page, changed: (shown: Shown) => boolean): Promise<Shown> {
  let shown: Shown | undefined;
  await expect(async () => {
    shown = await look(page);
    expect(changed(shown), JSON.stringify(shown)).toBe(true);
  }).toPass({ timeout: PATIENCE, intervals: [100] });
  return shown as Shown;
}

/**
 * The guide and what it points at never lie over each other. The guide changes its height with its words, and brings its
 * target back into sight in the next moments (useTarget.ts), so this looks once neither has moved for two of its looks.
 */
async function expectNothingCovered(page: Page) {
  const covered = await page.evaluate(async () => {
    const STILL = 300;
    const PATIENCE = 10_000;
    const look = () => {
      const next = document.querySelector("[data-guide-target]");
      const guide = document.querySelector(".guide");
      if (!next || !guide) {
        return { place: "", wrong: "there is no guide or no target" };
      }
      const box = guide.getBoundingClientRect();
      const { left, right, top, bottom } = next.getBoundingClientRect();
      const over = left < box.right && right > box.left && top < box.bottom && bottom > box.top;
      // What the player sees in the middle of the control must be the control.
      const seen = document.elementFromPoint((left + right) / 2, (top + bottom) / 2);
      const free = seen !== null && (next.contains(seen) || seen.contains(next));
      const wrong = over || !free ? `${next.outerHTML.slice(0, 200)} is covered` : "";
      return { place: [left, top, right, bottom, box.left, box.top].join(), wrong };
    };
    const start = performance.now();
    let since = start;
    let last = look();
    while (performance.now() - since < STILL) {
      await new Promise((resolve) => setTimeout(resolve, 50));
      const now = look();
      if (now.place !== last.place) {
        since = performance.now();
      }
      last = now;
      if (since - start > PATIENCE) {
        return "the guide and its target do not come to rest";
      }
    }
    return last.wrong;
  });
  expect(covered).toBe("");
}

/** Does one thing that the guide says, and waits until it says another, with the way to do that. */
async function follow(page: Page, act: (text: string) => Promise<void>): Promise<Shown> {
  await expectNothingCovered(page);
  const { text } = await look(page);
  await act(text);
  return next(
    page,
    (shown) => shown.text !== text && (shown.step === 9 || shown.target || shown.goOn),
  );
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
  await screenReady(page.getByRole("region", { name: "New here?" }), "the offer of the tutorial");
  await shot("0-offer");
  await page.getByRole("button", { name: "Play the tutorial" }).click();
  await patiently(guide(page)).toBeVisible();
  await calmLoadedMap(page);
  await shot("1-start");
  const goOn = guide(page).getByRole("button", { name: "Go on" });
  await goOn.click();

  let last = 1;
  let now = await next(page, ({ step }) => step > last);
  for (let i = 0; i < 80 && last < 9; i++) {
    if (now.step !== last) {
      last = now.step;
      await shot(`${last}-start`);
      if (last === 4) {
        // A reload in the middle loses nothing.
        await page.reload();
        await patiently(guide(page)).toBeVisible();
        await calmLoadedMap(page);
        now = await look(page);
        expect(now.step).toBe(4);
      }
      continue;
    }
    const { text } = now;
    // The steps that only tell something, and the one that ends with a look at a page.
    if (now.goOn && (text === "" || /Then go on\.$/.test(text))) {
      if (text !== "") {
        await expectNothingCovered(page);
      }
      await shot(`${last}-end`);
      await goOn.click();
      now = await next(page, ({ step }) => step > last);
      continue;
    }
    if (/^(Click|Type)/.test(text)) {
      await shot(`${last}-end`);
    }
    now = await follow(page, act);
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
    await screenReady(page.getByRole("button", { name: "Play the tutorial" }), "the home page");
    await expect(page.getByRole("region", { name: "New here?" })).toHaveCount(0);
  });
}

interface Listed {
  tutorial: boolean;
}
