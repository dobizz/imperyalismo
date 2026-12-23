import { useEffect, useRef } from "react";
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
      aria-label="Prospecting"
      onFocus={() => {
        inside.current = true;
      }}
      onBlur={() => {
        inside.current = false;
      }}
    >
      <h3 ref={heading} tabIndex={-1}>
        Prospecting
      </h3>
      {!survey && (
        <>
          <p>
            The province has not been surveyed. A survey finds its minerals, for your nation alone.
            {catalogue.surveyCost.length > 0 &&
              ` It costs ${listAmounts(catalogue.surveyCost, catalogue)} and takes ${minutes(catalogue.surveyMinutes)}.`}
          </p>
          <div className="row">
            <button
              type="button"
              className="button quiet"
              aria-disabled={ordering}
              onClick={order("prospectProvince")}
            >
              Survey the province
            </button>
            {ordering && <span className="hint">Sent…</span>}
          </div>
        </>
      )}
      {survey && !survey.finished && (
        <>
          <p>
            {survey.done} of {survey.needed} min done.{" "}
            <span className={isStuck(survey.wait) ? "blocked" : undefined}>
              {describeWait(survey.wait, survey.missing, catalogue)}
            </span>
          </p>
          <progress value={survey.done} max={survey.needed} aria-label="Progress of the survey" />
          <div className="row">
            <button
              type="button"
              className="button danger"
              aria-disabled={cancelling}
              onClick={order("cancelProspecting")}
            >
              Cancel survey
            </button>
            {cancelling && <span className="hint">Cancelling…</span>}
          </div>
          <p className="hint">
            If you cancel it, you get back the part of its cost for the work that is not done.
          </p>
        </>
      )}
      {survey?.finished && (
        <p>
          The province has been surveyed.
          {!deposits.some(({ underground }) => underground) && " The survey found no minerals."}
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
        <h4>Known deposits</h4>
        <ul className="entries">
          {deposits.map(({ good, column, row, used }) => (
            <li key={`${column} ${row}`}>
              <strong>{catalogue.good(good)}</strong>: {used ? "in use" : "not in use"}.{" "}
              <span className="hint">
                Column {column}, row {row}
              </span>
            </li>
          ))}
        </ul>
      </>
    )
  );
}

const minutes = (count: number) => `${count} ${count === 1 ? "minute" : "minutes"}`;
