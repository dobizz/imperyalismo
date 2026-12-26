import { useSyncExternalStore } from "react";
import { OfferSide, type OwnOffer } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";
import { formatAmount, formatMoney } from "../economy/amounts";
import { joined } from "../economy/catalogue";
import { formatTicks } from "../technology/time";
import { toText } from "./offers";
import { describeTime, type PageProps, TICKS_PER_MINUTE, useFallbackFocus } from "./shared";

/** The offers of the player's nation, what it has bought and not received yet, and what fleets captured. */
export function OwnPage(props: PageProps & { store: MatchStore }) {
  const { market, catalogue, nationName, trading } = props;
  const { heading, around } = useFallbackFocus();
  const offers = [...market.ownOffers.values()].sort(
    (a, b) =>
      catalogue.good(a.good).localeCompare(catalogue.good(b.good)) ||
      a.side - b.side ||
      Number(a.price - b.price),
  );
  const title = (side: OfferSide | undefined, good: string) =>
    `${side === OfferSide.BUY ? "Buy" : "Sell"} ${catalogue.good(good).toLowerCase()}`;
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
      <section aria-label="Your offers" {...around}>
        <h3 ref={heading} tabIndex={-1}>
          Your offers
        </h3>
        {offers.length + trading.posting.length === 0 && <p>Your nation has no open offers.</p>}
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
                  {formatAmount(quantity)} left, for{" "}
                  {side === OfferSide.BUY ? "at most" : "at least"} {formatMoney(price)} each.
                </p>
                <p className="hint">
                  {partners.length > 0
                    ? `Only for ${joined(partners.map(nationName))}`
                    : "Open to everyone"}
                </p>
                <div className="row">
                  <button
                    type="button"
                    className="button quiet"
                    aria-label={`Edit ${name} at ${formatAmount(price)}`}
                    aria-disabled={leaving}
                    onClick={act(() => edit(offer))}
                  >
                    Edit
                  </button>
                  <button
                    type="button"
                    className="button danger"
                    aria-label={`Cancel ${name} at ${formatAmount(price)}`}
                    aria-disabled={leaving}
                    onClick={act(() => trading.cancel(id))}
                  >
                    Cancel
                  </button>
                  {leaving && <span className="hint">Cancelling…</span>}
                </div>
              </li>
            );
          })}
          {trading.posting.map(({ side, good = "" }, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: they have no ID before the server answers.
            <li key={`sent ${i}`} className="hint">
              {title(side, good)}: sent, not yet on the market.
            </li>
          ))}
        </ul>
        {offers.length > 0 && (
          <p className="hint">If you cancel an offer, you get back what is left of it.</p>
        )}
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
    <section aria-label="Cargo">
      <h3>On the way to you</h3>
      {cargo.length === 0 && <p>No goods are on the way.</p>}
      <ul className="entries">
        {cargo.map(([key, { good, amount, partner, arrivalTick }]) => (
          <li key={key}>
            <strong>
              {formatAmount(amount)} {catalogue.good(good).toLowerCase()}
            </strong>
            <span>
              From {nationName(partner)}, arrives{" "}
              {describeTime(Math.ceil(arrivalTick / TICKS_PER_MINUTE) - minute)}.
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
    <section aria-label="Captured at sea">
      <h3>Captured at sea</h3>
      <ul className="entries">
        {[...market.raids.values()]
          .reverse()
          .map(({ number, tick, good, amount, lost, raider }) => {
            const minutes = minute - Math.floor(tick / TICKS_PER_MINUTE);
            return (
              <li key={number} className={lost ? "blocked" : undefined}>
                <strong>
                  {formatAmount(amount)} {catalogue.good(good).toLowerCase()}
                </strong>
                <span>
                  {lost
                    ? `Lost to ${raider ? nationName(raider) : "a fleet that you did not see"}`
                    : "Captured by your ships"}
                  , {minutes < 1 ? "just now" : `${formatTicks(minutes * TICKS_PER_MINUTE)} ago`}.
                </span>
              </li>
            );
          })}
      </ul>
    </section>
  );
}
