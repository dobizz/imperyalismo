import { type FormEvent, useId, useState } from "react";
import { compareTexts, t } from "../../i18n";
import { OfferSide, SolvencyStage } from "../../net/gen/imperyalismo/v1/server_pb";
import type { Economy } from "../../net/view";
import { formatAmount, formatMoney } from "../economy/amounts";
import { type Amount, listAmounts } from "../economy/catalogue";
import { lastPrice } from "./history";
import {
  type Draft,
  describeEmbargo,
  EMPTY_DRAFT,
  parseAmount,
  parseQuantity,
  setAside,
  type Typed,
} from "./offers";
import { GoodSelect, type PageProps, ReferencePrice, useFallbackFocus } from "./shared";

/** Posts an offer, or replaces one. */
export function OfferForm({
  market,
  economy,
  catalogue,
  nationName,
  goods,
  trading,
  inDefault,
}: PageProps & { economy: Economy; inDefault: boolean }) {
  const { draft, setDraft } = trading;
  const { side, good, restricted, partners, editing } = draft;
  const buying = side === OfferSide.BUY;
  const id = useId();
  const { heading, around } = useFallbackFocus();
  const [warning, setWarning] = useState("");
  const change = (changes: Partial<Draft>) => setDraft({ ...draft, ...changes });

  const quantity = parseQuantity(draft.quantity);
  const price = parseAmount(draft.price);
  const old = editing && market.ownOffers.get(editing.id);
  const last = lastPrice(market, good);
  const nobody = restricted && partners.length === 0;
  const busy =
    trading.posting.length > 0 ||
    (editing !== undefined && trading.cancelling.includes(editing.id));

  // What the nation could give, with what comes back from the offer that this one replaces.
  const asset = buying ? "" : good;
  const has = buying ? economy.finances.money : (economy.stock.get(good) ?? 0n);
  const held = old && setAside(old.side, old.good, old.quantity, old.price);
  const back = held?.good === asset ? held.amount : 0n;
  const needs =
    "amount" in quantity && "amount" in price
      ? setAside(side, good, quantity.amount, price.amount)
      : undefined;

  function submit(event: FormEvent) {
    event.preventDefault();
    if (busy || !good || nobody || "wrong" in quantity || "wrong" in price) {
      return;
    }
    // Cancelling gives back only what is left, so what has traded would be offered a second time.
    if (editing && !old) {
      setWarning(t("market.theOfferThatYouWereChanging"));
      change({ editing: undefined });
      return;
    }
    if (editing && old && old.quantity !== editing.left) {
      setWarning(t("market.meanwhilePartOfTheOfferWas", { quantity: formatAmount(old.quantity) }));
      change({ editing: { id: editing.id, left: old.quantity } });
      return;
    }
    setWarning("");
    trading.submit({
      side,
      good,
      quantity: quantity.amount,
      price: price.amount,
      partners: restricted ? [...partners] : [],
    });
  }

  return (
    <section aria-labelledby={`${id}-title`} {...around}>
      <h3 id={`${id}-title`} ref={heading} tabIndex={-1}>
        {editing ? t("market.changeAnOffer") : t("market.newOffer")}
      </h3>
      <form className="stack" onSubmit={submit}>
        <fieldset className="row">
          <legend>{t("market.whatDoYouWantToDo")}</legend>
          {[OfferSide.SELL, OfferSide.BUY].map((value) => (
            <label key={value} className="choice">
              <input
                type="radio"
                name={`${id}-side`}
                data-guide={value === OfferSide.BUY ? "buy" : undefined}
                checked={side === value}
                onChange={() => change({ side: value })}
              />
              {value === OfferSide.SELL ? t("market.sell") : t("market.buy")}
            </label>
          ))}
        </fieldset>
        <GoodSelect
          {...{ goods, catalogue, good }}
          setGood={(key) => change({ good: key })}
          none={t("market.chooseAGood")}
          guide="good"
        />
        <Field
          label={t("market.quantity")}
          guide="quantity"
          value={draft.quantity}
          typed={quantity}
          setValue={(text) => change({ quantity: text })}
          hint={t("market.inWholeUnits")}
        />
        <Field
          label={t("market.priceForAUnitInDucats")}
          guide="price"
          value={draft.price}
          typed={price}
          setValue={(text) => change({ price: text })}
          hint={buying ? t("market.theMostYouPayWithYour") : t("market.theLeastYouGetAfterThe")}
        >
          {good && (
            <p>
              {last
                ? t("market.lastPriceTheAverageOfAn", { price: formatMoney(last.price) })
                : t("market.noPriceIsKnownFromThe")}
            </p>
          )}
          {good && !last && <ReferencePrice {...{ catalogue, good }} />}
        </Field>
        <fieldset>
          <legend>{t("market.whoMayTakePart")}</legend>
          {[false, true].map((value) => (
            <label key={String(value)} className="choice">
              <input
                type="radio"
                name={`${id}-who`}
                checked={restricted === value}
                onChange={() => change({ restricted: value })}
              />
              {value ? t("market.onlyNationsThatIChoose") : t("market.everyone")}
            </label>
          ))}
          {restricted && (
            <Partners
              {...{ market, nationName, buying, partners }}
              setPartners={(next) => change({ partners: next })}
            />
          )}
          {nobody && <p className="blocked">{t("market.chooseAtLeastOneNation")}</p>}
        </fieldset>
        {(buying || good) && (
          <div>
            <p>
              {t(back > 0n ? "market.youHaveAndGetBack" : "market.youHave", {
                amount: listAmounts([{ good: asset, amount: has }], catalogue),
                back: listAmounts([{ good: asset, amount: back }], catalogue),
              })}
            </p>
            {needs && (
              <Needs needs={needs} has={has + back} name={listAmounts([needs], catalogue)} />
            )}
          </div>
        )}
        {buying && economy.finances.stage !== SolvencyStage.SOLVENT && (
          <p className="blocked">{t("market.aNationWithADebtCannot")}</p>
        )}
        {buying && inDefault && <p className="blocked">{t("market.yourNationIsInDefaultOn")}</p>}
        {editing && <p className="notice">{t("market.savingCancelsTheOldOfferAnd")}</p>}
        {warning && <p role="alert">{warning}</p>}
        <div className="row">
          <button type="submit" className="button" data-guide="post" aria-disabled={busy}>
            {editing ? t("market.saveChanges") : t("market.postOffer")}
          </button>
          {editing && !busy && (
            <button
              type="button"
              className="button quiet"
              onClick={() => {
                setDraft(EMPTY_DRAFT);
                trading.setPage("yourOffers");
              }}
            >
              {t("market.leaveItAsItIs")}
            </button>
          )}
          {busy && <span className="hint">{t("market.sent")}</span>}
        </div>
      </form>
    </section>
  );
}

