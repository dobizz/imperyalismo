import { useId, useState } from "react";
import { t } from "../../i18n";
import type { RulePreview, StandingRule } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";
import { Question } from "../diplomacy/shared";
import { AboutNames } from "../encyclopedia/NameLink";
import { useFallbackFocus } from "../market/shared";
import { EMPTY_FORM, examples, keyOf, readForm } from "./rules";
import { Now, type PageProps, PreviewNote, PreviewStatus, Risks, settingsOf } from "./shared";
import { usePreview } from "./usePreview";
import { describeChain, describeOutcome, sentence } from "./words";

/** The rules of the nation in their order, with what came of them and what they would do now. */
export function RulesPage({ store, ...props }: PageProps & { store: MatchStore }) {
  const { standing, orders, minute } = props;
  const { rules } = standing;
  const id = useId();
  const { heading, around } = useFallbackFocus();
  const settings = keyOf(settingsOf(standing));
  const preview = usePreview(store, rules.length > 0 ? {} : undefined, settings);
  const adding = orders.isBusy(0);
  const chain = describeChain(rules.filter(({ on }) => on).map(({ kind }) => kind));
  return (
    <section aria-labelledby={id} {...around}>
      <h3 id={id} ref={heading} tabIndex={-1}>
        {t("orders.yourRules")}
      </h3>
      {rules.length === 0 && !adding && <Welcome {...props} />}
      {rules.length > 0 && (
        <>
          <p>{t("orders.theyRunOnceAMinuteFrom")}</p>
          {chain && <p className="notice">{chain}</p>}
          <PreviewStatus preview={preview} minute={minute} />
          <ol className="entries">
            {rules.map((rule, place) => (
              <Entry
                key={rule.rule}
                {...props}
                {...{ rule, place }}
                last={place === rules.length - 1}
                shown={preview.rules.find((one) => one.rule === rule.rule)}
              />
            ))}
          </ol>
          <PreviewNote />
        </>
      )}
      {adding && <p className="hint">{t("orders.yourNewRuleHasBeenSent")}</p>}
      <div className="row">
        <button type="button" className="button" onClick={() => orders.write(EMPTY_FORM)}>
          {t("orders.writeANewRule")}
        </button>
      </div>
    </section>
  );
}

function Welcome({ economy, orders, ...names }: PageProps) {
  const [first = ""] = economy.provinces.keys();
  return (
    <>
      <p>{t("orders.standingOrdersAreRulesThatYour")}</p>
      <p>{t("orders.forExample")}</p>
      <ul className="entries">
        {examples(first).map((form) => (
          <li key={form.kind}>
            <button type="button" className="link" onClick={() => orders.write(form)}>
              {sentence(readForm(form, names.catalogue).kind, names)}
            </button>
            <AboutNames text={sentence(readForm(form, names.catalogue).kind, names)} />
          </li>
        ))}
      </ul>
    </>
  );
}

function Entry({
  rule,
  place,
  last,
  shown,
  orders,
  minute,
  ...names
}: PageProps & {
  rule: StandingRule;
  place: number;
  last: boolean;
  shown: RulePreview | undefined;
}) {
  const { rule: number, on, kind } = rule;
  const [asking, setAsking] = useState(false);
  const words = sentence(kind, names);
  const busy = orders.isBusy(number);
  // A button that is disabled loses the focus, so these only do nothing.
  const act = (action: () => void) => () => busy || action();
  const button = (name: string, action: () => void, able = true) => (
    <button
      type="button"
      className="button quiet"
      aria-label={`${name}: ${words}`}
      aria-disabled={busy || !able}
      onClick={act(() => able && action())}
    >
      {name}
    </button>
  );
  return (
    <li>
      <strong>
        {place + 1}. {words}
      </strong>
      <p className="hint">
        {on ? t("orders.on") : t("orders.off")} {describeOutcome(rule, minute)}
      </p>
      {shown && <Now shown={shown} names={names} />}
      <Risks kind={kind} />
      {asking ? (
        <Question
          title={t("orders.removeThisRule")}
          yes={t("orders.removeIt")}
          no={t("orders.keepIt")}
          danger
          onYes={act(() => {
            setAsking(false);
            orders.remove(number);
          })}
          onNo={() => setAsking(false)}
        >
          <p>{t("orders.anOfferThatItHasPosted")}</p>
        </Question>
      ) : (
        <div className="row">
          {button(
            on ? t("orders.turnOff") : t("orders.turnOn"),
            () => orders.turn(rule, !on),
            kind.case !== undefined,
          )}
          {button(t("orders.up"), () => orders.move(number, place - 1), place > 0)}
          {button(t("orders.down"), () => orders.move(number, place + 1), !last)}
          {button(t("orders.change"), () => orders.edit(rule), kind.case !== undefined)}
          {button(t("orders.remove"), () => setAsking(true))}
          {busy && <span className="hint">{t("orders.sent")}</span>}
        </div>
      )}
    </li>
  );
}
