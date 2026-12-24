import { useState } from "react";
import type { Intention, MatchStore } from "../../net/matchStore";
import { useOrders } from "../economy/useOrders";
import { type Draft, EMPTY_DRAFT } from "./offers";
import { describeLostOffer, describeMarketProblem } from "./words";

type Post = Extract<Intention, { case: "postOffer" }>["value"];
export type Page = "Offers" | "Your offers" | "New offer" | "Prices";

/**
 * What the player does on the market. It outlives the panel, so that closing that in the middle of a
 * change loses neither the second step nor what the player entered.
 */
export function useTrading(store: MatchStore) {
  const orders = useOrders(store);
  const [draft, setDraft] = useState(EMPTY_DRAFT);
  const [page, setPage] = useState<Page>("Offers");

  /** Posts the draft. If it replaces an offer, that is cancelled first. */
  async function submit(terms: Post) {
    let sent = draft;
    const old = draft.editing;
    if (old) {
      if (!(await cancel(old.id))) {
        return;
      }
      // From now on this is a new offer, also if it is refused. The player may have typed meanwhile.
      const posted = { ...draft, editing: undefined };
      setDraft((now) => (now === draft ? posted : { ...now, editing: undefined }));
      sent = posted;
    }
    const post: Intention = { case: "postOffer", value: terms };
    if (await orders.send(post, old ? describeLostOffer : describeMarketProblem)) {
      setDraft((now) => (now === sent ? EMPTY_DRAFT : now));
      setPage((now) => (now === "New offer" ? "Your offers" : now));
    }
  }

  function cancel(offer: bigint) {
    return orders.send({ case: "cancelOffer", value: { offer } }, describeMarketProblem);
  }

  return {
    draft,
    setDraft,
    page,
    setPage,
    /** Opens the form with something in it. */
    start(next: Draft) {
      orders.forget();
      setDraft(next);
      setPage("New offer");
    },
    submit,
    cancel,
    posting: orders.pending("postOffer"),
    cancelling: orders.pending("cancelOffer").map(({ offer }) => offer),
    problem: orders.problem,
    forget: orders.forget,
  };
}

export type Trading = ReturnType<typeof useTrading>;
