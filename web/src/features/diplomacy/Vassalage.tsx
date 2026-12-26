import { useState } from "react";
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
  const who = nation === own ? "Your nation" : nationName(nation);
  const heir = one.by === own ? "your nation" : nationName(one.by);
  const before = formatMinutes(Math.round((one.tick - one.vassalSinceTick) / TICKS_PER_MINUTE));
  return (
    <p className="notice">
      {who} has been a part of {heir} for {since(one.tick, minute)}, after {before} as a vassal.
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
    <section aria-label="Vassalage">
      <h3 ref={heading} tabIndex={-1}>
        {rules ? `${name} is your vassal` : `${name} is your overlord`}
      </h3>
      <dl className="facts">
        <dt>For</dt>
        <dd>{since(vassal.sinceTick, minute)}</dd>
        {about && (
          <>
            <dt>Tribute</dt>
            <dd>
              {about.tribute}% of {rules ? "their" : "your"} taxes every hour
            </dd>
          </>
        )}
        <dt>Annexation</dt>
        <dd>
          {possible
            ? "possible now, by a treaty that both sign"
            : `possible in ${timeTo(vassal.annexableTick, minute)}, by a treaty that both sign`}
        </dd>
      </dl>
      <p className="hint">
        {rules
          ? "You are called when somebody declares war on them. If you refuse or do not answer, they are free at once."
          : "They are called when somebody declares war on you. You cannot declare war on others, or sign a defensive pact, an alliance or another vassalage."}
      </p>
      {asking && !busy ? (
        rules ? (
          <Question
            title={`Release ${name}?`}
            yes="Yes, release them"
            no="Keep the vassal"
            danger
            onYes={() => {
              close();
              diplomacy.release(nation);
            }}
            onNo={close}
          >
            <p>
              {name} is free at once. They pay you no more tribute, and you need not protect them.
              It costs neither of you relation or reputation.
            </p>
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
              {rules ? "Release" : "Break away"}
            </button>
            {busy && <span className="hint">Sent…</span>}
          </div>
        )
      )}
    </section>
  );
}
