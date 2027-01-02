import type { Page } from "@playwright/test";
import { nationsByLength, signIn } from "./fixtures";
import { ID, playServer } from "./playServer";
import { PROVINCES, richChat, richReport, richView } from "./richView";

// Every screen, panel and dialog of the client, full of data, for the tests that look at all of them. The game data comes
// from the server, and the test answers for everything that a player makes. Nothing here depends on the language: controls
// are found by where they are.

const NOW = "2026-10-05T10:00:00Z";
const LATER = "2027-02-01T12:00:00Z";
const ACCOUNT = "01890a5d-ac96-774b-bcce-b302099a8001";

/** What players, moderators and sellers have written, in one word each, so that a test can tell it from the game's text. */
export const WRITTEN = {
  ...{ player: "Lapulapu", rival: "Humabon", match: "Testmatch", seller: "Testcashier" },
  ...{ product: "Testproduct", words: "Testwords", price: "USD" },
};

const seat = (seat_no: number, changes = {}) => ({
  ...{ seat_no, player: WRITTEN.rival, you: false, controller: "human", bot_level: null },
  ...{ nation: null, picked: false, eliminated: false, elimination: null, eliminated_tick: null },
  agent: false,
  ...changes,
});
const seats = [
  seat(1, { player: WRITTEN.player, you: true, nation: "ming_china", picked: true, agent: true }),
  seat(2, { nation: "japan", picked: true, agent: true }),
  seat(3, { player: null, controller: "bot", bot_level: "hard", nation: "mali" }),
  seat(4, { player: null, eliminated: true, nation: "austria" }),
];
const match = (id: string, changes = {}) => ({
  ...{ id, name: WRITTEN.match, host: WRITTEN.player, is_host: true, status: "lobby" },
  ...{ duration_days: 14, max_seats: 6, seats_taken: 4, bots: 1, private: true, tutorial: false },
  ...{
    late_join: false,
    suspended: false,
    winner: null,
    ended_by: null,
    invite_code: "ABCD2345",
    seats,
  },
  ...changes,
});
const other = (digit: number) => ID.replace(/.$/, String(digit));
const OPEN = other(1);
const OVER = other(2);
const LOST = other(3);
const TUTORIAL = other(4);
const SUSPENDED = other(5);

const sanction = (changes = {}) => ({
  ...{ id: "s1", kind: "warning", reason: WRITTEN.words, starts_at: NOW, ends_at: null },
  ...{ lifted_at: null, in_force: true, appeal: null },
  ...changes,
});
const price = { minor: 599, currency: "USD", places: 2 };
const right = { key: "nation_pick", item: "", from: NOW, until: LATER, state: "now" };
const sale = (id: string, changes = {}) => ({
  ...{
    id,
    title: WRITTEN.product,
    seller: WRITTEN.seller,
    price,
    recurring: true,
    created_at: NOW,
  },
  ...{ status: "active", paid_until: LATER, revoked: false, duplicate: false, renews: true },
  ...{ can_cancel: true, gives: [right, { ...right, key: "infinite_match", state: "later" }] },
  ...changes,
});
const offer = (key: string, changes = {}) => ({
  ...{ key, title: WRITTEN.product, price, recurring: true, period: { months: 1, days: 0 } },
  gives: [
    { key: "nation_pick", item: "" },
    { key: "mcp_access", item: "" },
  ],
  sellers: [{ key: "cashier", title: WRITTEN.seller }],
  ...{ obstacle: "", covered_until: null },
  ...changes,
});
const ref = { id: OVER, name: WRITTEN.match, status: "finished" };
const place = (seat_no: number, changes = {}) => ({
  ...seat(seat_no),
  ...{ rank: seat_no, economy: 900 - seat_no, diplomacy: 80, military: 7, total: 1000 - seat_no },
  ...changes,
});

const AGENT = "imperyalismo-agent";
const SCOPES = ["read", "economy", "military", "diplomacy", "chat"].map((one) => `game:${one}`);
const agent = (id: string, changes = {}) => ({
  ...{ id, client_id: AGENT, scopes: SCOPES, state: "active", granted_at: NOW, ends_at: LATER },
  ...changes,
});
const asks = (id: string, shown: unknown, confirmed = false) => ({
  ...{ id, client_id: AGENT, shown, created_at: NOW, expires_at: LATER, confirmed },
});
const agentMatch = (id: string, agents: unknown[], changes = {}) => ({
  ...{ id, name: WRITTEN.match, status: "running", tutorial: false, open: true, agents },
  history: ["revoked", "resumed", "paused", "changed", "granted"].map((action, i) => ({
    ...{ action, client_id: AGENT, scopes: SCOPES, ends_at: i > 2 ? LATER : null, at: NOW },
  })),
  requests: [],
  ...changes,
});

