import { useState, useSyncExternalStore } from "react";
import type { EventBridge } from "../../game/bridge";
import { t } from "../../i18n";
import type { MatchStore } from "../../net/matchStore";
import { useOrders } from "../economy/useOrders";
import { Question } from "./Question";

/** A button to give up the match, which asks first. */
export function Resign({
  store,
  bridge,
  nationName,
}: {
  store: MatchStore;
  bridge: EventBridge;
  nationName: (key: string) => string;
}) {
  const nation = useSyncExternalStore(store.subscribe, () => store.getState().view?.nation);
  const orders = useOrders(store);
  const [asking, setAsking] = useState(false);
  if (!nation) {
    return null;
  }
  const close = () => {
    orders.forget();
    setAsking(false);
  };
  return (
    <>
      <button
        type="button"
        className="button quiet"
        aria-haspopup="dialog"
        onClick={() => setAsking(true)}
      >
        {t("match.resign")}
      </button>
      {asking && (
        <Question
          {...{ bridge, close }}
          title={t("match.giveUpTheMatch")}
          yes={t("match.yesResign")}
          doing={t("match.resigning")}
          busy={orders.pending("resign").length > 0}
          problem={orders.problem}
          onYes={() => orders.send({ case: "resign", value: {} })}
        >
          <p>{t("match.youLoseAtOnceBecomesA", { nation: nationName(nation) })}</p>
          <p className="blocked">{t("match.nothingBringsItBackAndYou")}</p>
        </Question>
      )}
    </>
  );
}
