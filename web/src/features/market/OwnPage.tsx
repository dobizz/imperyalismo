import { useSyncExternalStore } from "react";
import { compareTexts, inText, t } from "../../i18n";
import { OfferSide, type OwnOffer } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";
import { formatAmount, formatMoney } from "../economy/amounts";
import { joined, listAmounts } from "../economy/catalogue";
import { formatMinutes } from "../technology/time";
import { toText } from "./offers";
import { describeTime, type PageProps, TICKS_PER_MINUTE, useFallbackFocus } from "./shared";

/** The offers of the player's nation, what it has bought and not received yet, and what fleets captured. */
export function OwnPage(props: PageProps & { store: MatchStore }) {
  const { market, catalogue, nationName, trading } = props;
  const { heading, around } = useFallbackFocus();
  const offers = [...market.ownOffers.values()].sort(
    (a, b) =>
      compareTexts(catalogue.good(a.good), catalogue.good(b.good)) ||
      a.side - b.side ||
      Number(a.price - b.price),
  );
  const title = (side: OfferSide | undefined, good: string) =>
    t(side === OfferSide.BUY ? "market.buyGood" : "market.sellGood", {
      good: inText(catalogue.good(good)),
    });
  const edit = ({ id, side, good, quantity, price, partners }: OwnOffer) =>
    trading.start({
      side,
      good,
      quantity: toText(quantity),
      price: toText(price),
      restricted: partners.length > 0,
      partners,
      editing: { id, left: quantity },
    });
  return (
    <>
      <section aria-label={t("market.yourOffers")} {...around}>
        <h3 ref={heading} tabIndex={-1}>
          {t("market.yourOffers")}
        </h3>
        {offers.length + trading.posting.length === 0 && (
          <p>{t("market.yourNationHasNoOpenOffers")}</p>
        )}
        <ul className="entries">
          {offers.map((offer) => {
            const { id, side, good, quantity, price, partners } = offer;
            const name = title(side, good);
            const leaving = trading.cancelling.includes(id);
            // A button that is disabled loses the focus, so meanwhile they only do nothing.
            const act = (action: () => void) => () => leaving || action();
            return (
              <li key={String(id)}>
                <strong>{name}</strong>
                <p>
                  {t(side === OfferSide.BUY ? "market.leftForAtMost" : "market.leftForAtLeast", {
                    quantity: formatAmount(quantity),
                    price: formatMoney(price),
                  })}
                </p>
                <p className="hint">
                  {partners.length > 0
                    ? t("market.onlyFor", { nations: joined(partners.map(nationName)) })
                    : t("market.openToEveryone")}
                </p>
                <div className="row">
                  <button
                    type="button"
                    className="button quiet"
                    aria-label={t("market.editAt", { name, price: formatAmount(price) })}
                    aria-disabled={leaving}
                    onClick={act(() => edit(offer))}
                  >
                    {t("market.edit")}
                  </button>
                  <button
                    type="button"
                    className="button danger"
                    aria-label={t("market.cancelAt", { name, price: formatAmount(price) })}
                    aria-disabled={leaving}
                    onClick={act(() => trading.cancel(id))}
                  >
                    {t("market.cancel")}
                  </button>
                  {leaving && <span className="hint">{t("market.cancelling")}</span>}
                </div>
              </li>
            );
          })}
          {trading.posting.map(({ side, good = "" }, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: they have no ID before the server answers.
            <li key={`sent ${i}`} className="hint">
              {t("market.sentNotYetOnTheMarket", { offer: title(side, good) })}
            </li>
          ))}
        </ul>
        {offers.length > 0 && <p className="hint">{t("market.ifYouCancelAnOfferYou")}</p>}
      </section>
      <CargoSection {...props} />
      {market.raids.size > 0 && <RaidSection {...props} />}
    </>
  );
}

/** The time in whole minutes, so that whoever shows it is drawn once a minute and not with every view. */
const useMinute = (store: MatchStore) =>
  useSyncExternalStore(store.subscribe, () =>
    Math.floor((store.getState().view?.tick ?? 0) / TICKS_PER_MINUTE),
  );

function CargoSection({ market, catalogue, nationName, store }: PageProps & { store: MatchStore }) {
  const minute = useMinute(store);
  const cargo = [...market.cargo].sort(([, a], [, b]) => a.arrivalTick - b.arrivalTick);
  return (
    <section aria-label={t("market.cargo")}>
      <h3>{t("market.onTheWayToYou")}</h3>
      {cargo.length === 0 && <p>{t("market.noGoodsAreOnTheWay")}</p>}
      <ul className="entries">
        {cargo.map(([key, { good, amount, partner, arrivalTick }]) => (
          <li key={key}>
            <strong>{listAmounts([{ good, amount }], catalogue)}</strong>
            <span>
              {t("market.fromArrives", {
                partner: nationName(partner),
                time: describeTime(Math.ceil(arrivalTick / TICKS_PER_MINUTE) - minute),
              })}
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}

/** The latest cargo that fleets took from the player's nation, and that its own took from others. */
function RaidSection({ market, catalogue, nationName, store }: PageProps & { store: MatchStore }) {
  const minute = useMinute(store);
  return (
    <section aria-label={t("market.capturedAtSea")}>
      <h3>{t("market.capturedAtSea")}</h3>
      <ul className="entries">
        {[...market.raids.values()]
          .reverse()
          .map(({ number, tick, good, amount, lost, raider }) => {
            const minutes = minute - Math.floor(tick / TICKS_PER_MINUTE);
            const when =
              minutes < 1 ? t("market.justNow") : t("market.ago", { time: formatMinutes(minutes) });
            return (
              <li key={number} className={lost ? "blocked" : undefined}>
                <strong>{listAmounts([{ good, amount }], catalogue)}</strong>
                <span>
                  {!lost
                    ? t("market.capturedByYourShips", { when })
                    : raider
                      ? t("market.lostTo", { raider: nationName(raider), when })
                      : t("market.lostToAFleetThatYouDidNotSee", { when })}
                </span>
              </li>
            );
          })}
      </ul>
    </section>
  );
}