const agentCall = (id: string, tool: string, outcome: string, changes = {}) => ({
  ...{ id, client_id: AGENT, tool, outcome, arguments: {}, calls: 1 },
  ...{ first_at: NOW, last_at: NOW, ...changes },
});
const CALLS = {
  calls: [
    agentCall("c1", "order_units", "accepted", {
      arguments: { action: "move", units: ["81064793292668929", "81064793292668930"], column: 81 },
    }),
    agentCall("c2", "send_message", "done", { client_id: `https://${AGENT}/x` }),
    agentCall("c3", "get_nation_overview", "limited_reads", { calls: 1234, last_at: LATER }),
  ],
  next: "c3",
  budgets: ["reads", "actions", "chat"].map((budget, left) => ({
    ...{ budget, left, most: 20, full_in_seconds: left },
  })),
};

const GIVING = [
  { vassalage: { vassal: "TREATY_SIDE_SENDER", tributePercent: 20 } },
  { annexation: { vassal: "TREATY_SIDE_SENDER" } },
];
const DEMANDS = {
  nation: "ming_china",
  parties: [
    {
      nation: "japan",
      provinces: PROVINCES.slice(0, 2).map((province) => ({ province, cost: 5, granted: true })),
      money: "5000000",
      moneyGranted: true,
    },
  ],
};

