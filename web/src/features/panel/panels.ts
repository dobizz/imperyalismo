/**
 * The panels over the map and their pages. Code knows them only by these keys, which stay the same in every language. Their
 * names are for the player: ask for them when they are shown, and never compare or keep them.
 */
import { type PlainKey, t } from "../../i18n";

const PANEL_NAMES = {
  economy: "economy.economy",
  market: "market.market",
  diplomacy: "diplomacy.diplomacy",
  orders: "orders.standingOrders",
  knowledge: "technology.knowledge",
  history: "history.history",
} as const satisfies Readonly<Record<string, PlainKey>>;
export type PanelKey = keyof typeof PANEL_NAMES;

/** The pages of all panels together, so that no two have the same key. */
const PAGE_NAMES = {
  stock: "economy.stock",
  provinces: "economy.provinces",
  budget: "economy.budget",
  governance: "economy.governance",

  offers: "market.offers",
  yourOffers: "market.yourOffers",
  newOffer: "market.newOffer",
  prices: "market.prices",
  partners: "market.partners",

  nations: "diplomacy.nations",
  proposals: "diplomacy.proposals",
  writeATreaty: "diplomacy.writeATreaty",
  calls: "diplomacy.calls",
  congress: "diplomacy.congress",
  standings: "diplomacy.standings",
  messages: "diplomacy.messages",

  rules: "orders.rules",
  writeARule: "orders.writeARule",
  reserves: "orders.reserves",

  technologies: "technology.technologies",
  spies: "technology.spies",

  decisions: "history.decisions",
  pastEvents: "history.pastEvents",
} as const satisfies Readonly<Record<string, PlainKey>>;
export type PageKey = keyof typeof PAGE_NAMES;

/** The pages of each panel, in the order of their buttons. */
export const PAGES = {
  economy: ["stock", "provinces", "budget", "governance"],
  market: ["offers", "yourOffers", "newOffer", "prices", "partners"],
  diplomacy: [
    ...(["nations", "proposals", "writeATreaty", "calls"] as const),
    ...(["congress", "standings", "messages"] as const),
  ],
  orders: ["rules", "writeARule", "reserves"],
  knowledge: ["technologies", "spies"],
  history: ["decisions", "pastEvents"],
} as const satisfies Readonly<Record<PanelKey, readonly PageKey[]>>;
export type PageOf<Key extends PanelKey> = (typeof PAGES)[Key][number];

export const panelName = (panel: PanelKey): string => t(PANEL_NAMES[panel]);
export const pageName = (page: PageKey): string => t(PAGE_NAMES[page]);

/** What `data-guide` says on the button of a panel, by which the guide of the tutorial finds it. */
export const panelGuide = (panel: PanelKey) => `panel ${panel}` as const;
export const pageGuide = (page: PageKey) => `page ${page}` as const;
