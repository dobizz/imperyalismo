import { useState } from "react";
import type { CallToWar } from "../../net/gen/imperyalismo/v1/server_pb";
import { useFallbackFocus } from "../market/shared";
import { type PageProps, Question, timeTo, useFocusAfter } from "./shared";
import { pactName, signed } from "./words";

/** The calls to arms and the notices of war that the player's nation has a part in. */
export function CallsPage(props: PageProps) {
  return (
    <>
      <Calls {...props} calls={props.obligations?.calls ?? []} />
      <Notices {...props} />
    </>
  );
}

export function Calls({ calls, ...props }: PageProps & { calls: readonly CallToWar[] }) {
  const { heading, around } = useFallbackFocus();
  const { nationName, minute } = props;
  return (
    <section aria-label="Calls to arms" {...around}>
      <h3 ref={heading} tabIndex={-1}>
        Calls to arms
      </h3>
      {calls.length === 0 && <p>Nobody is called to a war.</p>}
      <ul className="entries">
        {calls.map((call) => {
          const { nation, enemy, received, untilTick } = call;
          return (
            <li key={`${received} ${nation} ${enemy}`}>
              {received ? (
                <Received {...props} call={call} />
              ) : (
                <p>
                  You have called {nationName(nation)} against {nationName(enemy)}. They have
                  another {timeTo(untilTick, minute)} to answer.
                </p>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}

function Received({ call, ...props }: PageProps & { call: CallToWar }) {
  const { nationName, minute, obligations, catalogue, diplomacy, vassals, own } = props;
  const { nation, enemy, untilTick, binding } = call;
  const [asking, setAsking] = useState<"join" | "refuse">();
  const heading = useFocusAfter(asking !== undefined);
  const [caller, target] = [nationName(nation), nationName(enemy)];
  const { diplomacy: rules } = catalogue;
  const pact = obligations?.pacts.find((one) => one.nation === enemy);
  const busy = diplomacy.answering.includes(`${nation} ${enemy}`);
  const joining =
    pact === undefined
      ? `You are at war with ${target} at once. The defence of an ally is a cause, so it costs neither reputation nor unrest.`
      : `You have a pact with ${target}${pactName(pact.kind) ? "" : ", or left one a short while ago"}, so this gives them notice, and the war starts later by itself. The notice ends the pact, and one closer than a non-aggression pact counts as broken by you.`;
  const loses =
    vassals.get(nation)?.overlord === own
      ? "frees them at once: they are no longer your vassal"
      : "ends your defensive pact or alliance with them";
  const refusing = binding
    ? `This call binds you. Refusing${
        rules
          ? ` costs ${signed(rules.relation_call_refused)} relation with ${caller} and ${signed(rules.reputation_call_refused)} reputation, and`
          : ""
      } ${loses}.`
    : "This call does not bind you, so refusing costs and ends nothing.";
  const answer = (join: boolean) => {
    setAsking(undefined);
    diplomacy.answerCall(nation, enemy, join);
  };
  return (
    <>
      <h4 ref={heading} tabIndex={-1}>
        {caller} calls you to war against {target}
      </h4>
      <p>You have another {timeTo(untilTick, minute)} to answer. Silence is a refusal.</p>
      <p className={binding ? "blocked" : undefined}>{refusing}</p>
      {asking ? (
        <Question
          title={asking === "join" ? `Join the war against ${target}?` : `Refuse ${caller}?`}
          yes={asking === "join" ? "Yes, join the war" : "Yes, refuse"}
          no="Not now"
          danger
          onYes={() => answer(asking === "join")}
          onNo={() => setAsking(undefined)}
        >
          {asking === "refuse" ? (
            <p>{refusing}</p>
          ) : (
            <>
              <p>{joining}</p>
              <p>
                Trade between you and {target} closes, and all your treaties with them end as broken
                by you.
                {rules &&
                  ` An honoured call brings ${signed(rules.relation_call_honoured)} relation with ${caller} and ${signed(rules.reputation_call_honoured)} reputation.`}
              </p>
            </>
          )}
        </Question>
      ) : (
        <div className="row">
          {(["join", "refuse"] as const).map((kind) => (
            <button
              key={kind}
              type="button"
              className="button quiet"
              aria-disabled={busy}
              onClick={() => busy || setAsking(kind)}
            >
              {kind === "join" ? "Join" : "Refuse"}{" "}
              <span className="unseen">
                the call of {caller} against {target}
              </span>
            </button>
          ))}
          {busy && <span className="hint">Sent…</span>}
        </div>
      )}
    </>
  );
}

function Notices({ obligations, nationName, minute }: PageProps) {
  const notices = obligations?.notices ?? [];
  return (
    <section aria-label="Notices of war">
      <h3>Notices of war</h3>
      {notices.length === 0 && <p>Nobody has given notice of war.</p>}
      <ul className="entries">
        {notices.map(({ nation, given, startTick }) => (
          <li key={`${given} ${nation}`}>
            <p className={given ? undefined : "blocked"}>
              {given
                ? `You have given ${nationName(nation)} notice.`
                : `${nationName(nation)} has given you notice.`}{" "}
              The war starts by itself in {timeTo(startTick, minute)}, unless the two of you sign a
              pact before then.
            </p>
          </li>
        ))}
      </ul>
    </section>
  );
}
