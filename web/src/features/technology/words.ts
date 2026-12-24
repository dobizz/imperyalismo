/** Says in plain words what technologies do and what became of an order about them. */
import { CommandResultCode, WaitReason } from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome, Intention } from "../../net/matchStore";
import type { Catalogue } from "../economy/catalogue";
import { joined } from "../economy/catalogue";
import { describeProblem } from "../economy/words";
import type { SentEffect } from "./catalogue";

const NUMBERS: Partial<Record<string, string>> = {
  capacity_base: "Administrative capacity",
  credit_limit_hours: "Credit limit",
  research_cost_percent: "Cost of research",
  tariff_income_percent: "Income from tariffs",
  tax_per_population: "Income from taxes",
  training_artisan_money: "Money to train an artisan",
  training_master_money: "Money to train a master",
  transport_per_merchant_ship: "Load of a merchant ship",
  transport_per_wagon: "Load of a wagon",
};

const STATS: Partial<Record<string, string>> = {
  cost: "Cost",
  upkeep: "Upkeep",
  recruit_time: "Recruiting time",
  strength: "Strength",
  speed: "Speed",
};

const percent = (value = 0) => `${value < 0 ? "−" : "+"}${Math.abs(value)}%`;

export function describeEffect(effect: SentEffect, catalogue: Catalogue): string {
  switch (effect.kind) {
    case "unlock_unit":
      return `Lets you recruit ${catalogue.knowledge.unit(effect.unit ?? "").toLowerCase()}.`;
    case "unlock_building":
      return `Lets you build: ${catalogue.building(effect.building ?? "").toLowerCase()}.`;
    case "output":
      return `Output of ${catalogue.good(effect.good ?? "").toLowerCase()} ${percent(effect.percent)}.`;
    case "balance":
      return `${NUMBERS[effect.number ?? ""] ?? "A number of your nation"} ${percent(effect.percent)}.`;
    case "unit":
      return `${STATS[effect.stat ?? ""] ?? "A value"} of ${effect.class} units ${percent(effect.percent)}.`;
    default:
      return "Changes something in your nation.";
  }
}

const BRANCHES: Partial<Record<string, string>> = {
  agriculture: "Agriculture",
  industry: "Industry",
  seafaring: "Seafaring",
  warfare: "Warfare",
  statecraft: "Statecraft",
};

export const describeBranch = (branch: string) => BRANCHES[branch] ?? "Other";

/** Why an entry of the queue is not worked on. */
export function describeResearchWait(
  wait: WaitReason,
  year: number | undefined,
  missing: readonly string[],
): string {
  switch (wait) {
    case WaitReason.UNSPECIFIED:
      return "Work goes on.";
    case WaitReason.TURN:
      return "Waits for its turn: another technology comes first.";
    case WaitReason.YEAR:
      return year === undefined
        ? "Waits: its year has not come."
        : `Waits: work cannot begin before the year ${year}.`;
    case WaitReason.PREREQUISITE:
      return missing.length
        ? `Waits: your nation must know ${joined(missing)} first.`
        : "Waits: it needs another technology first.";
    case WaitReason.RESOURCES:
      return "Waits: there are not enough ducats or paper for the next minute of work.";
    case WaitReason.INSOLVENT:
      return "Waits: the nation is insolvent.";
    default:
      return "Waits.";
  }
}

const NOT_ABLE: Partial<Record<string, string>> = {
  queueResearch:
    "Not added. Your nation knows it or has queued it already, or the research queue is full.",
  recruitSpy:
    "No spy was hired. Your nation has as many as it can, lacks the money or is insolvent.",
  sendSpy:
    "The spy was not sent. It may be abroad or have this duty already, your nation may lack the money or be insolvent, or it cannot learn that technology now.",
  recallSpy: "The spy was not recalled. It is idle already.",
};

const INVALID_TARGET: Partial<Record<string, string>> = {
  moveResearch: "The queue was not changed. The technology is no longer in it.",
  cancelResearch: "Nothing was cancelled. The technology is no longer in the queue.",
  sendSpy:
    "The spy was not sent. The server cannot aim a mission there, or the spy is no longer yours.",
  recallSpy: "The spy was not recalled. It is no longer yours.",
  dismissSpy: "Nothing was done. The spy is gone already.",
};

export function describeKnowledgeProblem(intention: Intention, outcome: CommandOutcome): string {
  if (outcome.status === "rejected") {
    const table =
      outcome.code === CommandResultCode.NOT_ABLE
        ? NOT_ABLE
        : outcome.code === CommandResultCode.INVALID_TARGET
          ? INVALID_TARGET
          : {};
    const known = table[intention.case ?? ""];
    if (known) {
      return known;
    }
  }
  return describeProblem(intention, outcome);
}
