import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { ApiError, request } from "../../net/api";
import { moment } from "../admin/moderation";
import { sentCatalogue } from "../economy/testEconomy";
import { said } from "../encyclopedia/testSaid";
import { AgentsScreen } from "./AgentsScreen";
import {
  type Agent,
  type AgentCall,
  type AgentCalls,
  type AgentEvent,
  type AgentMatch,
  type AgentRequest,
  type Agents,
  SCOPES,
} from "./agents";
import { becameOf } from "./calls";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

const NOW = "2026-10-05T10:00:00Z";
const SOON = "2026-10-06T09:00:00Z";
const LATER = "2026-10-12T10:00:00Z";
const CLIENT = "imperyalismo-agent";
const OTHER = "zebra-1";

const agent = (changes: Partial<Agent> = {}): Agent => ({
  id: "g1",
  client_id: CLIENT,
  scopes: ["game:read", "game:chat"],
  state: "active",
  granted_at: NOW,
  ends_at: null,
  ...changes,
});
const event = (changes: Partial<AgentEvent> = {}): AgentEvent => ({
  action: "granted",
  client_id: CLIENT,
  scopes: ["game:read"],
  ends_at: null,
  at: NOW,
  ...changes,
});
const match = (changes: Partial<AgentMatch> = {}): AgentMatch => ({
  id: "m1",
  name: "Friday game",
  status: "running",
  tutorial: false,
  open: true,
  agents: [],
  history: [],
  requests: [],
  ...changes,
});
const asks = (changes: Partial<AgentRequest> = {}): AgentRequest => ({
  id: "q1",
  client_id: CLIENT,
  shown: { kind: "accept", nation: "japan", terms: [ALLEGIANCE] },
  created_at: NOW,
  expires_at: SOON,
  confirmed: false,
  ...changes,
});
const ALLEGIANCE = { vassalage: { vassal: "TREATY_SIDE_SENDER", tributePercent: 20 } };
const agents = (changes: Partial<Agents> = {}): Agents => ({
  address: "https://play.example/mcp",
  client: CLIENT,
  access: true,
  max_agents: 2,
  matches: [match()],
  ...changes,
});

const call = (id: string, changes: Partial<AgentCall> = {}): AgentCall => ({
  ...{ id, client_id: CLIENT, tool: "declare_war", outcome: "accepted", arguments: {}, calls: 1 },
  ...{ first_at: NOW, last_at: NOW, ...changes },
});

let log: (query: URLSearchParams) => AgentCalls | Error;
let shown: Agents | Error;
let changed: Agents | Error;

beforeEach(() => {
  vi.useFakeTimers({ now: new Date(NOW) });
  vi.mocked(request).mockImplementation(async (method, path) => {
    if (path === "/api/nations") {
      return { nations: [{ key: "japan", name: "Japan" }] };
    }
    if (path === "/api/catalogue") {
      return sentCatalogue;
    }
    if (path.includes("/calls?")) {
      const page = log(new URL(path, "http://x").searchParams);
      if (page instanceof Error) {
        throw page;
      }
      return page;
    }
    const answer = method === "GET" ? shown : changed;
    if (answer instanceof Error) {
      throw answer;
    }
    return answer;
  });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
  vi.useRealTimers();
});

const settle = () => act(() => vi.advanceTimersByTimeAsync(0));
async function open(data: Agents | Error) {
  shown = data;
  render(<AgentsScreen />);
  await settle();
}
const press = async (name: string, within_: HTMLElement = document.body) => {
  fireEvent.click(within(within_).getByRole("button", { name }));
  await settle();
};
const button = (name: string) => screen.queryByRole("button", { name });
const card = (name = "Friday game") => screen.getByRole("article", { name });
const summary = (text: string) => {
  const found = [...document.querySelectorAll("summary")].find((one) => one.textContent === text);
  return found?.parentElement as HTMLDetailsElement | undefined;
};
const sent = () => vi.mocked(request).mock.calls.filter(([method]) => method !== "GET");
const alerts = () =>
  screen
    .queryAllByRole("alert")
    .map((one) => one.textContent)
    .join("");

