/**
 * Says in plain words what the server reports. Every function has an answer for a value that a newer
 * server may send, because tasks add values.
 */

import { formatFacts, inText, t } from "../../i18n";
import {
  type Building,
  BuildingLimit,
  CommandResultCode,
  Connection,
  FlowReason,
  HungerStage,
  SolvencyStage,
  type Stock,
  WaitReason,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome, Intention } from "../../net/matchStore";
import { formatAmount } from "./amounts";
import { type Catalogue, joined, listAmounts, type Work } from "./catalogue";

const REASONS: Partial<Record<FlowReason, string>> = {
  [FlowReason.ENDOWMENT]: t("economy.givenAtTheStart"),
  [FlowReason.EXTRACTION]: t("economy.takenFromTheLand"),
  [FlowReason.PRODUCTION]: t("economy.madeInWorkshops"),
  [FlowReason.COINAGE]: t("economy.coined"),
  [FlowReason.TAXATION]: t("economy.taxes"),
  [FlowReason.CONSUMPTION]: t("economy.usedByThePeople"),
  [FlowReason.RECIPE_INPUT]: t("economy.usedInWorkshops"),
  [FlowReason.MINTED_METAL]: t("economy.madeIntoCoins"),
  [FlowReason.CONSTRUCTION]: t("economy.construction"),
  [FlowReason.RECRUITMENT]: t("economy.recruitingUnits"),
  [FlowReason.TRAINING]: t("economy.trainingWorkers"),
  [FlowReason.RESEARCH]: t("economy.research"),
  [FlowReason.UPKEEP]: t("economy.upkeep"),
  [FlowReason.INTEREST]: t("economy.interestOnDebt"),
  [FlowReason.MILITARY_STOCK]: t("economy.usedByUnits"),
  [FlowReason.LOSS]: t("economy.lost"),
  [FlowReason.ESCROW]: t("economy.setAside"),
  [FlowReason.RELEASE]: t("economy.givenBack"),
  [FlowReason.TRADE]: t("economy.trade"),
  [FlowReason.TARIFF]: t("economy.tariffs"),
  [FlowReason.SHIPMENT]: t("economy.shipping"),
  [FlowReason.CAPTURE]: t("economy.captured"),
  [FlowReason.AGREEMENT]: t("economy.treaties"),
  [FlowReason.ANNEXATION]: t("economy.annexation"),
  [FlowReason.BORROWING]: t("economy.borrowed"),
  [FlowReason.REPAYMENT]: t("economy.debtPaidBack"),
  [FlowReason.LIQUIDATED]: t("economy.soldToAvertABankruptcy"),
  [FlowReason.LIQUIDATION]: t("economy.goodsSoldToAvertABankruptcy"),
};

export function describeReason(reason: FlowReason): string {
  return REASONS[reason] ?? t("economy.other");
}

/** Whether something keeps the building from working as much as it could. */
export function isHeldUp({ limit }: Pick<Building, "limit">): boolean {
  return (
    limit !== BuildingLimit.UNSPECIFIED &&
    limit !== BuildingLimit.NONE &&
    limit !== BuildingLimit.NEW
  );
}

export function describeLimit(
  { limit, lacking }: Pick<Building, "limit" | "lacking">,
  catalogue: Catalogue,
): string {
  switch (limit) {
    case BuildingLimit.UNSPECIFIED:
      return t("economy.makesNoGoods");
    case BuildingLimit.NONE:
      return t("economy.worksAtFullOutput");
    case BuildingLimit.LABOUR:
      return t("economy.heldUpTheProvinceHasToo");
    case BuildingLimit.INPUT:
      return t("economy.heldUpThereIsTooLittle", {
        good: inText(catalogue.good(lacking)),
      });
    case BuildingLimit.NEW:
      return t("economy.newItStartsWorkWithinA");
    case BuildingLimit.TRANSPORT:
      return t("economy.heldUpNotAllOfIts");
    case BuildingLimit.SABOTAGE:
      return t("economy.stoppedBySabotageItWorksAgain");
    default:
      return t("economy.heldUp2");
  }
}

/** Says how the goods of a province get to the capital, or nothing if a newer server knows another way. */
export function describeConnection(connection: Connection): string {
  switch (connection) {
    case Connection.CAPITAL:
      return t("economy.theCapitalItsGoodsNeedNo");
    case Connection.LAND:
      return t("economy.connectedToTheCapitalByLand");
    case Connection.SEA:
      return t("economy.connectedToTheCapitalBySea");
    case Connection.NO_LINK:
      return t("economy.notConnectedNoRoadRiverOr");
    case Connection.BLOCKADED:
      return t("economy.cutOffAPortOnThe");
    default:
      return "";
  }
}

/** Whether no goods leave a province. */
export function isCutOff(connection: Connection): boolean {
  return connection === Connection.NO_LINK || connection === Connection.BLOCKADED;
}

