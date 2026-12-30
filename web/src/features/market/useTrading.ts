import { useState } from "react";
import { t } from "../../i18n";
import type { Intention, MatchStore } from "../../net/matchStore";
import { useOrders } from "../economy/useOrders";
import { type Draft, EMPTY_DRAFT } from "./offers";
import { describeLostOffer, describeMarketProblem } from "./words";

type Post = Extract<Intention, { case: "postOffer" }>["value"];
/** The pages of the market by their names, which the panel shows and the guide of the tutorial points at. */
export type Page = string;

/**
 * What the player does on the market. It outlives the panel, so that closing that in the middle of a
 * change loses neither the second step nor what the player entered.
 */
export function useTrading(store: MatchStore) {
  const orders = useOrders(store);
  const [draft, setDraft] = useState(EMPTY_DRAFT);
  const [page, setPage] = useState<Page>(t("market.offers"));
  /** What the player has typed as the new tariff for each partner. */
  const [rates, setRates] = useState<Readonly<Record<string, string>>>({});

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
      setPage((now) => (now === t("market.newOffer") ? t("market.yourOffers") : now));
    }
  }

  function cancel(offer: bigint) {
    return orders.send({ case: "cancelOffer", value: { offer } }, describeMarketProblem);
  }

  /** Sets the tariff for a partner, or goes back to the usual one without a percentage. */
  async function setTariff(nation: string, percent?: number) {
    const sent = rates[nation];
    const value = percent === undefined ? { nation } : { nation, percent };
    if (await orders.send({ case: "setTariff", value }, describeMarketProblem)) {
      setRates((now) => (now[nation] === sent ? { ...now, [nation]: "" } : now));
    }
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
      setPage(t("market.newOffer"));
    },
    submit,
    cancel,
    rates,
    setRate: (nation: string, text: string) => setRates((now) => ({ ...now, [nation]: text })),
    setTariff,
    setEmbargo: (nation: string, closed: boolean) =>
      orders.send({ case: "setEmbargo", value: { nation, closed } }, describeMarketProblem),
    settingTariff: orders.pending("setTariff").map(({ nation }) => nation),
    settingEmbargo: orders.pending("setEmbargo").map(({ nation }) => nation),
    posting: orders.pending("postOffer"),
    cancelling: orders.pending("cancelOffer").map(({ offer }) => offer),
    problem: orders.problem,
    forget: orders.forget,
  };
}

export type Trading = ReturnType<typeof useTrading>;
