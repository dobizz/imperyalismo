import { useEffect, useRef } from "react";
import {
  Connection,
  type CapitalMove as Move,
  type ProvinceEconomy,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { Economy } from "../../net/view";
import { type Catalogue, listAmounts } from "./catalogue";
import type { CapitalMove } from "./useCapitalMove";
import { describeWait, isStuck } from "./words";

/** Whether a province is the capital, and the order to move the capital to it. */
export function CapitalSection({
  province,
  economy,
  catalogue,
  move,
  occupied,
}: {
  province: ProvinceEconomy;
  economy: Economy;
  catalogue: Catalogue;
  move: CapitalMove;
  /** Whether another nation occupies the province. */
  occupied: boolean;
}) {
  const { province: key, connection, capitalMove } = province;
  const heading = useRef<HTMLHeadingElement>(null);
  // The button with the focus gives way to another, or to none. Then the focus goes to the heading.
  const inside = useRef(false);
  useEffect(() => {
    if (inside.current && document.activeElement === document.body) {
      inside.current = false;
      heading.current?.focus();
    }
  });
  const target = [...economy.provinces.values()].find((other) => other.capitalMove)?.province;
  return (
    <section
      aria-label="Capital"
      onFocus={() => {
        inside.current = true;
      }}
      onBlur={() => {
        inside.current = false;
      }}
    >
      <h3 ref={heading} tabIndex={-1}>
        Capital
      </h3>
      {connection === Connection.CAPITAL && <p>This is the capital of your nation.</p>}
      {target !== undefined && target !== key && (
        <p>The capital is moving to {catalogue.province(target)}.</p>
      )}
      {capitalMove && <Progress of={capitalMove} catalogue={catalogue} move={move} />}
      {connection !== Connection.CAPITAL && target === undefined && occupied && (
        <p>The capital cannot move here while another nation occupies the province.</p>
      )}
      {connection !== Connection.CAPITAL && target === undefined && !occupied && (
        <>
          <p>
            Your capital can move here. Goods, distances and administrative load then count from
            here, and the old capital is a province like any other.
            {catalogue.capitalMoveCost.length > 0 &&
              ` It costs ${listAmounts(catalogue.capitalMoveCost, catalogue)} and takes ${duration(catalogue.capitalMoveMinutes)}.`}
          </p>
          <div className="row">
            <button
              type="button"
              className="button quiet"
              aria-disabled={move.ordering !== undefined}
              onClick={() => move.start(key)}
            >
              Move the capital here
            </button>
            {move.ordering === key && <span className="hint">Sent…</span>}
          </div>
        </>
      )}
    </section>
  );
}

function Progress({
  of: { done, needed, wait, missing },
  catalogue,
  move,
}: {
  of: Move;
  catalogue: Catalogue;
  move: CapitalMove;
}) {
  return (
    <>
      <p>
        The capital is moving here: {done} of {needed} min done.{" "}
        <span className={isStuck(wait) ? "blocked" : undefined}>
          {describeWait(wait, missing, catalogue)}
        </span>
      </p>
      <progress value={done} max={needed} aria-label="Progress of the move" />
      <div className="row">
        <button
          type="button"
          className="button danger"
          aria-disabled={move.cancelling}
          onClick={move.cancel}
        >
          Cancel the move
        </button>
        {move.cancelling && <span className="hint">Cancelling…</span>}
      </div>
      <p className="hint">
        If you cancel it, or lose the province, you get back the part of its cost for the work that
        is not done.
      </p>
    </>
  );
}

function duration(minutes: number): string {
  const [count, unit] = minutes % 60 === 0 ? [minutes / 60, "hour"] : [minutes, "minute"];
  return `${count} ${unit}${count === 1 ? "" : "s"}`;
}
