/** Says in plain words what became of an order to the market. */
import { CommandResultCode } from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome, Intention } from "../../net/matchStore";
import { describeProblem } from "../economy/words";

const REFUSALS: Partial<Record<string, Partial<Record<CommandResultCode, string>>>> = {
  postOffer: {
    [CommandResultCode.NOT_ABLE]:
      "The offer was not posted. Your nation lacks the goods or the money for it, has too many open offers or, for an offer to buy, has a debt.",
    [CommandResultCode.INVALID_TARGET]:
      "The offer was not posted. A nation that you chose is not a partner in this match.",
    [CommandResultCode.MALFORMED]:
      "The offer was not posted. The market does not take such a quantity or price. It may be too large.",
  },
  cancelOffer: {
    [CommandResultCode.INVALID_TARGET]:
      "The offer is gone already. It was traded in full or cancelled.",
  },
  setTariff: {
    [CommandResultCode.MALFORMED]:
      "The tariff was not changed. The market does not take such a percentage.",
    [CommandResultCode.INVALID_TARGET]:
      "The tariff was not changed. That nation is not a partner in this match.",
  },
  setEmbargo: {
    [CommandResultCode.NOT_ABLE]:
      "Trade was not changed. It is too soon after your last change for this nation.",
    [CommandResultCode.INVALID_TARGET]:
      "Trade was not changed. That nation is not a partner in this match.",
  },
};

export function describeMarketProblem(intention: Intention, outcome: CommandOutcome): string {
  const known = outcome.status === "rejected" && REFUSALS[intention.case ?? ""]?.[outcome.code];
  return known || describeProblem(intention, outcome);
}

/** The same for the second step of a change, when the old offer is cancelled already. */
export function describeLostOffer(intention: Intention, outcome: CommandOutcome): string {
  const problem = describeMarketProblem(intention, outcome);
  return (
    problem &&
    `Your old offer is gone: it was cancelled for the change. ${problem} What you entered is still in the form.`
  );
}
