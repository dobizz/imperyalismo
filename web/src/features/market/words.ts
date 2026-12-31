/** Says in plain words what became of an order to the market. */

import { t } from "../../i18n";
import { CommandResultCode } from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome, Intention } from "../../net/matchStore";
import { describeProblem } from "../economy/words";

const REFUSALS: Partial<Record<string, Partial<Record<CommandResultCode, string>>>> = {
  postOffer: {
    [CommandResultCode.NOT_ABLE]: t("market.theOfferWasNotPostedYour"),
    [CommandResultCode.INVALID_TARGET]: t("market.theOfferWasNotPostedA"),
    [CommandResultCode.MALFORMED]: t("market.theOfferWasNotPostedThe"),
  },
  cancelOffer: {
    [CommandResultCode.INVALID_TARGET]: t("market.theOfferIsGoneAlreadyIt"),
  },
  setTariff: {
    [CommandResultCode.MALFORMED]: t("market.theTariffWasNotChangedThe"),
    [CommandResultCode.INVALID_TARGET]: t("market.theTariffWasNotChangedThat"),
  },
  setEmbargo: {
    [CommandResultCode.NOT_ABLE]: t("market.tradeWasNotChangedItIs"),
    [CommandResultCode.INVALID_TARGET]: t("market.tradeWasNotChangedThatNation"),
  },
};

export function describeMarketProblem(intention: Intention, outcome: CommandOutcome): string {
  const known = outcome.status === "rejected" && REFUSALS[intention.case ?? ""]?.[outcome.code];
  return known || describeProblem(intention, outcome);
}

/** The same for the second step of a change, when the old offer is cancelled already. */
export function describeLostOffer(intention: Intention, outcome: CommandOutcome): string {
  const problem = describeMarketProblem(intention, outcome);
  return problem && t("market.yourOldOfferIsGoneIt", { problem });
}
