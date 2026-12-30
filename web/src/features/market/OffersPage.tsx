import { useId, useState } from "react";
import { compareTexts, t } from "../../i18n";
import { OfferSide } from "../../net/gen/imperyalismo/v1/server_pb";
import { formatAmount } from "../economy/amounts";
import { joined } from "../economy/catalogue";
import { type Deal, dealsFor, describeEmbargo, EMPTY_DRAFT, toText } from "./offers";
import { GoodSelect, type PageProps } from "./shared";

/** The offers of other nations, by good and side, with the best for the player first. */
export function OffersPage({
  market,
  catalogue,
  nationName,
  goods,
  trading,
  good,
  setGood,
}: PageProps & { good: string; setGood: (good: string) => void }) {
  const id = useId();
  const [partner, setPartner] = useState("");
  const partners = [...market.partners.values()].sort((a, b) =>
    compareTexts(nationName(a.nation), nationName(b.nation)),
  );
  const chosen = market.partners.get(partner);
  const closed = partners.filter(
    (other) => describeEmbargo(other) && (!chosen || other === chosen),
  );
  const groups = goods
    .filter((key) => !good || key === good)
    .flatMap((key) =>
      [OfferSide.SELL, OfferSide.BUY].map((side) => ({
        key,
        side,
        deals: dealsFor(market, key, side, partner),
      })),
    )
    .filter(({ deals }) => deals.length > 0);
  /** Opens the form with the offer that would take this one. */
  const take = (side: OfferSide, { offer, price }: Deal) =>
    trading.start({
      ...EMPTY_DRAFT,
      side: side === OfferSide.SELL ? OfferSide.BUY : OfferSide.SELL,
      good: offer.good,
      quantity: toText(offer.quantity),
      price: toText(price),
    });
  return (
    <>
      <div className="filters">
        <GoodSelect {...{ goods, catalogue, good, setGood }} none={t("market.allGoods")} />
        <div>
          <label htmlFor={id}>{t("market.partner")}</label>
          <select id={id} value={partner} onChange={(event) => setPartner(event.target.value)}>
            <option value="">{t("market.allNations")}</option>
            {partners.map(({ nation }) => (
              <option key={nation} value={nation}>
                {nationName(nation)}
              </option>
            ))}
          </select>
        </div>
      </div>
      {chosen && (
        <p>
          {t("market.yourTariffOnWhatYouBuy", {
            partner: nationName(partner),
            tariff: chosen.tariff,
            tariffAbroad: chosen.tariffAbroad,
          })}
        </p>
      )}
      {closed.length > 0 && (
        <p className="blocked">
          {t("market.youCannotTradeWith", {
            nations: joined(
              closed.map((other) =>
                t("market.closedPartner", {
                  name: nationName(other.nation),
                  why: describeEmbargo(other),
                }),
              ),
            ),
          })}
        </p>
      )}
      {groups.length === 0 && <p>{t("market.noOtherNationHasSuchAn")}</p>}
      {groups.map(({ key, side, deals }) => (
        <Deals
          key={`${side} ${key}`}
          name={catalogue.good(key)}
          selling={side === OfferSide.SELL}
          {...{ deals, nationName }}
          take={(deal) => take(side, deal)}
        />
      ))}
      <p className="hint">{t("market.pricesAreLimitsInDucatsFor")}</p>
    </>
  );
}

function Deals({
  name,
  selling,
  deals,
  nationName,
  take,
}: {
  name: string;
  selling: boolean;
  deals: readonly Deal[];
  nationName: (key: string) => string;
  take: (deal: Deal) => void;
}) {
  return (
    <table>
      <caption>
        <h3>{selling ? t("market.forSale", { name }) : t("market.wanted", { name })}</h3>
      </caption>
      <thead>
        <tr>
          <th scope="col">{t("market.nation")}</th>
          <th scope="col">{t("market.quantity")}</th>
          <th scope="col">{t("market.price")}</th>
          <th scope="col">{selling ? t("market.withTariff") : t("market.afterTariff")}</th>
        </tr>
      </thead>
      <tbody>
        {deals.map((deal) => {
          const { offer, tariff, price } = deal;
          const nation = nationName(offer.nation);
          return (
            <tr key={String(offer.id)}>
              <th scope="row">
                {nation}
                <p className="hint">{t("market.tariff2", { tariff })}</p>
                <button
                  type="button"
                  className="button quiet"
                  aria-label={t(selling ? "market.buyFrom" : "market.sellTo", {
                    good: name,
                    nation,
                    price: formatAmount(offer.price),
                  })}
                  // Below a thousandth of a ducat there is nothing to ask for.
                  disabled={price === 0n}
                  onClick={() => take(deal)}
                >
                  {selling ? t("market.buy") : t("market.sell")}
                </button>
              </th>
              <td>{formatAmount(offer.quantity)}</td>
              <td>{formatAmount(offer.price)}</td>
              <td>{formatAmount(price)}</td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
