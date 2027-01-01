import { useState, useSyncExternalStore } from "react";
import { subscribe } from "../../app/usePath";
import { t } from "../../i18n";
import { Rich } from "../../i18n/Rich";
import { request } from "../../net/api";
import { leave } from "../../net/leave";
import { moment } from "../admin/moderation";
import { explain, isRefusal } from "../lobby/lobby";
import { PageHeading } from "../lobby/PageHeading";
import { useAction } from "../lobby/useAction";
import { Purchases } from "./OwnPurchases";
import { CHECKOUTS, type Offer, type Right, type Sale, type Store } from "./store";
import { useStore } from "./useStore";
import {
  BEFORE_PAYING,
  buyRefusals,
  buyText,
  CLOSED,
  COMPARISON,
  gifts,
  giftText,
  obstacleText,
  PROMISE,
  priceText,
  STORE_TITLE,
  saleText,
  termsText,
  UNKNOWN_SALE,
} from "./words";

/**
 * Which sale the player comes back from the payment page for. Anybody can write this address, so it only says what to show.
 * What became of the sale comes from the server, which hears it from the provider. The address also has a `result`, which
 * nothing reads.
 */
const useReturned = () =>
  useSyncExternalStore(subscribe, () => new URLSearchParams(location.search).get("checkout"));

/** What is for sale, what the player has, and the way to cancel. */
export function StoreScreen() {
  const returned = useReturned();
  const [waiting, setWaiting] = useState(false);
  const { data, error, update } = useStore(waiting);
  const sale = data?.sales.find(({ id }) => id === returned);
  // Decided from the answer, so that the next pause fits it.
  const expected = returned !== null && (sale?.status === "open" || sale?.status === "pending");
  if (expected !== waiting) {
    setWaiting(expected);
  }
  return (
    <>
      <PageHeading>{STORE_TITLE}</PageHeading>
      <p>{PROMISE}</p>
      {!data && !error && <p role="status">{t("store.loadingTheStore")}</p>}
      {error !== undefined && (
        <p role="alert">
          {isRefusal(error) ? explain(error) : t("store.theGameServerCannotBeReached")}
        </p>
      )}
      {data && returned !== null && <Returned sale={sale} />}
      {data && <Account has={data.has} />}
      {data && <Purchases sales={data.sales} onChange={update} />}
      <Comparison />
      {data && <Offers store={data} />}
    </>
  );
}

/** What became of the payment from which the player comes back. */
function Returned({ sale }: { sale: Sale | undefined }) {
  return (
    <section className="notice" aria-labelledby="returned">
      <h3 id="returned">
        {sale ? t("store.yourOrder", { title: sale.title }) : t("store.unknownOrder")}
      </h3>
      <p role="status">{sale ? saleText(sale) : UNKNOWN_SALE}</p>
    </section>
  );
}

function Account({ has }: { has: Right[] }) {
  return (
    <section aria-labelledby="account">
      <h3 id="account">{t("store.yourAccount")}</h3>
      {has.length === 0 ? (
        <p>{t("store.youHaveAFreeAccount")}</p>
      ) : (
        <>
          <p>{t("store.besidesAllThatIsFreeYou")}</p>
          <ul>
            {has.map((right) => (
              <li key={`${right.key} ${right.item}`}>
                {giftText(right)}
                {right.until && (
                  <span className="hint"> {t("store.until", { until: moment(right.until) })}</span>
                )}
              </li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}

function Comparison() {
  return (
    <section aria-labelledby="compare">
      <h3 id="compare">{t("store.freeAndPremium")}</h3>
      <table className="compare">
        <thead>
          <tr>
            <td />
            <th scope="col">{t("store.free")}</th>
            <th scope="col">{t("store.premium")}</th>
          </tr>
        </thead>
        <tbody>
          {COMPARISON.map(([subject, free, premium]) => (
            <tr key={subject}>
              <th scope="row">{t(subject)}</th>
              <td>{free}</td>
              <td>{premium}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}

function Offers({ store: { open, products } }: { store: Store }) {
  if (!open || products.length === 0) {
    return <p className="notice">{open ? t("store.nothingIsForSaleAtThe") : CLOSED}</p>;
  }
  return (
    <>
      <section aria-labelledby="offers">
        <h3 id="offers">{t("store.forSale")}</h3>
        <ul className="cards">
          {products.map((offer) => (
            <OfferCard key={offer.key} offer={offer} />
          ))}
        </ul>
      </section>
      <section aria-labelledby="before">
        <h3 id="before">{t("store.beforeYouPay")}</h3>
        <ul>
          {BEFORE_PAYING.map(({ key, text }) => (
            <li key={key}>{text}</li>
          ))}
        </ul>
      </section>
    </>
  );
}

function OfferCard({ offer }: { offer: Offer }) {
  const { busy, problem, run } = useAction(buyRefusals);
  const buy = (provider: string) =>
    run(async () => {
      const { url } = await request<{ url: string }>("POST", CHECKOUTS, {
        product: offer.key,
        provider,
      });
      leave(url);
    });
  return (
    <li>
      <h4>{offer.title}</h4>
      <p>
        <Rich
          text="store.priceWithTax"
          values={{ price: <span className="amount">{priceText(offer)}</span> }}
        />
      </p>
      <ul>
        {gifts(offer.gives).map(({ key, text }) => (
          <li key={key}>{text}</li>
        ))}
      </ul>
      <p>{termsText(offer)}</p>
      {offer.obstacle ? (
        <p>
          <strong>{obstacleText(offer)}</strong>
        </p>
      ) : (
        <div className="row">
          {offer.sellers.map(({ key, title }) => (
            <button
              key={key}
              type="button"
              className="button"
              disabled={busy}
              onClick={() => buy(key)}
            >
              {buyText(offer, title)}
            </button>
          ))}
        </div>
      )}
      <p role="alert">{problem}</p>
    </li>
  );
}
