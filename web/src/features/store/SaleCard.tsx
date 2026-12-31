import { useEffect, useId, useRef, useState } from "react";
import { t } from "../../i18n";
import { request } from "../../net/api";
import { moment } from "../admin/moderation";
import { Outcome } from "../admin/Outcome";
import { useAction } from "../lobby/useAction";
import { cancelApi, type Right, type Sale, type Store } from "./store";
import {
  CANCELLED,
  cancelRefusals,
  cancelText,
  cannotCancelText,
  formatPrice,
  giftText,
  saleText,
} from "./words";

interface Props {
  sale: Sale;
  onChange: (store: Store) => void;
}

/** One purchase or subscription, and the way to cancel it. */
export function SaleCard({ sale, onChange }: Props) {
  const id = useId();
  const [asking, setAsking] = useState(false);
  const [done, setDone] = useState(false);
  const { busy, problem, run } = useAction(cancelRefusals(sale.seller));
  const cancel = () =>
    run(async () => {
      onChange(await request<Store>("POST", cancelApi(sale.id), {}));
      setAsking(false);
      setDone(true);
    });
  return (
    <li>
      <h4 id={id}>{sale.title}</h4>
      <p>{saleText(sale)}</p>
      {sale.gives.length > 0 && (
        <ul>
          {sale.gives.map((right) => (
            <li key={`${right.key} ${right.item}`}>
              {giftText(right)} <span className="hint">{rightText(right)}</span>
            </li>
          ))}
        </ul>
      )}
      <p className="hint">
        {t("store.withOrderedOn", {
          price: formatPrice(sale.price),
          seller: sale.seller,
          createdat: moment(sale.created_at),
        })}
      </p>
      {done && <Outcome text={CANCELLED} />}
      {sale.renews && !sale.can_cancel && <p>{cannotCancelText(sale.seller)}</p>}
      {sale.can_cancel && !asking && !done && (
        <button
          type="button"
          className="button quiet"
          aria-describedby={id}
          onClick={() => setAsking(true)}
        >
          {t("store.cancelTheSubscription")}
        </button>
      )}
      {sale.can_cancel && asking && (
        <Question
          text={cancelText(sale)}
          problem={problem}
          busy={busy}
          onYes={cancel}
          onNo={() => setAsking(false)}
        />
      )}
    </li>
  );
}

function rightText({ state, from, until }: Right): string {
  switch (state) {
    case "later":
      return t("store.from", { from: moment(from) });
    case "over":
      return t("store.over");
    default:
      return until ? t("store.until", { until: moment(until) }) : "";
  }
}

interface QuestionProps {
  text: string;
  problem: string;
  busy: boolean;
  onYes: () => void;
  onNo: () => void;
}

/** Asks once whether to cancel. It takes the focus, because the button that led here is gone. */
function Question({ text, problem, busy, onYes, onNo }: QuestionProps) {
  const id = useId();
  const box = useRef<HTMLFieldSetElement>(null);
  useEffect(() => box.current?.focus(), []);
  return (
    <fieldset className="notice" ref={box} tabIndex={-1} aria-describedby={id}>
      <legend>{t("store.cancelThisSubscription")}</legend>
      <p id={id}>{text}</p>
      <p role="alert">{problem}</p>
      <div className="row">
        <button type="button" className="button" disabled={busy} onClick={onYes}>
          {t("store.yesCancelIt")}
        </button>
        <button type="button" className="button quiet" disabled={busy} onClick={onNo}>
          {t("store.noKeepIt")}
        </button>
      </div>
    </fieldset>
  );
}
