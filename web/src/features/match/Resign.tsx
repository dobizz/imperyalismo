import {
  type KeyboardEvent,
  useEffect,
  useId,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import type { EventBridge } from "../../game/bridge";
import type { MatchStore } from "../../net/matchStore";
import { useOrders } from "../economy/useOrders";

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
          name={nationName(nation)}
          busy={orders.pending("resign").length > 0}
          problem={orders.problem}
          resign={() => orders.send({ case: "resign", value: {} })}
        />
      )}
    </>
  );
}

function Question({
  name,
  busy,
  problem,
  bridge,
  resign,
  close,
}: {
  name: string;
  busy: boolean;
  problem: string;
  bridge: EventBridge;
  resign: () => void;
  close: () => void;
}) {
  const id = useId();
  const safe = useRef<HTMLButtonElement>(null);
  const sure = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    safe.current?.focus();
    bridge.emit("inputEnabled", false);
    return () => {
      bridge.emit("inputEnabled", true);
      before?.focus();
    };
  }, [bridge]);
  const key = (event: KeyboardEvent) => {
    if (event.key === "Escape") {
      event.stopPropagation();
      close();
    } else if (event.key === "Tab") {
      // The focus stays in the dialog, which has two buttons.
      event.preventDefault();
      (document.activeElement === safe.current ? sure : safe).current?.focus();
    }
  };
  return (
    <div className="veil">
      <div
        role="alertdialog"
        aria-modal="true"
        aria-labelledby={`${id}-title`}
        aria-describedby={`${id}-text`}
        className="dialog stack"
        onKeyDown={key}
      >
        <h2 id={`${id}-title`}>Give up the match?</h2>
        <div id={`${id}-text`} className="stack">
          <p>
            You lose at once. {name} becomes a minor nation that no player leads, its army is
            dismissed and its treaties end.
          </p>
          <p className="blocked">
            Nothing brings it back, and you can never join this match again.
          </p>
        </div>
        {problem && <p role="alert">{problem}</p>}
        <div className="row">
          <button ref={safe} type="button" className="button quiet" onClick={close}>
            Keep playing
          </button>
          <button
            ref={sure}
            type="button"
            className="button danger"
            aria-disabled={busy}
            onClick={() => busy || resign()}
          >
            {busy ? "Resigning…" : "Yes, resign"}
          </button>
        </div>
      </div>
    </div>
  );
}
