import { act, cleanup, fireEvent, render } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { EventBridge } from "../../game/bridge";
import { loadEnglish, loadMessages, TEST_LANGUAGES } from "../../i18n/testLanguages";
import { request } from "../../net/api";
import { AwayEvent } from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";
import { DiplomacyPanel } from "../diplomacy/DiplomacyPanel";
import { diplomaticView, sentDiplomacy } from "../diplomacy/testDiplomacy";
import { EconomyPanel } from "../economy/EconomyPanel";
import { FakeStore } from "../economy/testEconomy";
import { HistoryPanel } from "../history/HistoryPanel";
import { asked, historyView } from "../history/testHistory";
import { MarketPanel } from "../market/MarketPanel";
import { OrdersPanel } from "../orders/OrdersPanel";
import { Report } from "../report/Report";
import { line, report } from "../report/testReport";
import { KnowledgePanel } from "../technology/KnowledgePanel";
import { knowledgeView } from "../technology/testKnowledge";
import { tutorialView } from "../tutorial/testTutorial";
import { PAGES, type PanelKey } from "./panels";
import { usePanels } from "./usePanels";

vi.mock("../../net/api", async (original) => ({
  ...(await original<typeof import("../../net/api")>()),
  request: vi.fn(),
}));

/** What happened that a line of the report is about, for each panel that it can open. */
const EVENTS: Readonly<Record<PanelKey, AwayEvent>> = {
  economy: AwayEvent.BUILDING_FINISHED,
  market: AwayEvent.GOODS_SOLD,
  diplomacy: AwayEvent.CONFERENCE_OPENED,
  orders: AwayEvent.RULE_FAILED,
  knowledge: AwayEvent.TECHNOLOGY_LEARNED,
  history: AwayEvent.HISTORY_QUESTION,
};
const PANELS = Object.keys(EVENTS) as PanelKey[];

/** A nation that has every panel. */
function everything(): View {
  const { economy, market, standingOrders } = tutorialView();
  const { technology, espionage } = knowledgeView();
  const { historicalEvents } = historyView(asked);
  return {
    ...diplomaticView(),
    ...{ economy, market, standingOrders, technology, espionage, historicalEvents },
  };
}

let fake: FakeStore;
beforeEach(() => {
  vi.mocked(request).mockImplementation(async (_, path) =>
    path === "/api/catalogue" ? sentDiplomacy : { nations: [], minor: [], duration_days: 14 },
  );
  fake = new FakeStore();
  fake.set({ view: everything() });
});
afterEach(async () => {
  cleanup();
  vi.clearAllMocks();
  await loadEnglish();
});

function Match() {
  const parts = { store: fake.store, bridge: new EventBridge(), panels: usePanels() };
  return (
    <>
      <EconomyPanel {...parts} />
      <MarketPanel {...parts} />
      <DiplomacyPanel {...parts} />
      <OrdersPanel {...parts} />
      <KnowledgePanel match="m" {...parts} />
      <HistoryPanel match="m" {...parts} />
      <Report {...parts} />
    </>
  );
}

const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)];
const guides = (selector: string) => all(selector).map((one) => one.dataset.guide);
const click = (selector: string) =>
  act(async () => fireEvent.click(document.querySelector(selector) as HTMLElement));

/** Opens each panel from the report and then each of its pages. Returns the elements of each page, without any text. */
async function tour(): Promise<Record<string, string>> {
  const pages: Record<string, string> = {};
  await act(async () => render(<Match />));
  for (const panel of PANELS) {
    await act(async () => fake.set({ report: report({ lines: [line(EVENTS[panel])] }) }));
    await click(".report .lines button");
    expect(guides("[data-guide][aria-expanded=true]")).toEqual([`panel ${panel}`]);
    expect(guides(".panel [data-guide^='page ']")).toEqual(
      PAGES[panel].map((page) => `page ${page}`),
    );
    for (const page of PAGES[panel]) {
      await click(`[data-guide="page ${page}"]`);
      expect(guides(".panel [data-guide][aria-pressed=true]")).toEqual([`page ${page}`]);
      pages[page] = all(".panel *")
        .map((one) => one.tagName)
        .join(" ");
    }
  }
  cleanup();
  return pages;
}

test.each(TEST_LANGUAGES)(
  "the report opens each panel, which shows one page at a time, in %s",
  async (_, messages) => {
    const english = await tour();
    expect(Object.keys(english)).toEqual(PANELS.flatMap((panel) => PAGES[panel]));
    fake.set({ report: null });
    await loadMessages(messages);
    expect(await tour()).toEqual(english);
  },
);
