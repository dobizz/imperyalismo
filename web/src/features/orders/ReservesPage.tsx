import { type FormEvent, useId } from "react";
import type { MatchStore } from "../../net/matchStore";
import { listAmounts } from "../economy/catalogue";
import { parseAmount, toText } from "../market/offers";
import { useFallbackFocus } from "../market/shared";
import { keyOf } from "./rules";
import {
  Now,
  NumberField,
  optionsOf,
  type PageProps,
  PreviewNote,
  PreviewStatus,
  SelectField,
  settingsOf,
} from "./shared";
import { usePreview } from "./usePreview";
import { sentence } from "./words";

/** What the rules must leave in the national stock. */
export function ReservesPage({ store, ...props }: PageProps & { store: MatchStore }) {
  const { standing, economy, orders, minute, ...names } = props;
  const { catalogue } = names;
  const { reserve, setReserve, keeping } = orders;
  const { reserves, rules } = standing;
  const id = useId();
  const { heading, around } = useFallbackFocus();
  const typed = parseAmount(reserve.amount);
  const draft = "amount" in typed ? { good: reserve.good, amount: typed.amount } : undefined;
  const preview = usePreview(
    store,
    rules.length > 0 && draft ? { reserves: [draft] } : undefined,
    keyOf([settingsOf(standing), draft]),
  );
  const old = reserves.find(({ good }) => good === reserve.good);
  const busy = keeping.includes(reserve.good);
  function submit(event: FormEvent) {
    event.preventDefault();
    if (draft && !busy) {
      orders.keep(draft.good, draft.amount);
    }
  }
  return (
    <section aria-labelledby={id} {...around}>
      <h3 id={id} ref={heading} tabIndex={-1}>
        Reserves
      </h3>
      <p>
        Your rules never spend below these amounts. What you order yourself, food, upkeep, debts and
        treaty payments are not bound by them.
      </p>
      {reserves.length === 0 && keeping.length === 0 && (
        <p>There is no reserve yet. The rules may spend everything.</p>
      )}
      <ul className="entries">
        {[...reserves]
          .sort((a, b) => a.good.localeCompare(b.good))
          .map(({ good, amount }) => {
            const words = listAmounts([{ good, amount }], catalogue);
            const waits = keeping.includes(good);
            return (
              <li key={good}>
                <strong>Keep {words}.</strong>
                <span className="hint">
                  You have{" "}
                  {listAmounts(
                    [
                      {
                        good,
                        amount: good ? (economy.stock.get(good) ?? 0n) : economy.finances.money,
                      },
                    ],
                    catalogue,
                  )}
                  .
                </span>
                <div className="row">
                  <button
                    type="button"
                    className="button quiet"
                    aria-label={`Change the reserve of ${words}`}
                    onClick={() => setReserve({ good, amount: toText(amount) })}
                  >
                    Change
                  </button>
                  <button
                    type="button"
                    className="button quiet"
                    aria-label={`Remove the reserve of ${words}`}
                    aria-disabled={waits}
                    onClick={() => waits || orders.release(good)}
                  >
                    Remove
                  </button>
                  {waits && <span className="hint">Sent…</span>}
                </div>
              </li>
            );
          })}
      </ul>
      <form className="stack" onSubmit={submit} aria-label="Set a reserve">
        <SelectField
          label="Reserve of"
          guide="reserve"
          value={reserve.good}
          set={(good) => setReserve({ ...reserve, good })}
          options={[["", "Money"], ...optionsOf(catalogue.goods, catalogue.good)]}
        />
        <NumberField
          guide="keep"
          label={reserve.good ? "Amount to keep" : "Ducats to keep"}
          value={reserve.amount}
          wrong={"wrong" in typed ? typed.wrong : undefined}
          hint={old ? `Now ${listAmounts([old], catalogue)}.` : "There is no reserve of this now."}
          set={(amount) => setReserve({ ...reserve, amount })}
        />
        <div className="row">
          <button type="submit" className="button" data-guide="set" aria-disabled={busy}>
            {old ? "Change the reserve" : "Set the reserve"}
          </button>
          {busy && !old && <span className="hint">Sent…</span>}
        </div>
      </form>
      {draft && rules.length > 0 && (
        <section aria-label="Preview">
          <h4>With this reserve your rules would do this now</h4>
          <PreviewStatus preview={preview} minute={minute} />
          <ol className="entries">
            {rules.map(({ rule, kind }, place) => {
              const shown = preview.rules.find((one) => one.rule === rule);
              return (
                <li key={rule}>
                  <span>
                    {place + 1}. {sentence(kind, names)}
                  </span>
                  {shown && <Now shown={shown} names={names} />}
                </li>
              );
            })}
          </ol>
          <PreviewNote />
        </section>
      )}
    </section>
  );
}