const ANSWERS: Record<string, unknown> = {
  "/api/auth/session": {
    user: { display_name: WRITTEN.player, email: "", moderator: true },
  },
  "/api/account/alerts": {
    ...{ email: ["war", "siege"], browser: ["war"], quiet: { from: "22:00", until: "07:00" } },
    ...{ time_zone: "UTC", quiet_seconds: 0, sends_email: true },
  },
  "/api/account/sanctions": {
    sanctions: [
      sanction(),
      sanction({ id: "s2", kind: "chat_mute", ends_at: LATER, appeal: "open" }),
      sanction({ id: "s3", kind: "unranked", lifted_at: NOW, in_force: false, appeal: "granted" }),
    ],
  },
  "/api/matches": {
    mine: [
      match(ID, { status: "running" }),
      match(OPEN),
      match(SUSPENDED, { status: "starting", suspended: true }),
      match(TUTORIAL, { status: "running", tutorial: true }),
    ],
    open: [match(LOST, { is_host: false, host: null, duration_days: null, private: false })],
    finished: [match(OVER, { status: "finished", winner: 1, ended_by: "time" })],
  },
  [`/api/matches/${ID}`]: match(ID, { status: "running" }),
  [`/api/matches/${OPEN}`]: match(OPEN),
  [`/api/matches/${SUSPENDED}`]: match(SUSPENDED, { status: "starting", suspended: true }),
  [`/api/matches/${OVER}`]: match(OVER, { status: "finished", winner: 1, ended_by: "time" }),
  [`/api/matches/${LOST}`]: match(LOST, {
    status: "running",
    seats: seats.map((one) =>
      one.you ? { ...one, eliminated: true, elimination: "economic", eliminated_tick: 9000 } : one,
    ),
  }),
  [`/api/matches/${TUTORIAL}`]: match(TUTORIAL, {
    ...{ status: "running", tutorial: true, private: false, seats: seats.slice(0, 2) },
  }),
  [`/api/matches/${OVER}/results`]: {
    ...{ id: OVER, name: WRITTEN.match, duration_days: 7, ended_by: "time", end_tick: 3_024_000 },
    winner: 2,
    ranking: [
      place(2, { nation: "japan", rank: 1 }),
      place(1, { player: WRITTEN.player, you: true, nation: "ming_china", rank: 2 }),
      place(3, {
        ...{ controller: "bot", bot_level: "easy", player: null, nation: "mali" },
        ...{ elimination: "economic", eliminated_tick: 500_000 },
      }),
      place(4, { rank: null, player: null, elimination: "military", eliminated_tick: 700 }),
    ],
    events: [
      { tick: 700, kind: "annexation", seat_no: 4, other_seat: 1, province: null },
      { tick: 800, kind: "claim", seat_no: 1, other_seat: 2, province: PROVINCES[0] },
      { tick: 900, kind: "embargo", seat_no: 2, other_seat: 1, province: null },
      { tick: 600_000, kind: "condemnation", seat_no: 1, other_seat: 3, province: null },
    ],
    days: [432_000, 864_000, 1_296_000].map((tick, day) => ({
      tick,
      totals: [1, 2, 3].map((seat_no) => ({ seat_no, total: 100 * seat_no + 200 * day })),
    })),
  },
  [`/api/agents/matches/${ID}/requests`]: { waiting: 1 },
  ...Object.fromEntries(
    [ID, TUTORIAL, OPEN, OVER].map((id) => [`/api/agents/matches/${id}/calls`, CALLS]),
  ),
  "/api/agents": {
    ...{ address: "https://play.example/mcp", client: AGENT, access: true, max_agents: 2 },
    matches: [
      agentMatch(ID, [
        agent("a1"),
        agent("a2", { client_id: `https://${AGENT}/x`, state: "paused" }),
      ]),
      agentMatch(TUTORIAL, [agent("a5")], {
        requests: [
          ...["propose", "counter", "accept"].map((kind, i) =>
            asks(`q${i}`, { kind, nation: "japan", terms: GIVING }, i === 1),
          ),
          asks("q3", { kind: "conference", conference: DEMANDS }),
        ],
      }),
      agentMatch(OPEN, [agent("a3", { state: "over" })]),
      agentMatch(OVER, [agent("a4")], { status: "finished", open: false }),
    ],
  },
  "/api/billing/store": {
    open: true,
    products: [
      offer("monthly"),
      offer("yearly", {
        period: { months: 12, days: 0 },
        obstacle: "covered",
        covered_until: LATER,
      }),
      offer("once", { recurring: false, period: { months: 0, days: 0 } }),
    ],
    has: [right],
    sales: [
      sale("a"),
      sale("b", { status: "past_due" }),
      sale("c", { status: "canceled", can_cancel: false, renews: false }),
    ],
  },
  "/api/admin/cases": {
    cases: [
      {
        ...{
          account: ACCOUNT,
          name: WRITTEN.rival,
          reports: 2,
          signals: 1,
          weight: 40,
          appeals: 1,
        },
        since: NOW,
      },
    ],
  },
  [`/api/admin/cases/${ACCOUNT}`]: {
    ...{ account: ACCOUNT, name: WRITTEN.rival, status: "suspended", created_at: NOW },
    reports: [
      {
        ...{ id: "r1", reason: "abuse", details: WRITTEN.words, status: "open", created_at: NOW },
        ...{ reporter: WRITTEN.player, own: false, match: ref },
      },
    ],
    signals: ["no_rest", "constant_pace", "hidden_targets"].map((kind, i) => ({
      ...{
        id: `g${i}`,
        kind,
        weight: 40,
        evidence: {},
        created_at: NOW,
        reviewed: false,
        match: ref,
      },
    })),
    sanctions: [
      {
        ...sanction({ kind: "suspension", ends_at: LATER }),
        ...{ issued_by: WRITTEN.player, own: false },
        appeal: {
          id: "p1",
          text: WRITTEN.words,
          status: "open",
          created_at: NOW,
          decided_at: null,
        },
      },
    ],
    history: [{ action: "case.open", actor: WRITTEN.player, details: {}, created_at: NOW }],
  },
};

export interface Screen {
  readonly name: string;
  /** Goes there from the screen before it. */
  readonly open: (page: Page) => Promise<void>;
}

/** Answers for the server, except for the game data, which a player has to be signed in for. */
async function answer(page: Page, changes: Record<string, unknown> = {}) {
  await page.route(
    (url) => {
      const path = url.pathname;
      return (changes[path] ?? ANSWERS[path]) !== undefined;
    },
    async (route) => {
      const path = new URL(route.request().url()).pathname;
      await route.fulfill({ json: changes[path] ?? ANSWERS[path] });
    },
  );
}

const go = (path: string) => async (page: Page) => {
  await page.goto(path);
  await page.locator("main h2, main.shell p").first().waitFor();
};

/** With everything unfolded that a player can unfold. */
async function agentsPage(page: Page) {
  await go("/agents")(page);
  const folded = page.locator("main details:not([open]) > summary");
  await folded.first().waitFor();
  while ((await folded.count()) > 0) {
    await folded.first().click();
  }
}