test("says how to connect and what others see, and offers to allow an agent", async () => {
  shown = agents();
  render(<AgentsScreen />);
  expect(screen.getByRole("status").textContent).toMatch("Loading");
  await settle();
  expect(document.activeElement?.textContent).toBe("AI agents");
  const address = screen.getByRole<HTMLInputElement>("textbox", { name: "Address for agents" });
  expect(address.value).toBe("https://play.example/mcp");
  fireEvent.focus(address);
  expect(address.selectionEnd).toBe(address.value.length);
  const client = screen.getByRole<HTMLInputElement>("textbox", { name: "Client ID" });
  expect([client.value, client.readOnly]).toEqual([CLIENT, true]);
  expect(document.body.textContent).toMatch("There is no client secret.");
  expect(document.body.textContent).toMatch("They never see whether an agent is connected");
  expect(card().textContent).toMatch("No agent may play in this match.");
  expect(summary("Allow an agent")?.open).toBe(false);
  expect(screen.queryByRole("link", { name: /store/ })).toBeNull();
});

test("allows an agent what the player has chosen", async () => {
  await open(agents());
  const form = summary("Allow an agent") as HTMLElement;
  const read = within(form).getByRole<HTMLInputElement>("checkbox", { name: /always part/ });
  expect([read.checked, read.disabled]).toEqual([true, true]);
  // Nothing else is allowed unless the player says so.
  expect(
    within(form)
      .getAllByRole<HTMLInputElement>("checkbox")
      .map((one) => one.checked),
  ).toEqual(SCOPES.map(({ scope }) => scope === "game:read"));
  fireEvent.click(within(form).getByRole("checkbox", { name: /Run your economy/ }));
  fireEvent.change(within(form).getByRole("combobox"), { target: { value: "7" } });
  changed = agents({ matches: [match({ agents: [agent()], history: [event()] })] });
  await press("Allow this agent", form);
  expect(sent()).toEqual([
    [
      "PUT",
      "/api/agents/matches/m1",
      { client_id: CLIENT, scopes: ["game:read", "game:economy"], days: 7 },
    ],
  ]);
  expect(card().textContent).toMatch(`${CLIENT} It may play now.`);
  expect(screen.getByRole("status").textContent).toMatch("next request");

  // The second one needs a name of its own.
  const another = summary("Allow another agent") as HTMLElement;
  const name = within(another).getByRole<HTMLInputElement>("textbox");
  expect(name.value).toBe("");
  fireEvent.change(name, { target: { value: " https://agent.example " } });
  await press("Allow this agent", another);
  expect(sent()[1]?.[2]).toEqual({
    client_id: "https://agent.example",
    scopes: ["game:read"],
    days: null,
  });
});

test("pauses, resumes, changes and revokes", async () => {
  await open(agents({ matches: [match({ agents: [agent()] })] }));
  expect(card().textContent).toMatch("Read your chat and write in your name");
  expect(card().textContent).toMatch("This lasts until the match is over for you.");
  expect(button(`Resume ${CLIENT}`)).toBeNull();
  changed = agents({ matches: [match({ agents: [agent({ state: "paused", ends_at: SOON })] })] });
  await press(`Pause ${CLIENT}`);
  expect(card().textContent).toMatch("It is paused.");
  expect(card().textContent).toMatch(`This lasts until ${moment(SOON)}.`);
  expect(button(`Pause ${CLIENT}`)).toBeNull();

  const form = summary(`Change what ${CLIENT} may do`) as HTMLElement;
  expect(within(form).queryByRole("textbox")).toBeNull();
  expect(within(form).getByRole<HTMLSelectElement>("combobox").value).toBe("1");
  await press("Save the change", form);

  changed = agents({ matches: [match({ agents: [agent({ ends_at: LATER })] })] });
  await press(`Resume ${CLIENT}`);
  expect(screen.getAllByRole<HTMLSelectElement>("combobox")[0]?.value).toBe("7");
  changed = agents();
  await press(`Revoke ${CLIENT}`);
  expect(card().textContent).toMatch("No agent may play in this match.");
  expect(sent()).toEqual([
    ["POST", "/api/agents/g1/pause", undefined],
    [
      "PUT",
      "/api/agents/matches/m1",
      { client_id: CLIENT, scopes: ["game:read", "game:chat"], days: 1 },
    ],
    ["POST", "/api/agents/g1/resume", undefined],
    ["DELETE", "/api/agents/g1", undefined],
  ]);
});

