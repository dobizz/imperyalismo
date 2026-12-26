import { useState, useSyncExternalStore } from "react";
import type { EventBridge } from "../../game/bridge";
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
      <button type="button" className="button quiet" onClick={() => setAsking(true)}>
        Resign…
      </button>
      {asking && (
        <Question
          {...{ bridge, close }}
          title="Give up the match?"
          yes="Yes, resign"
          doing="Resigning…"
          busy={orders.pending("resign").length > 0}
          problem={orders.problem}
          onYes={() => orders.send({ case: "resign", value: {} })}
        >
          <p>
            You lose at once. {nationName(nation)} becomes a minor nation that no player leads, its
            army is dismissed and its treaties end.
          </p>
          <p className="blocked">
            Nothing brings it back, and you can never join this match again.
          </p>
        </Question>
      )}
    </>
  );
}
