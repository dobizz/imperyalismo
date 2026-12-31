import { useEffect, useRef } from "react";
import { t } from "../../i18n";
import { Rich } from "../../i18n/Rich";
import type { ProvinceDeposit, ProvinceEconomy } from "../../net/gen/imperyalismo/v1/server_pb";
import { type Catalogue, listAmounts } from "./catalogue";
import type { Orders } from "./useOrders";
import { describeWait, isStuck } from "./words";

/** The survey of a province, which finds its minerals for this nation alone, and its deposits. */
export function ProspectingSection({
  province,
  catalogue,
  orders,
}: {
  province: ProvinceEconomy;
  catalogue: Catalogue;
  orders: Orders;
}) {
  const { province: key, survey, deposits } = province;
  const heading = useRef<HTMLHeadingElement>(null);
  // The button with the focus gives way to another, or to none. Then the focus goes to the heading.
  const inside = useRef(false);
  useEffect(() => {
    if (inside.current && document.activeElement === document.body) {
      inside.current = false;
      heading.current?.focus();
    }
  });
  const sent = (kind: "prospectProvince" | "cancelProspecting") =>
    orders.pending(kind).some((order) => order.province === key);
  const ordering = sent("prospectProvince");
  const cancelling = sent("cancelProspecting");
  // A button that is disabled loses the focus, so while an order is under way it only does nothing.
  const order = (kind: "prospectProvince" | "cancelProspecting") => () =>
    ordering || cancelling || orders.send({ case: kind, value: { province: key } });
  return (
    <section
      aria-label={t("economy.prospecting")}
      onFocus={() => {
        inside.current = true;
      }}
      onBlur={() => {
        inside.current = false;
      }}
    >
      <h3 ref={heading} tabIndex={-1}>
        {t("economy.prospecting")}
      </h3>
      {!survey && (
        <>
          <p>
            {t("economy.theProvinceHasNotBeenSurveyed")}{" "}
            {catalogue.surveyCost.length > 0 &&
              t("economy.itCostsAndTakes", {
                cost: listAmounts(catalogue.surveyCost, catalogue),
                time: minutes(catalogue.surveyMinutes),
              })}
          </p>
          <div className="row">
            <button
              type="button"
              className="button quiet"
              aria-disabled={ordering}
              onClick={order("prospectProvince")}
            >
              {t("economy.surveyTheProvince")}
            </button>
            {ordering && <span className="hint">{t("economy.sent")}</span>}
          </div>
        </>
      )}
      {survey && !survey.finished && (
        <>
          <p>
            {t("economy.ofMinDone", { done: survey.done, needed: survey.needed })}{" "}
            <span className={isStuck(survey.wait) ? "blocked" : undefined}>
              {describeWait(survey.wait, survey.missing, catalogue)}
            </span>
          </p>
          <progress
            value={survey.done}
            max={survey.needed}
            aria-label={t("economy.progressOfTheSurvey")}
          />
          <div className="row">
            <button
              type="button"
              className="button danger"
              aria-disabled={cancelling}
              onClick={order("cancelProspecting")}
            >
              {t("economy.cancelSurvey")}
            </button>
            {cancelling && <span className="hint">{t("economy.cancelling")}</span>}
          </div>
          <p className="hint">{t("economy.ifYouCancelItYouGet")}</p>
        </>
      )}
      {survey?.finished && (
        <p>
          {t("economy.theProvinceHasBeenSurveyed")}{" "}
          {!deposits.some(({ underground }) => underground) &&
            t("economy.theSurveyFoundNoMinerals")}
        </p>
      )}
      <Deposits deposits={deposits} catalogue={catalogue} />
    </section>
  );
}

function Deposits({
  deposits,
  catalogue,
}: {
  deposits: readonly ProvinceDeposit[];
  catalogue: Catalogue;
}) {
  return (
    deposits.length > 0 && (
      <>
        <h4>{t("economy.knownDeposits")}</h4>
        <ul className="entries">
          {deposits.map(({ good, column, row, used }) => (
            <li key={`${column} ${row}`}>
              <Rich
                text="economy.deposit"
                values={{
                  good: <strong>{catalogue.good(good)}</strong>,
                  use: used ? t("economy.inUse") : t("economy.notInUse"),
                }}
              />{" "}
              <span className="hint">{t("economy.columnRow", { column, row })}</span>
            </li>
          ))}
        </ul>
      </>
    )
  );
}

const minutes = (count: number) => t("economy.minutes", { count });
