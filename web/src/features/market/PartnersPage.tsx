import { type FormEvent, useId, useRef, useState, useSyncExternalStore } from "react";
import { compareTexts, formatFacts, t } from "../../i18n";
import { ResolutionKind } from "../../net/gen/imperyalismo/v1/congress_pb";
import type { TradePartner } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";
import { RULES } from "./offers";
import { describeTime, type PageProps, TICKS_PER_MINUTE, useFallbackFocus } from "./shared";
import type { Trading } from "./useTrading";

/** With more partners than this, they can be found by name. */
const MANY = 6;

/** The tariffs and embargoes between the player's nation and each other one. */
export function PartnersPage({
  market,
  nationName,
  trading,
  store,
}: PageProps & { store: MatchStore }) {
  const id = useId();
  const { heading, around } = useFallbackFocus();
  const [search, setSearch] = useState("");
  const many = market.partners.size > MANY;
  const wanted = many ? search.trim().toLocaleLowerCase() : "";
  const partners = [...market.partners.values()]
    .map((partner) => ({ partner, name: nationName(partner.nation) }))
    .filter(({ name }) => name.toLocaleLowerCase().includes(wanted))
    .sort((a, b) => compareTexts(a.name, b.name));
  return (
    <section aria-labelledby={`${id}-title`} {...around}>
      <h3 id={`${id}-title`} ref={heading} tabIndex={-1}>
        {t("market.partners")}
      </h3>
      <p className="hint">{t("market.aTariffComesOutOfWhat")}</p>
      {many && (
        <div>
          <label htmlFor={id}>{t("market.findANation")}</label>
          <input id={id} type="search" value={search} onChange={(e) => setSearch(e.target.value)} />
        </div>
      )}
      {partners.length === 0 && <p>{t("market.noNationHasSuchAName")}</p>}
      <ul className="entries">
        {partners.map(({ partner, name }) => (
          <Partner key={partner.nation} {...{ partner, name, trading, store }} />
        ))}
      </ul>
    </section>
  );
}

/** Whether an embargo of the Congress closes the trade with a nation, or that of the player's own nation. */
function useCongressEmbargo(store: MatchStore, nation: string): boolean {
  return useSyncExternalStore(store.subscribe, () => {
    const { view } = store.getState();
    const law = view?.congress?.inForce;
    return (
      law?.kind === ResolutionKind.EMBARGO && (law.nation === nation || law.nation === view?.nation)
    );
  });
}

function describeTrade(
  { embargo, embargoAbroad }: TradePartner,
  name: string,
  byCongress: boolean,
): string {
  if (byCongress) {
    return t("market.closedByTheCongress");
  }
  if (embargo) {
    return embargoAbroad ? t("market.closedByYouAndBy", { name }) : t("market.closedByYou");
  }
  return embargoAbroad ? t("market.closedBy", { name }) : t("market.open");
}

interface PartnerProps {
  partner: Readonly<TradePartner>;
  name: string;
  trading: Trading;
  store: MatchStore;
}

function Partner(props: PartnerProps) {
  const { partner, name, store } = props;
  const byCongress = useCongressEmbargo(store, partner.nation);
  const { tariff, tariffAbroad, embargo, embargoAbroad } = partner;
  const id = useId();
  return (
    <li aria-labelledby={id}>
      <strong id={id}>{name}</strong>
      <dl className="facts">
        <dt>{t("market.yourTariff")}</dt>
        <dd>{t("market.onWhatYouBuyFromThem", { tariff })}</dd>
        <dt>{t("market.theirTariff")}</dt>
        <dd>{t("market.onWhatTheyBuyFromYou", { tariffAbroad })}</dd>
        <dt>{t("market.trade")}</dt>
        <dd className={embargo || embargoAbroad ? "blocked" : undefined}>
          {describeTrade(partner, name, byCongress)}
        </dd>
      </dl>
      <details>
        <summary>
          {t("market.tariffAndTrade")}
          <span className="unseen"> {t("market.with", { name })}</span>
        </summary>
        <div className="stack">
          <Tariff {...props} />
          <Embargo {...props} />
        </div>
      </details>
    </li>
  );
}

