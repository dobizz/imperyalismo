import { useEffect, useState } from "react";
import { formatList, inText, t } from "../../i18n";
import { request } from "../../net/api";
import {
  type ConferenceData,
  type CongressRules,
  type DiplomacyRules,
  type MinorRules,
  newConferenceData,
  type SentConference,
  type SentCongress,
  type SentDiplomacy,
  type SentMinor,
} from "../diplomacy/catalogue";
import { linkedCatalogue } from "../encyclopedia/linkedCatalogue";
import { type GovernanceData, newGovernanceData, type SentRules } from "../governance/rules";
import { type EventInfo, type History, newHistory } from "../history/catalogue";
import { type MilitaryData, newMilitaryData, type SentMilitary } from "../military/catalogue";
import { type Knowledge, newKnowledge, type SentKnowledge } from "../technology/catalogue";
import { formatAmount, formatMoney } from "./amounts";

/** An amount in thousandths, of money if the good is empty. */
export interface Amount {
  readonly good: string;
  readonly amount: bigint;
}

interface Named {
  key: string;
  name: string;
}

export interface SentAmount {
  good: string;
  amount: number;
}

/** The answer to `GET /api/catalogue`. */
export interface SentCatalogue extends SentKnowledge, SentMilitary {
  goods: (Named & { reference_price?: number })[];
  provinces: (Named & { culture?: string })[];
  nations?: { key: string; culture: string; capital?: string; provinces?: string[] }[];
  governance?: SentRules;
  diplomacy?: SentDiplomacy;
  conference?: SentConference;
  congress?: SentCongress;
  minor?: SentMinor;
  events?: EventInfo[];
  buildings: (Named & {
    cost: SentAmount[];
    minutes: number;
    upkeep: number;
    work: { inputs: SentAmount[]; outputs: SentAmount[]; labour: number }[];
  })[];
  artisan_cost: SentAmount[];
  master_cost: SentAmount[];
  survey_cost: SentAmount[];
  survey_minutes: number;
  capital_move_cost: SentAmount[];
  capital_move_minutes: number;
}

export interface Work {
  readonly inputs: readonly Amount[];
  readonly outputs: readonly Amount[];
  readonly labour: bigint;
}

export interface BuildingInfo {
  readonly cost: readonly Amount[];
  /** How long it takes to build. */
  readonly minutes: number;
  /** Money per minute. */
  readonly upkeep: bigint;
  /** What it can do in a minute, one of them at a time. */
  readonly work: readonly Work[];
}

/** Names and numbers of the game data, for display. Whoever needs a decision asks the server. */
export interface Catalogue {
  /** The keys of all goods, or none until the data has loaded. */
  readonly goods: readonly string[];
  /** The same for buildings. */
  readonly buildings: readonly string[];
  readonly good: (key: string) => string;
  /** What the rules take a unit of a good to be worth, in thousandths of a ducat. It is no price of the market. */
  readonly referencePrice: (good: string) => bigint | undefined;
  readonly building: (key: string) => string;
  readonly province: (key: string) => string;
  /** Undefined until the data has loaded. */
  readonly info: (building: string) => BuildingInfo | undefined;
  readonly artisanCost: readonly Amount[];
  readonly masterCost: readonly Amount[];
  /** What a survey of a province costs, and how long it takes. */
  readonly surveyCost: readonly Amount[];
  readonly surveyMinutes: number;
  /** The same for moving the capital. */
  readonly capitalMoveCost: readonly Amount[];
  readonly capitalMoveMinutes: number;
  /** Technologies, unit names and the calendar. */
  readonly knowledge: Knowledge;
  /** Cultures and the numbers of governance. Undefined until the data has loaded. */
  readonly governance: GovernanceData | undefined;
  /** Unit types, movement and the cost of a war. */
  readonly military: MilitaryData;
  /** The limits of treaties and relations. */
  readonly diplomacy: DiplomacyRules;
  /** War points and what demands cost. Undefined until the data has loaded. */
  readonly conference: ConferenceData | undefined;
  /** How the nations vote in a Congress, and what that does. */
  readonly congress: CongressRules;
  /** What makes minor nations join a nation. */
  readonly minor: MinorRules;
  /** Historical events. */
  readonly history: History;
}

