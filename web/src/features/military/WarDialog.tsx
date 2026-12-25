import { type KeyboardEvent, useEffect, useId, useRef } from "react";
import type { EventBridge } from "../../game/bridge";
import type { View } from "../../net/view";
import { formatTicks } from "../technology/time";
import type { WarCosts } from "./catalogue";

const signed = (points: number) => (points < 0 ? `−${-points}` : `+${points}`);

/**
 * Asks before the player's nation declares war: on whom, with what cause and at what cost, or until when a
 * truce forbids it. The server decides whether it can be done.
 */
export function WarDialog({
  view,
  nation,
  name,
  costs,
  attacks,
  busy,
  problem,
  bridge,
  declare,
  close,
}: {
  view: View;
  /** The key and the name of the other nation. */
  nation: string;
  name: string;
  /** Undefined until the catalogue has loaded. */
  costs: WarCosts | undefined;
  /** The player ordered an attack, which follows once there is war. */
  attacks: boolean;
  /** The declaration is on its way. */
  busy: boolean;
  problem: string;
  bridge: EventBridge;
  declare: () => void;
  close: () => void;
}) {
  const id = useId();
  const safe = useRef<HTMLButtonElement>(null);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    safe.current?.focus();
    bridge.emit("inputEnabled", false);
    return () => {
      bridge.emit("inputEnabled", true);
      before?.focus();
    };
  }, [bridge]);
  const until = view.warfare?.truces.find((truce) => truce.nation === nation)?.untilTick ?? 0;
  const truce = until > view.tick;
  const cause = view.warfare?.causes.includes(nation) ?? false;

  const key = (event: KeyboardEvent) => {
    if (event.key === "Escape") {
      event.stopPropagation();
      close();
    } else if (event.key === "Tab") {
      // The focus stays in the dialog.
      const buttons = [...(box.current as HTMLDivElement).querySelectorAll("button")];
      const at = buttons.indexOf(document.activeElement as HTMLButtonElement);
      const next = (at + (event.shiftKey ? -1 : 1) + buttons.length) % buttons.length;
      event.preventDefault();
      buttons[next]?.focus();
    }
  };
  return (
    <div className="veil">
      <div
        ref={box}
        role="alertdialog"
        aria-modal="true"
        aria-labelledby={`${id}-title`}
        aria-describedby={`${id}-text`}
        className="dialog stack"
        onKeyDown={key}
      >
        <h2 id={`${id}-title`}>
          {truce ? `There is a truce with ${name}` : `Declare war on ${name}?`}
        </h2>
        <div id={`${id}-text`} className="stack">
          {truce ? (
            <p>
              Neither of you can declare war on the other for another{" "}
              {formatTicks(until - view.tick)}.
            </p>
          ) : (
            <>
              {attacks && <p>Your nation is at peace with {name}, so your units cannot attack.</p>}
              <p className={cause ? undefined : "blocked"}>
                {cause
                  ? "You have a cause for this war."
                  : "You have no cause for this war, which costs more."}
              </p>
              {costs && <Costs {...{ cause, costs, name }} />}
              <p>
                Trade between you closes, and all your treaties with {name} end as broken by you.
                {costs &&
                  ` If you have any, that costs ${signed(costs.reputationTreatyBroken)} reputation and ${signed(costs.relationTreatyBroken)} relation as well.`}{" "}
                Only a peace that both sign ends the war.
              </p>
              {attacks && <p>The attack follows as soon as the war has begun.</p>}
            </>
          )}
        </div>
        {problem && <p role="alert">{problem}</p>}
        <div className="row">
          <button ref={safe} type="button" className="button quiet" onClick={close}>
            {truce ? "Close" : "Stay at peace"}
          </button>
          {!truce && (
            <button
              type="button"
              className="button danger"
              aria-disabled={busy}
              onClick={() => busy || declare()}
            >
              {busy ? "Declaring war…" : "Declare war"}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

function Costs({ cause, costs, name }: { cause: boolean; costs: WarCosts; name: string }) {
  return (
    <dl className="facts">
      <dt>Relation with {name}</dt>
      <dd>{signed(cause ? costs.relation : costs.relationNoCause)}</dd>
      {!cause && (
        <>
          <dt>Your reputation</dt>
          <dd>{signed(costs.reputationNoCause)}</dd>
          <dt>Unrest in your provinces</dt>
          <dd>{signed(costs.unrestNoCause)}</dd>
        </>
      )}
    </dl>
  );
}