function Tariff({ partner: { nation }, name, trading }: PartnerProps) {
  const id = useId();
  const text = trading.rates[nation] ?? "";
  // Only what can be sent is checked. Whether the market takes it is for the server to say.
  const wrong = text !== "" && !/^\d{1,3}$/.test(text.trim());
  const busy = trading.settingTariff.includes(nation);
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!busy && !wrong && text !== "") {
      trading.setTariff(nation, Number(text));
    }
  };
  return (
    <form className="stack" onSubmit={submit}>
      <div>
        <label htmlFor={id}>{t("market.yourNewTariffOnInPercent", { name })}</label>
        <input
          id={id}
          required
          inputMode="numeric"
          autoComplete="off"
          value={text}
          aria-invalid={wrong}
          aria-describedby={`${id}-hint`}
          onChange={(event) => trading.setRate(nation, event.target.value)}
        />
        <p id={`${id}-hint`} className={wrong ? "blocked" : "hint"}>
          {wrong
            ? t("market.writeAWholeNumberSuchAs")
            : t("market.aWholeNumberFromToThe", {
                leastTariff: RULES.leastTariff,
                mostTariff: RULES.mostTariff,
                usualTariff: RULES.usualTariff,
              })}
        </p>
      </div>
      <div className="row">
        <button type="submit" className="button" aria-disabled={busy}>
          {t("market.setTariff")}
        </button>
        <button
          type="button"
          className="button quiet"
          aria-disabled={busy}
          onClick={() => busy || trading.setTariff(nation)}
        >
          {t("market.backToTheUsualTariff")}
        </button>
        {busy && <span className="hint">{t("market.sent")}</span>}
      </div>
    </form>
  );
}

function Embargo({ partner, name, trading, store }: PartnerProps) {
  const { nation, embargo, embargoAbroad, embargoChangeTick } = partner;
  const id = useId();
  const byCongress = useCongressEmbargo(store, nation);
  const button = useRef<HTMLButtonElement>(null);
  const [asking, setAsking] = useState(false);
  // In whole minutes, so that it is drawn once a minute and not with every view.
  const wait = useSyncExternalStore(store.subscribe, () =>
    Math.max(
      0,
      Math.ceil((embargoChangeTick - (store.getState().view?.tick ?? 0)) / TICKS_PER_MINUTE),
    ),
  );
  const busy = trading.settingEmbargo.includes(nation);
  const off = busy || wait > 0;
  const confirming = asking && !embargo && !off;
  /** Leaves the question, whose buttons go away. */
  const answer = () => {
    setAsking(false);
    button.current?.focus();
  };
  return (
    <div className="stack">
      <div className="row">
        <button
          type="button"
          ref={button}
          className={embargo ? "button quiet" : "button danger"}
          aria-disabled={off}
          aria-expanded={embargo ? undefined : confirming}
          aria-describedby={`${id}-note`}
          onClick={() => {
            if (off) {
              return;
            }
            if (embargo) {
              trading.setEmbargo(nation, false);
            } else {
              setAsking(!asking);
            }
          }}
        >
          {embargo ? t("market.openTrade") : t("market.closeTrade")}
        </button>
        {busy && <span className="hint">{t("market.sent")}</span>}
      </div>
      <p id={`${id}-note`} className="hint">
        {formatFacts(
          [
            byCongress && t("market.theCongressKeepsThisTradeClosed"),
            wait > 0 && t("market.youCanChangeThisAgain", { time: describeTime(wait) }),
            embargo &&
              (embargoAbroad
                ? t("market.openingDoesNotMendAndStaysClosed", { name })
                : t("market.openingDoesNotMendTheRelation")),
          ],
          " ",
        )}
      </p>
      {confirming && (
        <fieldset className="notice stack">
          <legend>{t("market.closeTradeWith", { name })}</legend>
          <p>{t("market.yourOffersAndTheirsNoLonger", { hours: RULES.embargoHours })}</p>
          <div className="row">
            <button
              type="button"
              className="button danger"
              onClick={() => {
                answer();
                trading.setEmbargo(nation, true);
              }}
            >
              {t("market.yesCloseTrade")}
            </button>
            <button type="button" className="button quiet" onClick={answer}>
              {t("market.keepTradeOpen")}
            </button>
          </div>
        </fieldset>
      )}
    </div>
  );
}
