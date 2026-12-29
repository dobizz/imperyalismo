/** How the wars of the player stand, and the peace conferences that settle them. */
import { type FormEvent, useId, useMemo, useState } from "react";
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

const points = (n: number) => (n === 1 ? "1 point" : `${n} points`);

/** What the points of both sides mean, in a sentence. */
function describeBalance({ own, other }: WarPoints, name: string): string {
  if (own === other) {
    return "Neither side is ahead.";
  }
  return own > other
    ? `You are winning by ${points(own - other)}. That is what you can demand in a peace conference.`
    : `${name} is winning by ${points(other - own)}, and can demand that much of you.`;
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
      <section aria-label="The war">
        <h3>The war</h3>
        <dl className="facts">
          <dt>Your war points</dt>
          <dd>{score.own}</dd>
          <dt>Those of {name}</dt>
          <dd>{score.other}</dd>
        </dl>
        <p>{describeBalance(score, name)}</p>
        {rules && (
          <p className="hint">
            A side gets a few points for each enemy unit that it destroys, {rules.points_town} for a
            town and {rules.points_capital} for the capital, and at most {rules.points_maximum}. The
            points for a town are gone when it is lost again.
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
    <section aria-label="Peace conference" {...around}>
      <h3 ref={heading} tabIndex={-1}>
        Peace conference
      </h3>
      <p>
        In a conference, all who are winning against {name} settle the war together. They demand
        provinces and money for their points, and {name} accepts, refuses, or stays silent
        {rules && ` for ${describeHours(rules.hours)}`}. The fighting goes on meanwhile.
      </p>
      {early && <p>You can open one in {timeTo(score.openTick, minute)}.</p>}
      {behind && <p>You must be winning by at least {points(least)} to open one.</p>}
      {!early && !behind && (
        <div className="row">
          <button
            type="button"
            className="button"
            aria-disabled={diplomacy.opening}
            onClick={() => diplomacy.opening || diplomacy.openConference(score.nation)}
          >
            Open a peace conference
          </button>
          {diplomacy.opening && <span className="hint">Sent…</span>}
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
    <section aria-label="Peace conference" {...around}>
      <h3 ref={heading} tabIndex={-1}>
        Peace conference
      </h3>
      <p>
        {name} has another {timeTo(conference.endTick, minute)} to answer. If they stay silent, all
        who take part have peace, and each keeps only the provinces that it both demands and
        occupies then.
      </p>
      <p>
        {mine
          ? "You take part, so you have peace when it ends, unless they refuse."
          : "You do not take part, so your war goes on whatever comes of it."}
      </p>
      <Parties {...props} />
      {mine || score.own > score.other ? (
        <DemandsForm {...props} mine={mine} />
      ) : (
        <p>Only those who are winning against {name} can join.</p>
      )}
    </section>
  );
}

/** Who demands what, and who would get it. */
function Parties({ conference, ...props }: PageProps & { conference: PeaceConference }) {
  const { catalogue, nationName, own } = props;
  const nameOf = (nation: string) => (nation === own ? "You" : nationName(nation));
  return (
    <ul className="entries" aria-label="Demands">
      {conference.parties.map(({ nation, provinces, money, moneyCost, moneyGranted }) => (
        <li key={nation}>
          <h4>{nameOf(nation)}</h4>
          {provinces.length === 0 && money === 0n && <p>Nothing but peace.</p>}
          <ul className="summary">
            {provinces.map(({ province, cost, granted }) => {
              const winner = winnerOf(province, conference);
              const fate = granted
                ? ""
                : winner
                  ? `: would go to ${winner === own ? "you" : nationName(winner)}`
                  : ": would not be given";
              return (
                <li key={province}>
                  {catalogue.province(province)} ({points(cost)}){fate}
                </li>
              );
            })}
            {money > 0n && (
              <li>
                {formatMoney(money)} ({points(moneyCost)}){!moneyGranted && ": would not be paid"}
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
    catalogue.province(a).localeCompare(catalogue.province(b)),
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
    <form className="stack" noValidate onSubmit={submit} aria-label="Your demands">
      <h4>Your demands</h4>
      <fieldset>
        <legend>Provinces of {name} that you know</legend>
        {all.length === 0 && <p>You know none of their provinces.</p>}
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
          <p className="hint">
            These points take the capital for the one of the start. If {name} has moved it, the
            server counts the capital of now.
          </p>
        )}
        {full && <p className="hint">You can demand no more provinces than these.</p>}
      </fieldset>
      <div>
        <label htmlFor={id}>How many ducats</label>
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
            Leave it empty for none.
            {data &&
              ` Each ${formatMoney(BigInt(data.rules.money_per_point))}, or part of them, costs 1 point.`}
          </p>
        </div>
      </div>
      {total !== undefined && (
        <p className={total > balance ? "blocked" : undefined} role="status">
          {total > balance
            ? `This costs ${points(total)}, and you have ${balance}.`
            : `This costs ${total} of your ${points(balance)}, so ${balance - total} are left.`}
        </p>
      )}
      <p className="hint">
        {draft.provinces.length > 1 &&
          `Your order counts: ${joined(draft.provinces.map(catalogue.province))}. `}
        If your points fall, your demands are dropped until the rest fits: first the money, then the
        province that you chose last.
      </p>
      <div className="row">
        <button type="submit" className="button" aria-disabled={busy}>
          {mine ? "Change your demands" : "Join with these demands"}
        </button>
        {busy && <span className="hint">Sent…</span>}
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
  const lose = ({ provinces, money }: Loss) =>
    provinces.length === 0 && money === 0n
      ? "You lose nothing"
      : `You lose ${joined([
          ...provinces.map(
            ({ province, to }) => `${catalogue.province(province)} to ${nationName(to)}`,
          ),
          ...(money > 0n ? [formatMoney(money)] : []),
        ])}`;
  const accepting = `${lose(agreed)}, and have peace with ${winners} at once.`;
  const refusing = `The war goes on, and you lose nothing by it.${
    rules
      ? ` Nobody can open another conference on you for ${describeHours(rules.refused_hours)}.`
      : ""
  }`;
  const answer = (accept: boolean) => {
    setAsked(undefined);
    diplomacy.answerConference(accept, revision);
  };
  return (
    <section aria-label="Peace conference on you" className="notice">
      <h3 ref={heading} tabIndex={-1}>
        Peace conference on you
      </h3>
      <p>
        {winners} would settle the war with you. You have another {timeTo(endTick, minute)} to
        answer.
      </p>
      <Parties {...props} conference={conference} />
      <dl className="facts">
        <dt>If you accept</dt>
        <dd>{accepting}</dd>
        <dt>If you refuse</dt>
        <dd>{refusing}</dd>
        <dt>If you do nothing</dt>
        <dd>
          {lose(silent)}, and have peace with {winners} in {timeTo(endTick, minute)}. As the towns
          stand now, that is: each of them gets what it demands and occupies at the end, and no
          money.
        </dd>
      </dl>
      <p className="hint">Whoever is at war with you and does not take part stays at war.</p>
      {short && <p className="blocked">You do not have the money to accept.</p>}
      {changed && <p role="alert">The demands have changed. Read them again.</p>}
      {asking ? (
        <Question
          title={asking.accept ? "Accept all demands?" : "Refuse the conference?"}
          yes={asking.accept ? "Yes, accept" : "Yes, refuse"}
          no="Not now"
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
              {accept ? "Accept" : "Refuse"} <span className="unseen">the demands</span>
            </button>
          ))}
          {busy && <span className="hint">Sent…</span>}
        </div>
      )}
    </section>
  );
}
