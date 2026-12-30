import { useState } from "react";
import { formatFacts, t } from "../../i18n";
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
    <section aria-label={t("diplomacy.callsToArms")} {...around}>
      <h3 ref={heading} tabIndex={-1}>
        {t("diplomacy.callsToArms")}
      </h3>
      {calls.length === 0 && <p>{t("diplomacy.nobodyIsCalledToAWar")}</p>}
      <ul className="entries">
        {calls.map((call) => {
          const { nation, enemy, received, untilTick } = call;
          return (
            <li key={`${received} ${nation} ${enemy}`}>
              {received ? (
                <Received {...props} call={call} />
              ) : (
                <p>
                  {t("diplomacy.youHaveCalledAgainstTheyHave", {
                    nation: nationName(nation),
                    enemy: nationName(enemy),
                    untilTick: timeTo(untilTick, minute),
                  })}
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
      ? t("diplomacy.youAreAtWarWithAt", { target })
      : t("diplomacy.youHaveAPactWithSo", { target, pact: pactName(pact.kind) ? "now" : "left" });
  const refusing = binding
    ? formatFacts(
        [
          t("diplomacy.thisCallBindsYou"),
          vassals.get(nation)?.overlord === own
            ? t("diplomacy.refusingFreesThem")
            : t("diplomacy.refusingEndsYourPact"),
          rules &&
            t("diplomacy.refusingCosts", {
              relation: signed(rules.relation_call_refused),
              caller,
              reputation: signed(rules.reputation_call_refused),
            }),
        ],
        " ",
      )
    : t("diplomacy.thisCallDoesNotBindYou");
  const answer = (join: boolean) => {
    setAsking(undefined);
    diplomacy.answerCall(nation, enemy, join);
  };
  return (
    <>
      <h4 ref={heading} tabIndex={-1}>
        {t("diplomacy.callsYouToWarAgainst", { caller, target })}
      </h4>
      <p>
        {t("diplomacy.youHaveAnotherToAnswerSilence", { untilTick: timeTo(untilTick, minute) })}
      </p>
      <p className={binding ? "blocked" : undefined}>{refusing}</p>
      {asking ? (
        <Question
          title={
            asking === "join"
              ? t("diplomacy.joinTheWarAgainst", { target })
              : t("diplomacy.refuse", { caller })
          }
          yes={asking === "join" ? t("diplomacy.yesJoinTheWar") : t("diplomacy.yesRefuse")}
          no={t("diplomacy.notNow")}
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
                {t("diplomacy.tradeBetweenYouAndClosesAnd", { target })}{" "}
                {rules &&
                  t("diplomacy.anHonouredCallBringsRelationWith", {
                    relation: signed(rules.relation_call_honoured),
                    caller,
                    reputation: signed(rules.reputation_call_honoured),
                  })}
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
              {kind === "join" ? t("diplomacy.join") : t("diplomacy.refuse2")}{" "}
              <span className="unseen">{t("diplomacy.theCallOfAgainst", { caller, target })}</span>
            </button>
          ))}
          {busy && <span className="hint">{t("diplomacy.sent")}</span>}
        </div>
      )}
    </>
  );
}

function Notices({ obligations, nationName, minute }: PageProps) {
  const notices = obligations?.notices ?? [];
  return (
    <section aria-label={t("diplomacy.noticesOfWar")}>
      <h3>{t("diplomacy.noticesOfWar")}</h3>
      {notices.length === 0 && <p>{t("diplomacy.nobodyHasGivenNoticeOfWar")}</p>}
      <ul className="entries">
        {notices.map(({ nation, given, startTick }) => (
          <li key={`${given} ${nation}`}>
            <p className={given ? undefined : "blocked"}>
              {given
                ? t("diplomacy.youHaveGivenNotice", { nation: nationName(nation) })
                : t("diplomacy.hasGivenYouNotice", { nation: nationName(nation) })}{" "}
              {t("diplomacy.theWarStartsByItselfIn", { time: timeTo(startTick, minute) })}
            </p>
          </li>
        ))}
      </ul>
    </section>
  );
}
