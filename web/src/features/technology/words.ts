/** Says in plain words what technologies do and what became of an order about them. */

import { formatSigned, inText, t } from "../../i18n";
import { CommandResultCode, WaitReason } from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome, Intention } from "../../net/matchStore";
import type { Catalogue } from "../economy/catalogue";
import { joined } from "../economy/catalogue";
import { describeProblem } from "../economy/words";
import type { SentEffect } from "./catalogue";

const NUMBERS: Partial<Record<string, string>> = {
  capacity_base: t("technology.administrativeCapacity"),
  credit_limit_hours: t("technology.creditLimit"),
  research_cost_percent: t("technology.costOfResearch"),
  tariff_income_percent: t("technology.incomeFromTariffs"),
  tax_per_population: t("technology.incomeFromTaxes"),
  training_artisan_money: t("technology.moneyToTrainAnArtisan"),
  training_master_money: t("technology.moneyToTrainAMaster"),
  transport_per_merchant_ship: t("technology.loadOfAMerchantShip"),
  transport_per_wagon: t("technology.loadOfAWagon"),
};

const STATS: Partial<Record<string, string>> = {
  cost: t("technology.cost"),
  upkeep: t("technology.upkeep"),
  recruit_time: t("technology.recruitingTime"),
  strength: t("technology.strength"),
  speed: t("technology.speed"),
};

const UNIT_CLASSES: Partial<Record<string, string>> = {
  infantry: t("technology.infantry"),
  ranged: t("technology.ranged"),
  cavalry: t("technology.cavalry"),
  artillery: t("technology.artillery"),
  siege: t("technology.siege"),
  navy: t("technology.navy"),
};

const percent = (value = 0) => t("economy.percent", { share: formatSigned(value) });

export function describeEffect(effect: SentEffect, catalogue: Catalogue): string {
  switch (effect.kind) {
    case "unlock_unit":
      return t("technology.letsYouRecruit", {
        unit: inText(catalogue.knowledge.unit(effect.unit ?? "")),
      });
    case "unlock_building":
      return t("technology.letsYouBuild", {
        building: inText(catalogue.building(effect.building ?? "")),
      });
    case "output":
      return t("technology.outputOf", {
        good: inText(catalogue.good(effect.good ?? "")),
        percent: percent(effect.percent),
      });
    case "balance":
      return t("technology.numberChanges", {
        what: NUMBERS[effect.number ?? ""] ?? t("technology.aNumberOfYourNation"),
        percent: percent(effect.percent),
      });
    case "unit":
      return t("technology.ofUnits", {
        stat: STATS[effect.stat ?? ""] ?? t("technology.aValue"),
        class: UNIT_CLASSES[effect.class ?? ""] ?? t("technology.unknownClass"),
        percent: percent(effect.percent),
      });
    default:
      return t("technology.changesSomethingInYourNation");
  }
}

const BRANCHES: Partial<Record<string, string>> = {
  agriculture: t("technology.agriculture"),
  industry: t("technology.industry"),
  seafaring: t("technology.seafaring"),
  warfare: t("technology.warfare"),
  statecraft: t("technology.statecraft"),
};

export const describeBranch = (branch: string) => BRANCHES[branch] ?? t("technology.other");

/** Why an entry of the queue is not worked on. */
export function describeResearchWait(
  wait: WaitReason,
  year: number | undefined,
  missing: readonly string[],
): string {
  switch (wait) {
    case WaitReason.UNSPECIFIED:
      return t("technology.workGoesOn");
    case WaitReason.TURN:
      return t("technology.waitsForItsTurnAnotherTechnology");
    case WaitReason.YEAR:
      return year === undefined
        ? t("technology.waitsItsYearHasNotCome")
        : t("technology.waitsWorkCannotBeginBeforeThe", { year: String(year) });
    case WaitReason.PREREQUISITE:
      return missing.length
        ? t("technology.waitsYourNationMustKnowFirst", { missing: joined(missing) })
        : t("technology.waitsItNeedsAnotherTechnologyFirst");
    case WaitReason.RESOURCES:
      return t("technology.waitsThereAreNotEnoughDucats");
    case WaitReason.INSOLVENT:
      return t("technology.waitsTheNationIsInsolvent");
    default:
      return t("technology.waits");
  }
}

const NOT_ABLE: Partial<Record<string, string>> = {
  queueResearch: t("technology.notAddedYourNationKnowsIt"),
  recruitSpy: t("technology.noSpyWasHiredYourNation"),
  sendSpy: t("technology.theSpyWasNotSentIt"),
  recallSpy: t("technology.theSpyWasNotRecalledIt"),
};

const INVALID_TARGET: Partial<Record<string, string>> = {
  moveResearch: t("technology.theQueueWasNotChangedThe"),
  cancelResearch: t("technology.nothingWasCancelledTheTechnologyIs"),
  sendSpy: t("technology.theSpyWasNotSentThe"),
  recallSpy: t("technology.theSpyWasNotRecalledIt2"),
  dismissSpy: t("technology.nothingWasDoneTheSpyIs"),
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
