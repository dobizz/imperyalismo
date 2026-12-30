/** How the wars of the player stand, and the peace conferences that settle them. */
import { type FormEvent, useId, useMemo, useState } from "react";
import { compareTexts, formatFacts, formatNumber, t } from "../../i18n";
import type {
  ConferenceParty,
  PeaceConference,
  WarPoints,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { formatMoney } from "../economy/amounts";
import { joined } from "../economy/catalogue";
import { parseAmount, toText } from "../market/offers";
import { useFallbackFocus } from "../market/shared";
import { TICKS_PER_MINUTE } from "../technology/time";
import { costOf, costOfMoney, type Loss, lossOf, winnerOf } from "./conference";
import { type PageProps, Question, timeTo, useFocusAfter } from "./shared";
import { describeHours } from "./words";

const points = (count: number) => t("diplomacy.points", { count });

/** What the points of both sides mean, in a sentence. */
function describeBalance({ own, other }: WarPoints, name: string): string {
  if (own === other) {
    return t("diplomacy.neitherSideIsAhead");
  }
  return own > other
    ? t("diplomacy.youAreWinningByThatIs", { points: points(own - other) })
    : t("diplomacy.isWinningByAndCanDemand", { name, points: points(other - own) });
}

/** The war with a nation: its points, and the conference on that nation. */
export function War({ nation, ...props }: PageProps & { nation: string }) {
  const { peaceTalks, catalogue, nationName } = props;
  const score = peaceTalks?.points.find((one) => one.nation === nation);
  if (!score) {
    return null; // The server is older than the client.
  }
  const name = nationName(nation);
  const conference = peaceTalks?.conferences.find((one) => one.nation === nation);
  const rules = catalogue.conference?.rules;
  return (
    <>
      <section aria-label={t("diplomacy.theWar")}>
        <h3>{t("diplomacy.theWar")}</h3>
        <dl className="facts">
          <dt>{t("diplomacy.yourWarPoints")}</dt>
          <dd>{formatNumber(score.own)}</dd>
          <dt>{t("diplomacy.thoseOf", { name })}</dt>
          <dd>{formatNumber(score.other)}</dd>
        </dl>
        <p>{describeBalance(score, name)}</p>
        {rules && (
          <p className="hint">
            {t("diplomacy.aSideGetsAFewPoints", {
              town: rules.points_town,
              capital: rules.points_capital,
              most: rules.points_maximum,
            })}
          </p>
        )}
      </section>
      {conference ? (
        <Talks {...{ ...props, score, conference, name }} />
      ) : (
        <Opening {...{ ...props, score, name }} />
      )}
    </>
  );
}

function Opening({ score, name, ...props }: PageProps & { score: WarPoints; name: string }) {
  const { heading, around } = useFallbackFocus();
  const { catalogue, diplomacy, minute } = props;
  const rules = catalogue.conference?.rules;
  const early = score.openTick > minute * TICKS_PER_MINUTE;
  const least = Math.max(1, rules?.balance_minimum ?? 1);
  const behind = score.own - score.other < least;
  return (
    <section aria-label={t("diplomacy.peaceConference")} {...around}>
      <h3 ref={heading} tabIndex={-1}>
        {t("diplomacy.peaceConference")}
      </h3>
      <p>
        {rules
          ? t("diplomacy.howAConferenceGoesFor", { name, hours: describeHours(rules.hours) })
          : t("diplomacy.howAConferenceGoes", { name })}{" "}
        {t("diplomacy.theFightingGoesOnMeanwhile")}
      </p>
      {early && (
        <p>{t("diplomacy.youCanOpenOneIn", { openTick: timeTo(score.openTick, minute) })}</p>
      )}
      {behind && <p>{t("diplomacy.youMustBeWinningByAt", { least: points(least) })}</p>}
      {!early && !behind && (
        <div className="row">
          <button
            type="button"
            className="button"
            aria-disabled={diplomacy.opening}
            onClick={() => diplomacy.opening || diplomacy.openConference(score.nation)}
          >
            {t("diplomacy.openAPeaceConference")}
          </button>
          {diplomacy.opening && <span className="hint">{t("diplomacy.sent")}</span>}
        </div>
      )}
    </section>
  );
}

interface TalksProps extends PageProps {
  score: WarPoints;
  conference: PeaceConference;
  name: string;
}

/** The conference on an enemy. */
function Talks(props: TalksProps) {
  const { heading, around } = useFallbackFocus();
  const { conference, score, name, minute, own } = props;
  const mine = conference.parties.find((party) => party.nation === own);
  return (
    <section aria-label={t("diplomacy.peaceConference")} {...around}>
      <h3 ref={heading} tabIndex={-1}>
        {t("diplomacy.peaceConference")}
      </h3>
      <p>
        {t("diplomacy.hasAnotherToAnswerIfThey", {
          name,
          endTick: timeTo(conference.endTick, minute),
        })}
      </p>
      <p>{mine ? t("diplomacy.youTakePartSoYouHave") : t("diplomacy.youDoNotTakePartSo")}</p>
      <Parties {...props} />
      {mine || score.own > score.other ? (
        <DemandsForm {...props} mine={mine} />
      ) : (
        <p>{t("diplomacy.onlyThoseWhoAreWinningAgainst", { name })}</p>
      )}
    </section>
  );
}

/** Who demands what, and who would get it. */
function Parties({ conference, ...props }: PageProps & { conference: PeaceConference }) {
  const { catalogue, nationName, own } = props;
  const nameOf = (nation: string) => (nation === own ? t("diplomacy.you") : nationName(nation));
  return (
    <ul className="entries" aria-label={t("diplomacy.demands")}>
      {conference.parties.map(({ nation, provinces, money, moneyCost, moneyGranted }) => (
        <li key={nation}>
          <h4>{nameOf(nation)}</h4>
          {provinces.length === 0 && money === 0n && <p>{t("diplomacy.nothingButPeace")}</p>}
          <ul className="summary">
            {provinces.map(({ province, cost, granted }) => {
              const winner = winnerOf(province, conference);
              const what = t("diplomacy.withNote", {
                name: catalogue.province(province),
                note: points(cost),
              });
              return (
                <li key={province}>
                  {granted
                    ? what
                    : !winner
                      ? t("diplomacy.wouldNotBeGiven", { what })
                      : winner === own
                        ? t("diplomacy.wouldGoToYou", { what })
                        : t("diplomacy.wouldGoTo", { what, winner: nationName(winner) })}
                </li>
              );
            })}
            {money > 0n && (
              <li>
                {t(moneyGranted ? "diplomacy.withNote" : "diplomacy.wouldNotBePaid", {
                  name: formatMoney(money),
                  note: points(moneyCost),
                })}
              </li>
            )}
          </ul>
        </li>
      ))}
    </ul>
  );
}

/** The demands of the player, which replace those that stand. */
function DemandsForm({ mine, ...props }: TalksProps & { mine: ConferenceParty | undefined }) {
  const id = useId();
  const { conference, score, name, catalogue, diplomacy, provincesOf, minute } = props;
  const { nation } = conference;
  const { conference: data } = catalogue;
  // biome-ignore lint/correctness/useExhaustiveDependencies: what the map shows is read once a minute.
  const known = useMemo(() => provincesOf(nation), [nation, minute]);
  const draft =
    diplomacy.demands?.nation === nation
      ? diplomacy.demands
      : {
          nation,
          provinces: mine?.provinces.map(({ province }) => province) ?? [],
          money: mine?.money ? toText(mine.money) : "",
        };
  const change = (next: Partial<typeof draft>) => diplomacy.setDemands({ ...draft, ...next });
  const typed = draft.money.trim() === "" ? { amount: 0n } : parseAmount(draft.money);
  const wrong = "wrong" in typed ? typed.wrong : "";
  const money = "wrong" in typed ? 0n : typed.amount;
  // Those that the player has chosen stay, also if the map shows another owner by now.
  const all = [...new Set([...known, ...draft.provinces])].sort((a, b) =>
    compareTexts(catalogue.province(a), catalogue.province(b)),
  );
  const cost = (province: string) => costOf(province, mine, data, props);
  const total =
    data &&
    draft.provinces.reduce((sum, province) => sum + Number(cost(province)), 0) +
      costOfMoney(money, data);
  const balance = Math.max(0, score.own - score.other);
  const full = draft.provinces.length >= (data?.rules.provinces_maximum ?? Infinity);
  const busy = diplomacy.demanding;

  function submit(event: FormEvent) {
    event.preventDefault();
    if (!busy && !wrong) {
      diplomacy.demand(nation, draft.provinces, money);
    }
  }
  return (
    <form className="stack" noValidate onSubmit={submit} aria-label={t("diplomacy.yourDemands")}>
      <h4>{t("diplomacy.yourDemands")}</h4>
      <fieldset>
        <legend>{t("diplomacy.provincesOfThatYouKnow", { name })}</legend>
        {all.length === 0 && <p>{t("diplomacy.youKnowNoneOfTheirProvinces")}</p>}
        {all.map((province) => {
          const chosen = draft.provinces.includes(province);
          const price = cost(province);
          return (
            <label key={province} className="choice">
              <input
                type="checkbox"
                checked={chosen}
                disabled={full && !chosen}
                onChange={() =>
                  change({
                    provinces: chosen
                      ? draft.provinces.filter((key) => key !== province)
                      : [...draft.provinces, province],
                  })
                }
              />
              <span>
                {catalogue.province(province)}{" "}
                {price !== undefined && <span className="hint">{points(price)}</span>}
              </span>
            </label>
          );
        })}
        {all.length > 0 && (
          <p className="hint">{t("diplomacy.thesePointsTakeTheCapitalFor", { name })}</p>
        )}
        {full && <p className="hint">{t("diplomacy.youCanDemandNoMoreProvinces")}</p>}
      </fieldset>
      <div>
        <label htmlFor={id}>{t("diplomacy.howManyDucats")}</label>
        <input
          id={id}
          inputMode="decimal"
          autoComplete="off"
          value={draft.money}
          aria-invalid={wrong !== ""}
          aria-describedby={`${id}-hint`}
          onChange={(event) => change({ money: event.target.value })}
        />
        <div id={`${id}-hint`}>
          {wrong && <p className="blocked">{wrong}</p>}
          <p className="hint">
            {t("diplomacy.leaveItEmptyForNone")}{" "}
            {data &&
              t("diplomacy.eachOrPartOfThemCosts", {
                money: formatMoney(BigInt(data.rules.money_per_point)),
              })}
          </p>
        </div>
      </div>
      {total !== undefined && (
        <p className={total > balance ? "blocked" : undefined} role="status">
          {total > balance
            ? t("diplomacy.thisCostsAndYouHave", { total: points(total), balance })
            : t("diplomacy.thisCostsOfYourSoAre", {
                total,
                balance: points(balance),
                left: balance - total,
              })}
        </p>
      )}
      <p className="hint">
        {draft.provinces.length > 1 &&
          t("diplomacy.yourOrderCounts", {
            provinces: joined(draft.provinces.map(catalogue.province)),
          })}{" "}
        {t("diplomacy.ifYourPointsFallYourDemands")}
      </p>
      <div className="row">
        <button type="submit" className="button" aria-disabled={busy}>
          {mine ? t("diplomacy.changeYourDemands") : t("diplomacy.joinWithTheseDemands")}
        </button>
        {busy && <span className="hint">{t("diplomacy.sent")}</span>}
      </div>
    </form>
  );
}

/** The conference on the player's own nation, with what each answer means. */
export function OnUs(props: PageProps) {
  const conference = props.peaceTalks?.conferences.find(({ nation }) => nation === props.own);
  return conference ? <Answer {...props} conference={conference} /> : null;
}

function Answer({ conference, ...props }: PageProps & { conference: PeaceConference }) {
  const { catalogue, nationName, minute, diplomacy, economy } = props;
  const { revision, parties, endTick } = conference;
  const [asked, setAsked] = useState<{ accept: boolean; revision: number }>();
  // What the player was asked about accepting is not what they would sign any more.
  const changed = asked?.accept === true && asked.revision !== revision;
  const asking = changed ? undefined : asked;
  const heading = useFocusAfter(asking !== undefined);
  const rules = catalogue.conference?.rules;
  const winners = joined(parties.map(({ nation }) => nationName(nation)));
  const [agreed, silent] = [lossOf(conference, false), lossOf(conference, true)];
  const short = economy !== null && agreed.money > economy.finances.money;
  const busy = diplomacy.answeringConference;
  const said = ({ provinces, money }: Loss) =>
    joined([
      ...provinces.map(({ province, to }) =>
        t("diplomacy.to2", { province: catalogue.province(province), to: nationName(to) }),
      ),
      ...(money > 0n ? [formatMoney(money)] : []),
    ]);
  const [lostNow, lostLater] = [said(agreed), said(silent)];
  const accepting = lostNow
    ? t("diplomacy.youLoseAndHavePeace", { lost: lostNow, winners })
    : t("diplomacy.youHavePeaceAtOnce", { winners });
  const refusing = formatFacts(
    [
      t("diplomacy.theWarGoesOnAndYou"),
      rules &&
        t("diplomacy.nobodyCanOpenAnotherConferenceOn", {
          hours: describeHours(rules.refused_hours),
        }),
    ],
    " ",
  );
  const ended = timeTo(endTick, minute);
  const answer = (accept: boolean) => {
    setAsked(undefined);
    diplomacy.answerConference(accept, revision);
  };
  return (
    <section aria-label={t("diplomacy.peaceConferenceOnYou")} className="notice">
      <h3 ref={heading} tabIndex={-1}>
        {t("diplomacy.peaceConferenceOnYou")}
      </h3>
      <p>
        {t("diplomacy.wouldSettleTheWarWithYou", { winners, endTick: timeTo(endTick, minute) })}
      </p>
      <Parties {...props} conference={conference} />
      <dl className="facts">
        <dt>{t("diplomacy.ifYouAccept")}</dt>
        <dd>{accepting}</dd>
        <dt>{t("diplomacy.ifYouRefuse")}</dt>
        <dd>{refusing}</dd>
        <dt>{t("diplomacy.ifYouDoNothing")}</dt>
        <dd>
          {lostLater
            ? t("diplomacy.youLoseAndHavePeaceIn", { lost: lostLater, winners, time: ended })
            : t("diplomacy.youHavePeaceIn", { winners, time: ended })}{" "}
          {t("diplomacy.asTheTownsStandNow")}
        </dd>
      </dl>
      <p className="hint">{t("diplomacy.whoeverIsAtWarWithYou")}</p>
      {short && <p className="blocked">{t("diplomacy.youDoNotHaveTheMoney")}</p>}
      {changed && <p role="alert">{t("diplomacy.theDemandsHaveChangedReadThem")}</p>}
      {asking ? (
        <Question
          title={
            asking.accept ? t("diplomacy.acceptAllDemands") : t("diplomacy.refuseTheConference")
          }
          yes={asking.accept ? t("diplomacy.yesAccept") : t("diplomacy.yesRefuse")}
          no={t("diplomacy.notNow")}
          danger
          onYes={() => answer(asking.accept)}
          onNo={() => setAsked(undefined)}
        >
          <p>{asking.accept ? accepting : refusing}</p>
        </Question>
      ) : (
        <div className="row">
          {[true, false].map((accept) => (
            <button
              key={String(accept)}
              type="button"
              className="button quiet"
              aria-disabled={busy}
              onClick={() => busy || setAsked({ accept, revision })}
            >
              {accept ? t("diplomacy.accept") : t("diplomacy.refuse2")}{" "}
              <span className="unseen">{t("diplomacy.theDemands")}</span>
            </button>
          ))}
          {busy && <span className="hint">{t("diplomacy.sent")}</span>}
        </div>
      )}
    </section>
  );
}
