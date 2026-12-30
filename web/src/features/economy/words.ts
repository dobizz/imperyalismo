/**
 * Says in plain words what the server reports. Every function has an answer for a value that a newer
 * server may send, because tasks add values.
 */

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
  [FlowReason.ENDOWMENT]: "Given at the start",
  [FlowReason.EXTRACTION]: "Taken from the land",
  [FlowReason.PRODUCTION]: "Made in workshops",
  [FlowReason.COINAGE]: "Coined",
  [FlowReason.TAXATION]: "Taxes",
  [FlowReason.CONSUMPTION]: "Used by the people",
  [FlowReason.RECIPE_INPUT]: "Used in workshops",
  [FlowReason.MINTED_METAL]: "Made into coins",
  [FlowReason.CONSTRUCTION]: "Construction",
  [FlowReason.RECRUITMENT]: "Recruiting units",
  [FlowReason.TRAINING]: "Training workers",
  [FlowReason.RESEARCH]: "Research",
  [FlowReason.UPKEEP]: "Upkeep",
  [FlowReason.INTEREST]: "Interest on debt",
  [FlowReason.MILITARY_STOCK]: "Used by units",
  [FlowReason.LOSS]: "Lost",
  [FlowReason.ESCROW]: "Set aside",
  [FlowReason.RELEASE]: "Given back",
  [FlowReason.TRADE]: "Trade",
  [FlowReason.TARIFF]: "Tariffs",
  [FlowReason.SHIPMENT]: "Shipping",
  [FlowReason.CAPTURE]: "Captured",
  [FlowReason.AGREEMENT]: "Treaties",
  [FlowReason.ANNEXATION]: "Annexation",
  [FlowReason.BORROWING]: "Borrowed",
  [FlowReason.REPAYMENT]: "Debt paid back",
  [FlowReason.LIQUIDATED]: "Sold to avert a bankruptcy",
  [FlowReason.LIQUIDATION]: "Goods sold to avert a bankruptcy",
};

export function describeReason(reason: FlowReason): string {
  return REASONS[reason] ?? "Other";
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
      return "Makes no goods.";
    case BuildingLimit.NONE:
      return "Works at full output.";
    case BuildingLimit.LABOUR:
      return "Held up: the province has too little labour left for it.";
    case BuildingLimit.INPUT:
      return `Held up: there is too little ${catalogue.good(lacking).toLowerCase()}.`;
    case BuildingLimit.NEW:
      return "New. It starts work within a minute.";
    case BuildingLimit.TRANSPORT:
      return "Held up: not all of its goods can be carried to the capital.";
    case BuildingLimit.SABOTAGE:
      return "Stopped by sabotage. It works again after a while.";
    default:
      return "Held up.";
  }
}

/** Says how the goods of a province get to the capital, or nothing if a newer server knows another way. */
export function describeConnection(connection: Connection): string {
  switch (connection) {
    case Connection.CAPITAL:
      return "The capital: its goods need no transport.";
    case Connection.LAND:
      return "Connected to the capital by land.";
    case Connection.SEA:
      return "Connected to the capital by sea.";
    case Connection.NO_LINK:
      return "Not connected: no road, river or port leads to the capital.";
    case Connection.BLOCKADED:
      return "Cut off: a port on the way is blockaded.";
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
      return "Goes on.";
    case WaitReason.TURN:
      return "Waits for its turn.";
    case WaitReason.RESOURCES:
      return `Waits: ${listAmounts(missing, catalogue)} missing.`;
    case WaitReason.INSOLVENT:
      return "Waits: the nation is insolvent.";
    case WaitReason.HUNGER:
      return "Waits: the people are hungry.";
    case WaitReason.WORKERS:
      return "Waits: there is nobody left to train.";
    case WaitReason.YEAR:
      return "Waits: its year has not come.";
    case WaitReason.PREREQUISITE:
      return "Waits: it needs another technology first.";
    case WaitReason.OCCUPIED:
      return "Waits: another nation occupies the province.";
    default:
      return "Waits.";
  }
}