function Needs({ needs, has, name }: { needs: Amount; has: bigint; name: string }) {
  return (
    <>
      <p>{t("market.thisOfferSetsAside", { name })}</p>
      {needs.amount > has && <p className="blocked">{t("market.thatIsMoreThanYouHave")}</p>}
    </>
  );
}

function Field({
  label,
  value,
  typed,
  setValue,
  hint,
  guide,
  children,
}: {
  label: string;
  value: string;
  typed: Typed;
  setValue: (text: string) => void;
  hint: string;
  /** How the guide of the tutorial finds it. */
  guide: string;
  children?: React.ReactNode;
}) {
  const id = useId();
  const wrong = value && "wrong" in typed ? typed.wrong : "";
  return (
    <div>
      <label htmlFor={id}>{label}</label>
      <input
        id={id}
        data-guide={guide}
        required
        inputMode="decimal"
        autoComplete="off"
        value={value}
        aria-invalid={wrong !== ""}
        aria-describedby={`${id}-hint`}
        onChange={(event) => setValue(event.target.value)}
      />
      <p id={`${id}-hint`} className={wrong ? "blocked" : "hint"}>
        {wrong || hint}
      </p>
      {children}
    </div>
  );
}

function Partners({
  market,
  nationName,
  buying,
  partners,
  setPartners,
}: Pick<PageProps, "market" | "nationName"> & {
  buying: boolean;
  partners: readonly string[];
  setPartners: (partners: string[]) => void;
}) {
  const all = [...market.partners.values()].sort((a, b) =>
    compareTexts(nationName(a.nation), nationName(b.nation)),
  );
  return (
    <fieldset aria-label={t("market.partners")}>
      {all.map((partner) => {
        const { nation, tariff, tariffAbroad } = partner;
        const chosen = partners.includes(nation);
        const closed = describeEmbargo(partner);
        return (
          <label key={nation} className="choice">
            <input
              type="checkbox"
              checked={chosen}
              onChange={() =>
                setPartners(
                  chosen ? partners.filter((key) => key !== nation) : [...partners, nation],
                )
              }
            />
            <span>
              {nationName(nation)}{" "}
              <span className={closed ? "blocked" : "hint"}>
                {closed || t("market.tariff", { tariff: buying ? tariff : tariffAbroad })}
              </span>
            </span>
          </label>
        );
      })}
    </fieldset>
  );
}