/** With the whole guide, which comes after an answer of the server. */
async function guidePage(page: Page) {
  await go("/agents/guide")(page);
  await page.locator("main pre").last().waitFor();
}

/** A match that no server can run since the game was updated. One that was starting never asks for a socket. */
async function suspendedMatch(page: Page) {
  await page.goto(`/match/${SUSPENDED}`);
  await page.locator(".match-bar [role=status]").first().waitFor();
}

/** The pages outside a match. */
export const PAGES: readonly Screen[] = [
  { name: "lobby", open: go("/") },
  { name: "new match", open: go("/lobby/new") },
  { name: "match before its start", open: go(`/lobby/${OPEN}`) },
  { name: "suspended match", open: go(`/lobby/${SUSPENDED}`) },
  { name: "entering a suspended match", open: suspendedMatch },
  { name: "account", open: go("/account") },
  { name: "store", open: go("/store?checkout=a") },
  { name: "agents", open: agentsPage },
  { name: "guide for agents", open: guidePage },
  { name: "encyclopedia", open: go("/encyclopedia") },
  { name: "a good", open: go("/encyclopedia/good/silk") },
  { name: "a nation", open: go("/encyclopedia/nation/portugal") },
  { name: "a technology", open: go("/encyclopedia/technology/gunpowder") },
  { name: "an event", open: go("/encyclopedia/event/portuguese_voyages_to_india") },
  { name: "a topic", open: go("/encyclopedia/topic/trade_in_enslaved_people") },
  { name: "results", open: go(`/results/${OVER}`) },
  { name: "a lost match", open: go(`/match/${LOST}`) },
  { name: "a finished match", open: go(`/match/${OVER}`) },
  { name: "cases", open: go("/admin/cases") },
  { name: "a case", open: go(`/admin/cases/${ACCOUNT}`) },
  { name: "no such page", open: go("/nowhere") },
  { name: "turning alerts off", open: go("/alerts/stop#token") },
];

/** The pages of those who are not simply signed in, each with what the server says of the session. */
const VISITORS: readonly (Screen & { session: unknown })[] = [
  { name: "sign in", session: { user: null }, open: go("/?login=failed") },
  { name: "first name", session: { user: { display_name: "", email: "" } }, open: go("/") },
  { name: "barred", session: { user: null, barred: true }, open: go("/") },
];

/** Signs in for the game data, chooses a language, and answers for the rest from then on. */
export async function enter(page: Page, language = "") {
  await page.goto("/");
  await signIn(page, "alice");
  // Not earlier, because the page to sign in on is found by its words.
  await page.evaluate((language) => localStorage.setItem("language", language), language);
  const nations = await nationsByLength(page);
  await answer(page);
  return nations;
}

/** Opens each page outside a match, for a player and for visitors. */
export async function tourPages(page: Page, look: Look, language = "") {
  await enter(page, language);
  for (const { name, open } of PAGES) {
    await open(page);
    await look(name);
  }
  for (const { name, session, open } of VISITORS) {
    await page.route("**/api/auth/session", (route) => route.fulfill({ json: session }));
    await open(page);
    await look(name);
  }
}

/** What the bar of a match opens, by the place of its button. */
export const PANELS = [
  "economy",
  "market",
  "diplomacy",
  "standing orders",
  "knowledge",
  "history",
] as const;

/** Opens the map of a match with everything in it, and waits for the map. */
export async function enterMatch(page: Page, { id = ID, language = "" } = {}) {
  const nations = await enter(page, language);
  const server = await playServer(page, richView, { nation: "ming_china", nations });
  await page.route(`**/api/matches/${ID}`, (route) =>
    route.fulfill({ json: ANSWERS[`/api/matches/${ID}`] }),
  );
  await page.goto(`/match/${id}`);
  await page.locator("canvas").first().waitFor();
  await page
    .locator('[data-guide^="panel "]')
    .nth(PANELS.length - 1)
    .waitFor();
  await page.locator('[data-testid="minimap-view"]').first().waitFor({ timeout: 60_000 });
  server.send(richChat(WRITTEN.words));
  return server;
}

type Look = (name: string) => Promise<void>;

/**
 * Makes the map draw twice a second only. Without a graphics card it takes most of the time of a test: each call to the page
 * waits for the frame that is being drawn, and a click for several. For tests that look at what lies over the map.
 */