/** Whether something other than an earlier order keeps an order waiting. */
export function isStuck(wait: WaitReason): boolean {
  return wait !== WaitReason.UNSPECIFIED && wait !== WaitReason.TURN;
}

export function describeHunger(stage: HungerStage): string {
  switch (stage) {
    case HungerStage.FED:
      return "The people have enough food.";
    case HungerStage.HUNGRY:
      return "The people are hungry and work less.";
    case HungerStage.RIOTING:
      return "The people riot because of hunger. They work less and pay less tax.";
    case HungerStage.STARVING:
      return "The people are starving.";
    default:
      return "";
  }
}

export function describeStage(stage: SolvencyStage): string {
  switch (stage) {
    case SolvencyStage.SOLVENT:
      return "Solvent";
    case SolvencyStage.IN_DEBT:
      return "In debt";
    case SolvencyStage.INSOLVENT:
      return "Insolvent: construction and training stand still";
    case SolvencyStage.BANKRUPT:
      return "Bankrupt";
    default:
      return "Unknown";
  }
}

// A refusal says little on purpose, so these name what the reason may be.
const INVALID_TARGETS: Partial<Record<string, string>> = {
  chooseEvent: "Nothing was decided. The event does not wait for your decision any more.",
  queueBuilding:
    "The building was not ordered. The province has no place for it any more, or is no longer yours.",
  moveConstruction: "The order was not moved. It is finished, cancelled or no longer yours.",
  cancelConstruction: "Nothing was cancelled. The order is finished, gone or no longer yours.",
  trainWorkers: "The training was not changed. The province is no longer yours.",
  prospectProvince:
    "No survey was ordered. The province is surveyed, one is ordered already, or it is no longer yours.",
  cancelProspecting: "Nothing was cancelled. The survey is finished, gone or no longer yours.",
  moveCapital:
    "The capital does not move. It is there or moving already, or the province is occupied or no longer yours.",
  cancelCapitalMove: "Nothing was cancelled. The move is finished or cancelled already.",
  recruitUnit: "The unit was not ordered. The province is no longer yours.",
  moveRecruitment: "The order was not moved. The unit is trained, cancelled or no longer yours.",
  cancelRecruitment: "Nothing was cancelled. The unit is trained, gone or no longer yours.",
};

const NOT_ABLE: Partial<Record<string, string>> = {
  recruitUnit:
    "The unit was not ordered. The queue of the province is full, or your nation cannot train it there.",
};

/** Says why a command did not work, or returns nothing if it did. */
export function describeProblem(intention: Intention, outcome: CommandOutcome): string {
  switch (outcome.status) {
    case "accepted":
      return "";
    case "unanswered":
      return "The connection ended before the server answered. Check whether the order was carried out.";
    case "not-sent":
      return outcome.reason === "queue-full"
        ? "The order was not sent, because too many others wait for an answer."
        : "The order was not sent, because there is no connection to the match.";
    case "rejected":
      switch (outcome.code) {
        case CommandResultCode.INVALID_TARGET:
          return INVALID_TARGETS[intention.case ?? ""] ?? "The server refused the order.";
        case CommandResultCode.RATE_LIMITED:
          return "The order was not carried out, because too many came at once. Try again in a moment.";
        case CommandResultCode.NOT_ABLE:
          return NOT_ABLE[intention.case ?? ""] ?? "The nation cannot do that now.";
        default:
          return "The server refused the order.";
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
  return obvious ? name : `${name} (${catalogue.good(good).toLowerCase()})`;
}

/** Says what a building can do in a minute, or only the part about one good. */
export function describeWork(work: readonly Work[], good: string, catalogue: Catalogue): string {
  return work
    .filter(({ outputs }) => !good || outputs.some((output) => output.good === good))
    .map(({ inputs, outputs, labour }) => {
      const needs = [
        ...(inputs.length > 0 ? [listAmounts(inputs, catalogue)] : []),
        `${formatAmount(labour)} labour`,
      ];
      return `At most ${listAmounts(outputs, catalogue)} a minute from ${joined(needs)}.`;
    })
    .join(" ");
}
