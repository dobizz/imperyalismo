import { useState } from "react";
import { t } from "../../i18n";
import { formatMinutes, TICKS_PER_MINUTE } from "../technology/time";
import { type PageProps, Question, timeTo, useFocusAfter } from "./shared";
import { BreakQuestion } from "./TreatyEntry";
import type { Bond } from "./vassals";

const since = (tick: number, minute: number) =>
  formatMinutes(Math.max(1, minute - Math.floor(tick / TICKS_PER_MINUTE)));

/** The treaty that makes the vassalage between the player's nation and another, and its tribute. */
function treatyOf(nation: string, treaties: PageProps["treaties"]) {
  for (const treaty of treaties) {
    for (const { term: about, done } of treaty.clauses) {
      if (treaty.signed && treaty.nation === nation && !done && about?.term.case === "vassalage") {
        return { treaty, tribute: about.term.value.tributePercent };
      }
    }
  }
  return undefined;
}

/** What a nation that was annexed is a part of, and since when. */
export function Annexed({ nation, ...props }: PageProps & { nation: string }) {
  const { annexed, nationName, own, minute } = props;
  const one = annexed.get(nation);
  if (!one) {
    return null;
  }
  const [name, heir, time] = [nationName(nation), nationName(one.by), since(one.tick, minute)];
  const before = formatMinutes(Math.round((one.tick - one.vassalSinceTick) / TICKS_PER_MINUTE));
  return (
    <p className="notice">
      {nation === own
        ? t("diplomacy.yourNationHasBeenAPartOf", { heir, time, before })
        : one.by === own
          ? t("diplomacy.hasBeenAPartOfYou", { name, time, before })
          : t("diplomacy.hasBeenAPartOfFor", { name, heir, time, before })}
    </p>
  );
}

/** The vassalage between the player's nation and another, and how each of the two can end it. */
export function Vassalage({ nation, bond, ...props }: PageProps & { nation: string; bond: Bond }) {
  const { nationName, minute, diplomacy, treaties } = props;
  const [asking, setAsking] = useState(false);
  const heading = useFocusAfter(asking);
  const { vassal, rules } = bond;
  const name = nationName(nation);
  const about = treatyOf(nation, treaties);
  const busy = diplomacy.releasing || (about !== undefined && diplomacy.isBusy(about.treaty));
  const close = () => setAsking(false);
  const possible = vassal.annexableTick <= minute * TICKS_PER_MINUTE;
  return (
    <section aria-label={t("diplomacy.vassalage")}>
      <h3 ref={heading} tabIndex={-1}>
        {rules ? t("diplomacy.isYourVassal", { name }) : t("diplomacy.isYourOverlord", { name })}
      </h3>
      <dl className="facts">
        <dt>{t("diplomacy.for")}</dt>
        <dd>{since(vassal.sinceTick, minute)}</dd>
        {about && (
          <>
            <dt>{t("diplomacy.tribute")}</dt>
            <dd>
              {t(rules ? "diplomacy.theirTribute" : "diplomacy.yourTribute", {
                percent: about.tribute,
              })}
            </dd>
          </>
        )}
        <dt>{t("diplomacy.annexation")}</dt>
        <dd>
          {possible
            ? t("diplomacy.possibleNowByATreatyThat")
            : t("diplomacy.possibleInByATreatyThat", {
                time: timeTo(vassal.annexableTick, minute),
              })}
        </dd>
      </dl>
      <p className="hint">
        {rules
          ? t("diplomacy.youAreCalledWhenSomebodyDeclares")
          : t("diplomacy.theyAreCalledWhenSomebodyDeclares")}
      </p>
      {asking && !busy ? (
        rules ? (
          <Question
            title={t("diplomacy.release", { name })}
            yes={t("diplomacy.yesReleaseThem")}
            no={t("diplomacy.keepTheVassal")}
            danger
            onYes={() => {
              close();
              diplomacy.release(nation);
            }}
            onNo={close}
          >
            <p>{t("diplomacy.isFreeAtOnceTheyPay", { name })}</p>
          </Question>
        ) : (
          about && <BreakQuestion {...props} treaty={about.treaty} close={close} />
        )
      ) : (
        (rules || about) && (
          <div className="row">
            <button
              type="button"
              className="button danger"
              aria-disabled={busy}
              onClick={() => busy || setAsking(true)}
            >
              {rules ? t("diplomacy.release2") : t("diplomacy.breakAway")}
            </button>
            {busy && <span className="hint">{t("diplomacy.sent")}</span>}
          </div>
        )
      )}
    </section>
  );
}