export const calmMap = (page: Page) =>
  page.evaluate(() => {
    window.requestAnimationFrame = (draw) => window.setTimeout(() => draw(performance.now()), 500);
  });

/** The same, once the map of a match is there. A page that is loaded again draws as often as before, so call it again. */
export async function calmLoadedMap(page: Page) {
  await page.locator('[data-testid="minimap-view"]').first().waitFor({ timeout: 60_000 });
  await calmMap(page);
}

const press = (page: Page, key: string) => page.keyboard.press(key);

/** Opens each page of each panel, and calls `look` with its name. */
export async function tourPanels(page: Page, look: Look, language = "") {
  await enterMatch(page, { language });
  await calmMap(page);
  await look("match");
  for (const [at, panel] of PANELS.entries()) {
    await page.locator('.match-bar > [data-guide^="panel "]').nth(at).click();
    const tabs = page.locator('.panel [data-guide^="page "]');
    const count = await tabs.count();
    for (let i = 0; i < Math.max(1, count); i++) {
      if (count > 0) {
        await tabs.nth(i).click();
      }
      // A list that chooses what the page is about.
      const list = page.locator(".panel :is([data-guide=province], select)").first();
      if ((await list.count()) > 0 && (await list.locator("option").count()) > 1) {
        await list.selectOption({ index: 1 });
      }
      const folded = page.locator(".panel details:not([open]) > summary");
      while ((await folded.count()) > 0) {
        await folded.first().click();
      }
      await look(`${panel} ${i + 1}`);
    }
    await press(page, "Escape");
  }
  await askForWar(page);
  await look("a war");
}

/** Looks at everything else over the map: the units with their orders, the questions, the encyclopedia and the reports. */
export async function tourMap(page: Page, look: Look, language = "") {
  const server = await enterMatch(page, { language });
  await calmMap(page);
  await page.locator(".match-bar").getByRole("heading", { level: 1 }).click();
  await press(page, "n");
  await page.locator(".units-bar [role=toolbar]").waitFor();
  await look("units");
  await press(page, "t");
  await look("an order");
  await press(page, "Escape");
  await press(page, "b");
  await look("disband");
  await press(page, "Escape");
  await press(page, "Escape");
  await press(page, "i");
  await look("a place");
  const dialogs = page.locator(".match-bar > button[aria-haspopup=dialog]");
  for (let i = 0; i < (await dialogs.count()); i++) {
    await dialogs.nth(i).click();
    await page.getByRole("alertdialog").waitFor();
    await look(`question ${i + 1}`);
    await press(page, "Escape");
  }
  await page.locator('.match-bar a[href="/encyclopedia"]').click();
  await page.locator(".encyclopedia").waitFor();
  await look("encyclopedia over a match");
  await press(page, "Escape");
  for (const from of [1, 13, 25, 37, 49]) {
    server.send(richReport(from));
    await page.locator(".report").waitFor();
    await look(`report from ${from}`);
    await press(page, "Escape");
    await page.locator(".report").waitFor({ state: "detached" });
  }
}

/** Opens the dialog for a declaration of war, with the first nation that is at peace with the player. */
async function askForWar(page: Page) {
  await page
    .locator('.match-bar > [data-guide^="panel "]')
    .nth(PANELS.indexOf("diplomacy"))
    .click();
  await page.locator('.panel [data-guide^="page "]').first().click();
  const nations = page.locator(".panel .entries .link");
  for (let i = 0; i < (await nations.count()); i++) {
    await nations.nth(i).click();
    const war = page.locator(".panel .row .button.danger").first();
    if (await war.isVisible()) {
      await war.click();
      await page.getByRole("alertdialog").waitFor();
      return;
    }
    await page.locator(".panel h3 + .row .button").first().click();
  }
  throw new Error("no nation is at peace");
}

/** Every step of the guide of the tutorial, and the map of the world without a match. */
export async function tourTutorial(page: Page, look: Look, language = "") {
  await enterMatch(page, { id: TUTORIAL, language });
  await calmMap(page);
  const buttons = page.locator(".guide > .row button");
  await buttons.first().waitFor();
  // The last step has two ways out, and the button that hides the guide.
  for (let step = 1; ; step++) {
    await look(`tutorial step ${step}`);
    if ((await buttons.count()) > 2) {
      break;
    }
    await buttons.first().click();
  }
  await page.goto("/match");
  await page.locator(".minimap").waitFor();
  await look("the map of the world");
}

export { ID as MATCH, LOST, OVER, TUTORIAL };
