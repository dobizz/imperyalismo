import { type KeyboardEvent, useEffect, useId, useRef } from "react";
import type { EventBridge } from "../../game/bridge";
import { PactKind } from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";
import { formatTicks } from "../technology/time";
import { noticeOwed, type WarNoticeTerms } from "../units/orders";
import type { WarCosts } from "./catalogue";

const signed = (points: number) => (points < 0 ? `−${-points}` : `+${points}`);

/**
 * Asks before the player's nation declares war: on whom, with what cause and at what cost, or until when a
 * truce forbids it. With a pact between the two it says that this only gives notice, and until when. The server decides whether it can be done.
 */
export function WarDialog({
  view,
  nation,
  nationName,
  costs,
  attacks,
  busy,
  problem,
  bridge,
  declare,
  close,
}: {
  view: View;
  /** The key of the other nation. */
  nation: string;
  nationName: (key: string) => string;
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
  const name = nationName(nation);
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
  const given = view.obligations?.notices.find((one) => one.given && one.nation === nation);
  const notice = noticeOwed(view, nation);
  const protector = view.vassals.get(nation)?.overlord ?? "";
  const vassalage =
    protector === view.nation
      ? "your vassal"
      : view.vassals.get(view.nation)?.overlord === nation
        ? "your overlord"
        : "";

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
  const settled = truce || given !== undefined;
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
          {truce
            ? `There is a truce with ${name}`
            : given
              ? `You have given ${name} notice of war`
              : notice
                ? `Give ${name} notice of war?`
                : `Declare war on ${name}?`}
        </h2>
        <div id={`${id}-text`} className="stack">
          {truce ? (
            <p>
              Neither of you can declare war on the other for another{" "}
              {formatTicks(until - view.tick)}.
            </p>
          ) : given ? (
            <p>
              The war starts by itself in {formatTicks(given.startTick - view.tick)}. You cannot
              take the notice back. It lapses if the two of you sign a pact before then.
            </p>
          ) : (
            <>
              {attacks && <p>Your nation is at peace with {name}, so your units cannot attack.</p>}
              {notice && <Notice {...{ notice, costs, name, vassalage }} />}
              {protector && protector !== view.nation && (
                <p className="blocked">
                  {name} is the vassal of {nationName(protector)}, who is called to protect it.
                </p>
              )}
              <p className={cause ? undefined : "blocked"}>
                {cause
                  ? "You have a cause for this war."
                  : "You have no cause for this war, which costs more."}
                {notice && " What counts is whether you have one when the war starts."}
              </p>
              {costs && <Costs {...{ cause, costs, name }} />}
              <p>
                {notice ? "Once there is war, trade" : "Trade"} between you closes, and all your{" "}
                {notice ? "other " : ""}treaties with {name} end as broken by you.
                {costs && ` If you have any, that costs ${broken(costs)} as well.`} Only a peace
                that both sign ends the war.
              </p>
              {attacks && (
                <p>
                  {notice
                    ? "The attack does not follow by itself. Order it again once there is war."
                    : "The attack follows as soon as the war has begun."}
                </p>
              )}
            </>
          )}
        </div>
        {problem && <p role="alert">{problem}</p>}
        <div className="row">
          <button ref={safe} type="button" className="button quiet" onClick={close}>
            {settled ? "Close" : "Stay at peace"}
          </button>
          {!settled && (
            <button
              type="button"
              className="button danger"
              aria-disabled={busy}
              onClick={() => busy || declare()}
            >
              {notice
                ? busy
                  ? "Giving notice…"
                  : "Give notice"
                : busy
                  ? "Declaring war…"
                  : "Declare war"}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

const broken = (costs: WarCosts) =>
  `${signed(costs.reputationTreatyBroken)} reputation and ${signed(costs.relationTreatyBroken)} relation`;

const PACTS: Readonly<Record<PactKind, string>> = {
  [PactKind.UNSPECIFIED]: "",
  [PactKind.NON_AGGRESSION]: "a non-aggression pact",
  [PactKind.DEFENSIVE]: "a defensive pact",
  [PactKind.ALLIANCE]: "an alliance",
};

/** Says that a declaration only gives notice, why, and what it does at once. */
function Notice({
  notice: { kind, ticks },
  costs,
  name,
  vassalage,
}: {
  notice: WarNoticeTerms;
  costs: WarCosts | undefined;
  name: string;
  /** What the other nation is to the player's in a vassalage, or empty. */
  vassalage: string;
}) {
  const breaks = vassalage || kind > PactKind.NON_AGGRESSION;
  return (
    <>
      <p>
        {vassalage
          ? `${name} is ${vassalage}`
          : kind === PactKind.UNSPECIFIED
            ? `You left a pact with ${name} a short while ago`
            : `You have ${PACTS[kind]} with ${name}`}
        , so this only gives notice: the war starts by itself in {formatTicks(ticks)}. You cannot
        take the notice back.
      </p>
      {kind === PactKind.NON_AGGRESSION && !breaks && <p>The pact ends at once, without blame.</p>}
      {breaks && (
        <p className="blocked">
          The notice breaks {vassalage ? "the vassalage" : "that treaty"} at once
          {costs && `, which costs ${broken(costs)}`}.
        </p>
      )}
    </>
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