test("offers no third agent, and says when the time of one is over", async () => {
  const second = agent({
    id: "g2",
    client_id: "other",
    state: "over",
    ends_at: SOON,
    scopes: ["new"],
  });
  await open(agents({ matches: [match({ agents: [agent(), second] })] }));
  expect(card().textContent).toMatch("Up to 2 agents can play for you in one match.");
  expect(summary("Allow another agent")).toBeUndefined();
  expect(card().textContent).toMatch("Its time is over.");
  expect(card().textContent).toMatch(`This lasted until ${moment(SOON)}.`);
  expect(card().textContent).toMatch("Something that this page does not know");
  expect(button("Pause other")).toBeNull();
  expect(button("Resume other")).toBeNull();
  expect(button("Revoke other")).toBeTruthy();
});

test.each([
  ["without agent access", { access: false }, "does not have agent access", true],
  ["while it is switched off", { address: null }, "is switched off", false],
])("%s an agent can only be stopped", async (_, changes, text, store) => {
  const both = [agent(), agent({ id: "g2", client_id: "other", state: "paused" })];
  await open(agents({ ...changes, matches: [match({ agents: both })] }));
  expect(document.body.textContent).toMatch(text);
  const link = screen.queryByRole("link", { name: "Go to the store" });
  expect(link?.getAttribute("href")).toBe(store ? "/store" : undefined);
  expect(screen.queryByRole("region", { name: "How to connect an agent" })).toBeNull();
  // What agents are for can be read before paying.
  const guide = screen.getByRole("link", { name: "Let an AI agent play for you" });
  expect(guide.getAttribute("href")).toBe("/agents/guide");
  expect(button(`Pause ${CLIENT}`)).toBeTruthy();
  expect(button("Revoke other")).toBeTruthy();
  expect(button("Resume other")).toBeNull();
  expect(document.querySelector("form")).toBeNull();
});

test("shows what was allowed in a match that is over", async () => {
  const history = (["revoked", "resumed", "paused", "changed", "granted"] as const).map((action) =>
    event({ action, ends_at: action === "changed" ? LATER : null }),
  );
  await open(agents({ matches: [match({ open: false, agents: [agent()], history })] }));
  expect(card().textContent).toMatch("You no longer play in this match");
  expect(card().textContent).toMatch("It can do nothing any more.");
  expect(button(`Pause ${CLIENT}`)).toBeNull();
  const list = summary("What you allowed, and when");
  const at = moment(NOW);
  for (const text of [
    `${at}: You revoked ${CLIENT}, or left the match.`,
    `${at}: You resumed ${CLIENT}.`,
    `${at}: You paused ${CLIENT}.`,
    `${at}: You changed what ${CLIENT} may do. This lasts until ${moment(LATER)}.`,
    `${at}: You allowed ${CLIENT}. This lasts until the match is over for you.`,
  ]) {
    expect(list?.textContent).toContain(text);
  }
});

test("explains why something did not work", async () => {
  await open(agents());
  for (const [code, text] of [
    ["agents_off", "switched off"],
    ["invalid_client", "no name of an agent"],
    ["invalid_scopes", "at least see"],
    ["not_found", "no longer possible"],
    ["too_many_agents", "Revoke one first"],
    ["too_many_changes", "too often today"],
    ["not_signed_in", "no longer signed in"],
    ["internal", "did not work"],
  ] as const) {
    changed = new ApiError(code);
    await press("Allow this agent");
    expect(alerts()).toMatch(text);
    expect(within(card()).queryByRole("link")).toBeNull();
  }
  changed = new ApiError("agent_access_required");
  await press("Allow this agent");
  expect(alerts()).toMatch("does not have agent access");
  expect(within(card()).getByRole("link").getAttribute("href")).toBe("/store");
});

test("says that there is no match, and when the server does not answer", async () => {
  await open(agents({ matches: [] }));
  expect(document.body.textContent).toMatch("You are in no match.");
  cleanup();
  await open(new TypeError("offline"));
  expect(alerts()).toMatch("cannot be reached");
  cleanup();
  await open(new ApiError("not_signed_in"));
  expect(alerts()).toMatch("no longer signed in");
});