export const amounts = (list: readonly SentAmount[]): Amount[] =>
  list.map(({ good, amount }) => ({ good, amount: BigInt(amount) }));

/** Without data everything appears by its key, which is readable. */
export function newCatalogue(sent?: SentCatalogue): Catalogue {
  const names = (list: readonly Named[] = []) => {
    const byKey = new Map(list.map(({ key, name }) => [key, name]));
    return (key: string) => byKey.get(key) ?? key.replaceAll("_", " ");
  };
  const buildings = new Map(
    sent?.buildings.map(({ key, cost, minutes, upkeep, work }) => [
      key,
      {
        cost: amounts(cost),
        minutes,
        upkeep: BigInt(upkeep),
        work: work.map(({ inputs, outputs, labour }) => ({
          inputs: amounts(inputs),
          outputs: amounts(outputs),
          labour: BigInt(labour),
        })),
      },
    ]),
  );
  const references = new Map(
    sent?.goods.flatMap(({ key, reference_price: price }) => (price ? [[key, BigInt(price)]] : [])),
  );
  return {
    goods: sent?.goods.map(({ key }) => key) ?? [],
    buildings: [...buildings.keys()],
    good: names(sent?.goods),
    referencePrice: (key) => references.get(key),
    building: names(sent?.buildings),
    province: names(sent?.provinces),
    info: (key) => buildings.get(key),
    artisanCost: amounts(sent?.artisan_cost ?? []),
    masterCost: amounts(sent?.master_cost ?? []),
    surveyCost: amounts(sent?.survey_cost ?? []),
    surveyMinutes: sent?.survey_minutes ?? 0,
    capitalMoveCost: amounts(sent?.capital_move_cost ?? []),
    capitalMoveMinutes: sent?.capital_move_minutes ?? 0,
    knowledge: newKnowledge(sent),
    governance: newGovernanceData(sent),
    military: newMilitaryData(sent),
    diplomacy: sent?.diplomacy,
    conference: newConferenceData(sent),
    congress: sent?.congress,
    minor: sent?.minor,
    history: newHistory(sent?.events),
  };
}

/** Writes amounts as "80 ducats and 5 timber". */
export function listAmounts(list: readonly Amount[], catalogue: Catalogue): string {
  return joined(
    list.map(({ good, amount }) =>
      good === ""
        ? formatMoney(amount)
        : t("economy.goodAmount", {
            amount: formatAmount(amount),
            good: inText(catalogue.good(good)),
          }),
    ),
  );
}

export const joined = formatList;

const EMPTY = newCatalogue();

/** Loads the catalogue once it is `wanted`, and then no more. It is the same in every match. Its names open their pages. */
export function useCatalogue(wanted = true): {
  catalogue: Catalogue;
  failed: boolean;
  retry: () => void;
} {
  const [catalogue, setCatalogue] = useState(EMPTY);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const load = wanted && catalogue === EMPTY;
  // biome-ignore lint/correctness/useExhaustiveDependencies: another attempt loads again.
  useEffect(() => {
    if (!load) {
      return;
    }
    const controller = new AbortController();
    const { signal } = controller;
    request<SentCatalogue>("GET", "/api/catalogue", undefined, signal).then(
      (sent) => setCatalogue(linkedCatalogue(newCatalogue(sent))),
      () => !signal.aborted && setFailed(true),
    );
    return () => controller.abort();
  }, [load, attempt]);
  return {
    catalogue,
    failed,
    retry: () => {
      setFailed(false);
      setAttempt(attempt + 1);
    },
  };
}
