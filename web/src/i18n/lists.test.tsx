/** Lists of sentences in a language in which all texts without values are the same word. `testKeys.ts` looks at their keys. */
import { act, cleanup, fireEvent, render } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterAll, afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../game/bridge";
import { request } from "../net/api";
import { RuleAnswer, SolvencyStage, TreatyTermKind } from "../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../net/matchStore";
import { loadEnglish, loadMessages, ONE_WORD } from "./testLanguages";

vi.mock("../net/api", async (original) => ({
  ...(await original<typeof import("../net/api")>()),
  request: vi.fn(),
}));

// Some texts are made when their module loads, so the language comes first.
await loadMessages(ONE_WORD);
const { Risks } = await import("../features/orders/shared");
const { Effects } = await import("../features/history/HistoryPanel");
const { EncyclopediaScreen } = await import("../features/encyclopedia/EncyclopediaScreen");
const { StoreScreen } = await import("../features/store/StoreScreen");
const { ResultsScreen } = await import("../features/results/ResultsScreen");
const { EvidenceOf } = await import("../features/admin/EvidenceOf");
const { DiplomacyPanel } = await import("../features/diplomacy/DiplomacyPanel");
const { usePanels } = await import("../features/panel/usePanels");
const { diplomaticView, sentDiplomacy } = await import("../features/diplomacy/testDiplomacy");
const { economy, FakeStore } = await import("../features/economy/testEconomy");
const encyclopedia = await import("../features/encyclopedia/testEncyclopedia");
const { offer, right, store } = await import("../features/store/testStore");
const { names, newResults, place } = await import("../features/results/testResults");
const { MATCH } = await import("../features/admin/testModeration");

/** What the server answers, by the end of the address. */
let answers: Record<string, unknown>;
beforeEach(() => {
  answers = { nations: { nations: [], minor: [{ key: "kilwa", name: "Kilwa" }] } };
  vi.mocked(request).mockImplementation(
    async (_, path) => answers[path.slice(path.lastIndexOf("/") + 1)],
  );
});
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});
afterAll(loadEnglish);

const open = (screen: ReactNode) => act(async () => render(screen));
const click = (element: Element | null | undefined) =>
  act(async () => fireEvent.click(element as Element));
/** The entries of each list. */
const lists = (selector = "ul, ol") =>
  [...document.querySelectorAll(selector)].map((list) =>
    [...list.children].map((entry) => entry.textContent),
  );
const bridge = new EventBridge();
const Diplomacy = ({ store }: { store: MatchStore }) => (
  <DiplomacyPanel {...{ store, bridge }} panels={usePanels()} />
);
const words = (count: number) => new Array<string>(count).fill("Word");

test("the risks of a rule", async () => {
  const { ALLIANCE, EMBASSY, PEACE } = TreatyTermKind;
  const value = { answer: RuleAnswer.ACCEPT, terms: [ALLIANCE, EMBASSY, PEACE], nation: "" };
  await open(<Risks kind={{ case: "answerProposals", value } as never} />);
  expect(lists()).toEqual([words(6)]);
});

test("why a minor nation would not join", async () => {
  answers.catalogue = sentDiplomacy;
  const fake = new FakeStore();
  const { finances } = economy();
  fake.set({
    view: {
      ...diplomaticView({
        relations: [
          { nation: "ming", reputation: 1 },
          { nation: "kilwa", relation: -20 },
        ],
        minorNations: [{ nation: "kilwa" }],
        warfare: { wars: [{ aggressor: "ming", defender: "kilwa" }] },
      }),
      economy: economy({ finances: { ...finances, stage: SolvencyStage.BANKRUPT } }),
    },
  });
  await open(<Diplomacy store={fake.store} />);
  await click(document.querySelector("[data-guide='panel diplomacy']"));
  await click(document.querySelector("[data-guide='page nations']"));
  await click([...document.querySelectorAll("button")].find((one) => one.textContent === "Kilwa"));
  expect(lists(".blocked + .summary")).toEqual([
    ["Word", "Word", "Your reputation is below 40.", "Word"],
  ]);
});

test("what an event does", async () => {
  const effect = { kind: "new", nation: "n1" };
  await open(<Effects effects={[effect, effect, effect]} names={names} />);
  expect(lists()).toEqual([words(3)]);
});

test("what a technology does, and what uses and changes a good", async () => {
  const { sentCatalogue, sentEncyclopedia } = encyclopedia;
  const output = { kind: "output", good: "tea", percent: 5 };
  const unknown = { kind: "new" };
  answers.catalogue = {
    ...sentCatalogue,
    techs: sentCatalogue.techs?.map((tech) =>
      tech.key === "tales" ? { ...tech, effects: [unknown, output, unknown, output] } : tech,
    ),
  };
  answers.encyclopedia = {
    ...sentEncyclopedia,
    goods: sentEncyclopedia.goods.map((good) =>
      good.key === "tea" ? { ...good, tier: "food", research: true } : good,
    ),
  };
  await open(<EncyclopediaScreen path="/encyclopedia/technology/tales" />);
  const changed = "Output of tea +5%.";
  expect(lists(".summary")).toEqual([["Word", changed, "Word", changed]]);
  cleanup();
  await open(<EncyclopediaScreen path="/encyclopedia/good/tea" />);
  expect(lists(".summary")).toEqual([words(3), [`Tales: ${changed}`, `Tales: ${changed}`]]);
});

test("what an offer gives, and what to know before paying", async () => {
  const gives = ["nation_pick", "infinite_match", "mcp_access"].map((key) => right({ key }));
  answers.store = store({ products: [offer({ gives })] });
  await open(<StoreScreen />);
  expect(lists(".cards ul")).toEqual([
    [...words(3), "Up to 6 active matches at once, and the results of older matches"],
  ]);
  const [before] = lists("[aria-labelledby=before] ul");
  expect(before).toHaveLength(6);
  expect(before?.filter((text) => text === "Word")).toHaveLength(5);
});

test("what happened in a match", async () => {
  const event = { tick: 5, kind: "eclipse" as "claim", seat_no: 1, other_seat: 2, province: null };
  const lost = { nation: null, elimination: "military", eliminated_tick: 5 } as const;
  answers.results = newResults({
    events: [event, event],
    ranking: [place(1), place(2, lost), place(3, lost)],
  });
  await open(<ResultsScreen id={MATCH.id} />);
  const [happened] = lists(".timeline");
  expect(happened).toHaveLength(4);
  expect(happened?.filter((text) => text?.endsWith("Word"))).toHaveLength(2);
});

test("the orders of a player, for a moderator", async () => {
  const at = "2026-10-05T10:00:00Z";
  const counted = { count: 2, first_tick: 1, last_tick: 2, first_at: at, last_at: at };
  answers[MATCH.id] = {
    ...{ match: MATCH, tick: 9, log_gone: false, seat_no: 1, nation: null, hashes: 0, chat: [] },
    commands: ["web", "mcp"].map((source) => ({ source, ...counted })),
  };
  await open(<EvidenceOf account="a" match={MATCH} />);
  expect(lists("ul:not(.timeline)")[0]).toHaveLength(2);
});