test("asks before an agent gives anything away, and says what came of it", async () => {
  await open(agents({ access: false, matches: [match({ requests: [asks()] })] }));
  expect(card().textContent).toMatch(`${CLIENT} wants to accept this treaty that`);
  expect(within(card()).getByText(said("Japan"))).toBeTruthy();
  expect(card().textContent).toMatch("your allegiance: you become their vassal");
  expect(card().textContent).toMatch("Nothing happens unless you confirm it");
  expect(card().textContent).toMatch(`You can answer until ${moment(SOON)}`);
  changed = agents({ matches: [match({ requests: [asks({ id: "q2" })] })], result: "accepted" });
  await press("Confirm");
  expect(sent()).toEqual([["POST", "/api/agents/requests/q1/confirm", undefined]]);
  expect(screen.getByRole("status").textContent).toMatch("carried it out");
  changed = agents();
  await press("Decline");
  expect(sent()[1]).toEqual(["POST", "/api/agents/requests/q2/decline", undefined]);
  expect(screen.getByRole("status").textContent).toMatch("Nothing has happened");
  expect(button("Confirm")).toBeNull();
});

test.each([
  ["invalid_target", "not possible any more"],
  ["rate_limited", "confirm it again in a few seconds"],
])("says that a confirmed order was not carried out: %s", async (result, words) => {
  await open(agents({ matches: [match({ requests: [asks()] })] }));
  changed = agents({ result });
  await press("Confirm");
  expect(screen.getByRole("status").textContent).toMatch(words);
});

test.each([
  ["request_answered", "answered before"],
  ["match_not_running", "not running at the moment"],
])("says why an answer does not count: %s", async (code, words) => {
  await open(agents({ matches: [match({ requests: [asks()] })] }));
  changed = new ApiError(code);
  await press("Confirm");
  expect(alerts()).toMatch(words);
});

test("what is confirmed without a result can only be confirmed again", async () => {
  const shown = { kind: "propose", nation: "japan", terms: [ALLEGIANCE] } as const;
  await open(
    agents({
      matches: [
        match({ requests: [asks({ confirmed: true, shown: { ...shown, terms: [ALLEGIANCE] } })] }),
      ],
    }),
  );
  expect(card().textContent).toMatch("wants to propose this treaty to");
  expect(card().textContent).toMatch("It cannot happen twice");
  expect(button("Confirm")).toBeTruthy();
  expect(button("Decline")).toBeNull();
});

test("shows what peace would cost", async () => {
  const party = {
    nation: "japan",
    provinces: [
      { province: "beijing", granted: true },
      { province: "nanjing", granted: false },
    ],
    money: "5000000",
    moneyGranted: true,
  };
  const talks = (parties: (typeof party)[], id: string) =>
    asks({
      id,
      // A newer server may say more.
      shown: { kind: "conference", conference: { nation: "ming_china", parties, mood: "bad" } },
    });
  await open(agents({ matches: [match({ requests: [talks([party], "q1"), talks([], "q2")] })] }));
  expect(card().textContent).toMatch("everything that is demanded at the peace conference");
  expect(card().textContent).toMatch(/You lose beijing to .*Japan/i);
  expect(card().textContent).not.toMatch(/nanjing/i);
  expect(card().textContent).toMatch("You pay ");
  expect(card().textContent).toMatch("You lose nothing and have peace.");
});

const openLog = async () => {
  const details = summary("What your agents did") as HTMLDetailsElement;
  details.open = true;
  fireEvent(details, new Event("toggle"));
  await settle();
  return details;
};
const asked = () =>
  vi
    .mocked(request)
    .mock.calls.flatMap(([, path]) =>
      path.includes("/calls?") ? [path.slice(path.indexOf("?"))] : [],
    );
const choose = async (within_: HTMLElement, name: string, value: string) => {
  fireEvent.change(within(within_).getByRole("combobox", { name }), { target: { value } });
  await settle();
};