export function describeWait(
  wait: WaitReason,
  missing: readonly Pick<Stock, "good" | "amount">[],
  catalogue: Catalogue,
): string {
  switch (wait) {
    case WaitReason.UNSPECIFIED:
      return t("economy.goesOn");
    case WaitReason.TURN:
      return t("economy.waitsForItsTurn");
    case WaitReason.RESOURCES:
      return t("economy.waitsMissing", { missing: listAmounts(missing, catalogue) });
    case WaitReason.INSOLVENT:
      return t("economy.waitsTheNationIsInsolvent");
    case WaitReason.HUNGER:
      return t("economy.waitsThePeopleAreHungry");
    case WaitReason.WORKERS:
      return t("economy.waitsThereIsNobodyLeftTo");
    case WaitReason.YEAR:
      return t("economy.waitsItsYearHasNotCome");
    case WaitReason.PREREQUISITE:
      return t("economy.waitsItNeedsAnotherTechnologyFirst");
    case WaitReason.OCCUPIED:
      return t("economy.waitsAnotherNationOccupiesTheProvince");
    default:
      return t("economy.waits");
  }
}

/** Whether something other than an earlier order keeps an order waiting. */
export function isStuck(wait: WaitReason): boolean {
  return wait !== WaitReason.UNSPECIFIED && wait !== WaitReason.TURN;
}

export function describeHunger(stage: HungerStage): string {
  switch (stage) {
    case HungerStage.FED:
      return t("economy.thePeopleHaveEnoughFood");
    case HungerStage.HUNGRY:
      return t("economy.thePeopleAreHungryAndWork");
    case HungerStage.RIOTING:
      return t("economy.thePeopleRiotBecauseOfHunger");
    case HungerStage.STARVING:
      return t("economy.thePeopleAreStarving");
    default:
      return "";
  }
}

export function describeStage(stage: SolvencyStage): string {
  switch (stage) {
    case SolvencyStage.SOLVENT:
      return t("economy.solvent");
    case SolvencyStage.IN_DEBT:
      return t("economy.inDebt");
    case SolvencyStage.INSOLVENT:
      return t("economy.insolventConstructionAndTrainingStandStill");
    case SolvencyStage.BANKRUPT:
      return t("economy.bankrupt");
    default:
      return t("economy.unknown");
  }
}

// A refusal says little on purpose, so these name what the reason may be.
const INVALID_TARGETS: Partial<Record<string, string>> = {
  chooseEvent: t("economy.nothingWasDecidedTheEventDoes"),
  queueBuilding: t("economy.theBuildingWasNotOrderedThe"),
  moveConstruction: t("economy.theOrderWasNotMovedIt"),
  cancelConstruction: t("economy.nothingWasCancelledTheOrderIs"),
  trainWorkers: t("economy.theTrainingWasNotChangedThe"),
  prospectProvince: t("economy.noSurveyWasOrderedTheProvince"),
  cancelProspecting: t("economy.nothingWasCancelledTheSurveyIs"),
  moveCapital: t("economy.theCapitalDoesNotMoveIt"),
  cancelCapitalMove: t("economy.nothingWasCancelledTheMoveIs"),
  recruitUnit: t("economy.theUnitWasNotOrderedThe"),
  moveRecruitment: t("economy.theOrderWasNotMovedThe"),
  cancelRecruitment: t("economy.nothingWasCancelledTheUnitIs"),
};

const NOT_ABLE: Partial<Record<string, string>> = {
  recruitUnit: t("economy.theUnitWasNotOrderedThe2"),
};

/** Says why a command did not work, or returns nothing if it did. */
export function describeProblem(intention: Intention, outcome: CommandOutcome): string {
  switch (outcome.status) {
    case "accepted":
      return "";
    case "unanswered":
      return t("economy.theConnectionEndedBeforeTheServer");
    case "not-sent":
      return outcome.reason === "queue-full"
        ? t("economy.theOrderWasNotSentBecause")
        : t("economy.theOrderWasNotSentBecause2");
    case "rejected":
      switch (outcome.code) {
        case CommandResultCode.INVALID_TARGET:
          return INVALID_TARGETS[intention.case ?? ""] ?? t("economy.theServerRefusedTheOrder");
        case CommandResultCode.RATE_LIMITED:
          return t("economy.theOrderWasNotCarriedOut");
        case CommandResultCode.NOT_ABLE:
          return NOT_ABLE[intention.case ?? ""] ?? t("economy.theNationCannotDoThatNow");
        default:
          return t("economy.theServerRefusedTheOrder");
      }
  }
}

/** The name of a building, with the good that it extracts if it could be another. */
export function nameWithGood(
  { building, good }: { building: string; good: string },
  catalogue: Catalogue,
): string {
  const name = catalogue.building(building);
  const obvious = !good || catalogue.info(building)?.work.length === 1;
  return obvious ? name : t("economy.nameWithGood", { name, good: inText(catalogue.good(good)) });
}

/** Says what a building can do in a minute, or only the part about one good. */
export function describeWork(work: readonly Work[], good: string, catalogue: Catalogue): string {
  const sentences = work
    .filter(({ outputs }) => !good || outputs.some((output) => output.good === good))
    .map(({ inputs, outputs, labour }) => {
      const needs = [
        ...(inputs.length > 0 ? [listAmounts(inputs, catalogue)] : []),
        t("economy.labourNeeded", { amount: formatAmount(labour) }),
      ];
      return t("economy.atMostAMinuteFrom", {
        outputs: listAmounts(outputs, catalogue),
        needs: joined(needs),
      });
    });
  return formatFacts(sentences, " ");
}
