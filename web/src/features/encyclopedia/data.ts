/** What `GET /api/encyclopedia` says beyond the catalogue. */
import { useEffect, useState } from "react";
import { request } from "../../net/api";
import type { SentAmount } from "../economy/catalogue";
import { type Kind, mark } from "./names";

/** Its text is about history, and empty if the content has none. Each line is a paragraph. */
interface Described {
  readonly text: string;
}

/** How an entry relates to history. */
export interface RecordOf {
  readonly key: string;
  readonly sources: readonly string[];
  /** Its date is uncertain. */
  readonly circa: boolean;
  /** Where the game differs from history, or empty. */
  readonly explanation: string;
}

export interface GoodRecord extends RecordOf, Described {
  readonly tier: string;
  readonly deposit: string;
  readonly start: string;
  readonly luxury: boolean;
  /** In thousandths of a ducat, or 0. */
  readonly coin_value: number;
  /** Research uses it up. */
  readonly research: boolean;
  /** Where a match may place its deposits. */
  readonly regions: readonly (RecordOf & { readonly name: string })[];
}

export interface NationRecord extends RecordOf, Described {
  readonly name: string;
  /** No player can have it. */
  readonly minor: boolean;
  readonly culture: string;
  readonly capital: string;
  /** Those that it has when a match starts. */
  readonly provinces: readonly string[];
  readonly rulers: readonly {
    readonly name: string;
    readonly title: string;
    readonly from: number;
    readonly circa: boolean;
  }[];
  readonly head_start: string;
  readonly regional: readonly string[];
  readonly leaning?: {
    readonly kind: string;
    readonly reason: string;
    readonly sources: readonly string[];
  };
}

export interface TechRecord extends RecordOf, Described {
  /** Every nation knows it at the start. */
  readonly common: boolean;
}

/** A part of history that no rule of the game stands for. */
export interface TopicRecord extends RecordOf, Described {
  readonly name: string;
}

/** The text and sources of an event are in the catalogue. */
export interface EventRecord {
  readonly key: string;
  readonly circa: boolean;
  readonly from: number;
  readonly to: number;
  readonly actors: readonly string[];
  readonly default: string;
  readonly hours: number;
  readonly times: number;
  readonly every_years: number;
}

export interface SentEncyclopedia {
  readonly goods: readonly GoodRecord[];
  readonly nations: readonly NationRecord[];
  readonly techs: readonly TechRecord[];
  readonly events: readonly EventRecord[];
  readonly topics: readonly TopicRecord[];
  readonly units: readonly { readonly key: string; readonly cost: readonly SentAmount[] }[];
}

export interface Records {
  readonly goods: ReadonlyMap<string, GoodRecord>;
  readonly nations: ReadonlyMap<string, NationRecord>;
  readonly techs: ReadonlyMap<string, TechRecord>;
  readonly events: ReadonlyMap<string, EventRecord>;
  readonly topics: ReadonlyMap<string, TopicRecord>;
  readonly units: SentEncyclopedia["units"];
  /** It opens the page of the nation. */
  readonly nationName: (key: string) => string;
  readonly topicName: (key: string) => string;
}

const byKey = <T extends { key: string }>(list: readonly T[]) =>
  new Map(list.map((one) => [one.key, one]));

export function newRecords(sent: SentEncyclopedia): Records {
  const nations = byKey(sent.nations);
  const topics = byKey(sent.topics);
  const nameIn = (kind: Kind, list: ReadonlyMap<string, { name: string }>) => (key: string) => {
    const name = list.get(key)?.name;
    return name === undefined ? key : mark(kind, key, name);
  };
  return {
    goods: byKey(sent.goods),
    nations,
    techs: byKey(sent.techs),
    events: byKey(sent.events),
    topics,
    units: sent.units,
    nationName: nameIn("nation", nations),
    topicName: nameIn("topic", topics),
  };
}

/** Loads the records once they are `wanted`, and then no more. */
export function useRecords(wanted: boolean): {
  records: Records | undefined;
  failed: boolean;
  retry: () => void;
} {
  const [records, setRecords] = useState<Records>();
  const [failed, setFailed] = useState(false);
  const load = wanted && !records && !failed;
  useEffect(() => {
    if (!load) {
      return;
    }
    const controller = new AbortController();
    const { signal } = controller;
    request<SentEncyclopedia>("GET", "/api/encyclopedia", undefined, signal).then(
      (sent) => !signal.aborted && setRecords(newRecords(sent)),
      () => !signal.aborted && setFailed(true),
    );
    return () => controller.abort();
  }, [load]);
  return { records, failed, retry: () => setFailed(false) };
}