test("shows what the agents did, page by page, and what they may still do", async () => {
  const history = [event(), event({ client_id: OTHER }), event({ action: "paused" })];
  await open(agents({ matches: [match({ agents: [agent()], history })] }));
  expect(asked()).toEqual([]);
  log = (query) =>
    query.get("before")
      ? { calls: [call("c3", { client_id: OTHER })], next: null, budgets: null }
      : {
          calls: [
            call("c1", { arguments: { nation: "japan" } }),
            call("c2", {
              ...{ tool: "list_units", outcome: "limited_reads", calls: 1200, last_at: SOON },
            }),
          ],
          next: "c2",
          budgets: [
            { budget: "reads", left: 3, most: 20, full_in_seconds: 17 },
            { budget: "actions", left: 5, most: 5, full_in_seconds: 0 },
            { budget: "chat", left: 1, most: 1, full_in_seconds: 1 },
          ],
        };
  const list = await openLog();
  const entry = (n: number) => within(list).getAllByRole("listitem").at(n)?.textContent;
  expect(entry(0)).toBe("3 of 20 questions. All are back in 17 seconds.");
  expect(entry(1)).toBe("5 of 5 orders. ");
  expect(entry(2)).toBe("1 of 1 message. All are back in 1 second.");
  expect(entry(3)).toBe(
    `${moment(NOW)}: ${CLIENT} used declare_war. The match accepted it.It asked for: {"nation":"japan"}`,
  );
  expect(entry(4)).toBe(
    `${moment(NOW)} to ${moment(SOON)}: ${CLIENT} used list_units 1,200 times. Refused: it asked too many questions at once. It was told when to try again.`,
  );
  await press("Show older ones", list);
  expect(asked()).toEqual(["?agent=&only=&before=", "?agent=&only=&before=c2"]);
  expect(entry(-1)).toContain(`${OTHER} used declare_war.`);
  expect(entry(0)).toContain("japan");
  expect(list.textContent).toMatch("not running at the moment, so there are no limits");
  expect(button("Show older ones")).toBeNull();

  log = () => ({ calls: [], next: null, budgets: [] });
  await choose(list, "What to show", "refused");
  await choose(list, "Of which agent?", OTHER);
  expect(list.textContent).toMatch("There is nothing here yet.");
  await press("Load it again", list);
  expect(asked().slice(2)).toEqual([
    "?agent=&only=refused&before=",
    `?agent=${OTHER}&only=refused&before=`,
    `?agent=${OTHER}&only=refused&before=`,
  ]);
});

test("says why the log does not come, and tries again", async () => {
  await open(agents({ matches: [match({ open: false, history: [event()] })] }));
  log = () => new ApiError("rate_limited", 1);
  const list = await openLog();
  expect(alerts()).toMatch("too often");
  expect(within(list).queryByRole("combobox", { name: "Of which agent?" })).toBeNull();
  log = () => new ApiError("internal");
  await press("Try again", list);
  expect(alerts()).toMatch("could not be loaded");
  log = () => ({ calls: [call("c1")], next: "c1", budgets: null });
  await press("Try again", list);
  expect(alerts()).toBe("");
  expect(list.textContent).toMatch("used declare_war");
  // What is there stays if an older page does not come.
  log = () => new TypeError("offline");
  await press("Show older ones", list);
  expect(alerts()).not.toBe("");
  expect(list.textContent).toMatch("used declare_war");
});

test("there is no log where no agent ever was", async () => {
  await open(agents());
  expect(summary("What your agents did")).toBeUndefined();
});

test("has words for every outcome of the server, and for a newer one", () => {
  const known = [
    ..."answered accepted done awaits_player declined_by_player expired".split(" "),
    ..."malformed invalid_target not_able invalid_text invalid_nation forbidden".split(" "),
    ..."limited_reads limited_actions limited_chat limited_dry_runs limited_requests".split(" "),
    ..."wrong_arguments missing_scope cannot_be_tried no_grant not_running".split(" "),
    ..."wrong_id id_used forgotten failed no_answer".split(" "),
  ];
  const words = known.map(becameOf);
  expect(new Set(words).size).toBe(known.length);
  expect(words).not.toContain(becameOf("new"));
  expect(becameOf("toString")).toBe(becameOf("new"));
});
