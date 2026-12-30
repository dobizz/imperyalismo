import { useEffect, useRef } from "react";
import { t } from "../../i18n";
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
      aria-label={t("economy.capital")}
      onFocus={() => {
        inside.current = true;
      }}
      onBlur={() => {
        inside.current = false;
      }}
    >
      <h3 ref={heading} tabIndex={-1}>
        {t("economy.capital")}
      </h3>
      {connection === Connection.CAPITAL && <p>{t("economy.thisIsTheCapitalOfYour")}</p>}
      {target !== undefined && target !== key && (
        <p>{t("economy.theCapitalIsMovingTo", { target: catalogue.province(target) })}</p>
      )}
      {capitalMove && <Progress of={capitalMove} catalogue={catalogue} move={move} />}
      {connection !== Connection.CAPITAL && target === undefined && occupied && (
        <p>{t("economy.theCapitalCannotMoveHereWhile")}</p>
      )}
      {connection !== Connection.CAPITAL && target === undefined && !occupied && (
        <>
          <p>
            {t("economy.yourCapitalCanMoveHereGoods")}{" "}
            {catalogue.capitalMoveCost.length > 0 &&
              t("economy.itCostsAndTakes", {
                cost: listAmounts(catalogue.capitalMoveCost, catalogue),
                time: duration(catalogue.capitalMoveMinutes),
              })}
          </p>
          <div className="row">
            <button
              type="button"
              className="button quiet"
              aria-disabled={move.ordering !== undefined}
              onClick={() => move.start(key)}
            >
              {t("economy.moveTheCapitalHere")}
            </button>
            {move.ordering === key && <span className="hint">{t("economy.sent")}</span>}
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
        {t("economy.theCapitalIsMovingHereOf", { done, needed })}{" "}
        <span className={isStuck(wait) ? "blocked" : undefined}>
          {describeWait(wait, missing, catalogue)}
        </span>
      </p>
      <progress value={done} max={needed} aria-label={t("economy.progressOfTheMove")} />
      <div className="row">
        <button
          type="button"
          className="button danger"
          aria-disabled={move.cancelling}
          onClick={move.cancel}
        >
          {t("economy.cancelTheMove")}
        </button>
        {move.cancelling && <span className="hint">{t("economy.cancelling")}</span>}
      </div>
      <p className="hint">{t("economy.ifYouCancelItOrLose")}</p>
    </>
  );
}

function duration(minutes: number): string {
  return minutes % 60 === 0
    ? t("economy.hours", { count: minutes / 60 })
    : t("economy.minutes", { count: minutes });
}
