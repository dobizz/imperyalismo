import type { ReactNode } from "react";
import { type FormEvent, useId } from "react";
import { atStart, compareTexts, t } from "../../i18n";
import { Rich } from "../../i18n/Rich";
import {
  type Congress,
  type Resolution,
  ResolutionKind,
  type ResolutionResult,
  ResolutionVerdict,
} from "../../net/gen/imperyalismo/v1/congress_pb";
import { formatShare } from "../economy/amounts";
import { AboutNames } from "../encyclopedia/NameLink";
import { useFallbackFocus } from "../market/shared";
import { TICKS_PER_MINUTE } from "../technology/time";
import { type PageProps, timeTo } from "./shared";
import { describeResolution, signed } from "./words";

const { EMBARGO, CLAIM, CONDEMNATION } = ResolutionKind;

/** The vote of all nations: what is proposed, what is voted on, and what the last vote decided. */
export function CongressPage(props: PageProps) {
  const { congress, own } = props;
  if (!congress) {
    return <p>{t("diplomacy.thisMatchHasNoCongress")}</p>;
  }
  const { motion, inForce, last, session } = congress;
  const votes = congress.delegates.some(({ nation }) => nation === own);
  return (
    <>
      <Schedule {...props} congress={congress} />
      {inForce && <InForce {...props} congress={congress} law={inForce} />}
      {motion && <Vote {...props} congress={congress} motion={motion} />}
      {!motion && session > 0 && <Proposals {...props} congress={congress} votes={votes} />}
      {last && <LastResult {...props} last={last} />}
      <Delegates {...props} congress={congress} />
    </>
  );
}

type WithCongress = PageProps & { congress: Congress };

/** Whether there are too few nations left for a vote. */
const tooFew = ({ delegates }: Congress, { congress }: PageProps["catalogue"]) =>
  congress !== undefined && delegates.length < congress.nations_minimum;

function Schedule({ congress, catalogue, minute, own }: WithCongress) {
  const { session, voteTick, decideTick, motion, delegates } = congress;
  const rules = catalogue.congress;
  return (
    <section aria-label={t("diplomacy.congress")}>
      <h3>{t("diplomacy.congress")}</h3>
      {session === 0 ? (
        <p>{t("diplomacy.noOtherCongressFollowsBeforeThe")}</p>
      ) : motion ? (
        <p>
          {t("diplomacy.theCongressVotesTheResultFollows", {
            decideTick: timeTo(decideTick, minute),
          })}
        </p>
      ) : voteTick >= minute * TICKS_PER_MINUTE ? (
        <p>
          {t("diplomacy.nationsCanProposeResolutionsForAnother", {
            voteTick: timeTo(voteTick, minute),
          })}
        </p>
      ) : (
        <p>{t("diplomacy.thereIsNothingToVoteOn", { decideTick: timeTo(decideTick, minute) })}</p>
      )}
      <p className="hint">
        {rules && t("diplomacy.theNationsVoteEveryYearsOf", { years: rules.years })}{" "}
        {rules
          ? t("diplomacy.aNationHasAsManyVotesAtLeast", { least: rules.votes_minimum })
          : t("diplomacy.aNationHasAsManyVotes")}{" "}
        {t("diplomacy.aResolutionNeedsMoreVotesFor")}
      </p>
      {rules && tooFew(congress, catalogue) && (
        <p className="blocked">
          {t("diplomacy.thereIsNoVoteWithFewer", { least: rules.nations_minimum })}
        </p>
      )}
      {!delegates.some(({ nation }) => nation === own) && (
        <p>{t("diplomacy.yourNationHasNoVote")}</p>
      )}
    </section>
  );
}

/** What a resolution of a kind means, for whoever has to decide about it. `onUs` says that it is about the player. */
function effectOf(
  kind: ResolutionKind,
  { catalogue }: Pick<PageProps, "catalogue">,
  onUs = false,
): string {
  const rules = catalogue.congress;
  switch (kind) {
    case EMBARGO:
      return onUs
        ? t("diplomacy.nobodyTradesWithYou")
        : t("diplomacy.untilTheNextCongressHasVoted");
    case CLAIM:
      return rules
        ? t("diplomacy.theClaimCostsPercent", { percent: formatShare(10 * rules.claim_percent) })
        : t("diplomacy.untilTheNextCongressHasVoted2");
    case CONDEMNATION: {
      if (!rules) {
        return onUs ? t("diplomacy.youLoseReputation") : t("diplomacy.theyLoseReputation");
      }
      const points = signed(rules.reputation_condemned);
      return onUs
        ? t("diplomacy.youLoseReputationOf", { points })
        : t("diplomacy.theyLoseReputationOf", { points });
    }
    default:
      return "";
  }
}

function InForce({ congress, law, minute, ...props }: WithCongress & { law: Resolution }) {
  return (
    <section aria-label={t("diplomacy.inForce")}>
      <h3>{t("diplomacy.inForce")}</h3>
      <p className={law.nation === props.own ? "blocked" : undefined}>
        {t("diplomacy.forAnother", {
          law: atStart(describeResolution(law, props, props.own)),
          time: timeTo(congress.untilTick, minute),
        })}
      </p>
      <p className="hint">{effectOf(law.kind, props, law.nation === props.own)}</p>
    </section>
  );
}

function Vote({ congress, motion, ...props }: WithCongress & { motion: Resolution }) {
  const { heading, around } = useFallbackFocus();
  const { own, nationName, diplomacy } = props;
  const { favour, mayVote, silentFavour, session } = congress;
  const [ally, enemy] = [nationName(motion.proposer), nationName(motion.nation)];
  const busy = diplomacy.voting;
  return (
    <section aria-label={t("diplomacy.theVote")} {...around}>
      <h3 ref={heading} tabIndex={-1}>
        {t("diplomacy.theVote")}
      </h3>
      <p className={motion.nation === own ? "blocked" : undefined}>
        <ProposedBy
          who={motion.proposer === own ? undefined : nationName(motion.proposer)}
          resolution={<strong>{atStart(describeResolution(motion, props, own))}</strong>}
        />
      </p>
      <p className="hint">{effectOf(motion.kind, props, motion.nation === own)}</p>
      {motion.proposer === own && <p>{t("diplomacy.youVoteForItBecauseYou")}</p>}
      {motion.nation === own && <p>{t("diplomacy.youVoteAgainstItBecauseIt")}</p>}
      {mayVote && (
        <>
          <p role="status">
            {favour === undefined
              ? silentFavour
                ? t("diplomacy.silenceIsFor", { ally, enemy })
                : t("diplomacy.silenceIsAgainst", { ally, enemy })
              : favour
                ? t("diplomacy.youHaveVotedForIt")
                : t("diplomacy.youHaveVotedAgainstIt")}
          </p>
          <div className="row">
            {[true, false].map((choice) => {
              const chosen = favour === choice;
              return (
                <button
                  key={String(choice)}
                  type="button"
                  className="button quiet"
                  aria-pressed={chosen}
                  aria-disabled={busy}
                  onClick={() => busy || chosen || diplomacy.castVote(session, choice)}
                >
                  {choice ? t("diplomacy.voteForIt") : t("diplomacy.voteAgainstIt")}
                </button>
              );
            })}
            {busy && <span className="hint">{t("diplomacy.sent")}</span>}
          </div>
        </>
      )}
      <p className="hint">{t("diplomacy.nobodySeesHowOthersVoteUntil")}</p>
    </section>
  );
}

function Proposals({ congress, votes, ...props }: WithCongress & { votes: boolean }) {
  const { heading, around } = useFallbackFocus();
  const { own, nationName, diplomacy, minute } = props;
  const { proposals, voteTick } = congress;
  const mine = proposals.some(({ proposer }) => proposer === own);
  const open = voteTick >= minute * TICKS_PER_MINUTE;
  const busy = diplomacy.resolving;
  if (!open) {
    return null;
  }
  return (
    <section aria-label={t("diplomacy.resolutions")} {...around}>
      <h3 ref={heading} tabIndex={-1}>
        {t("diplomacy.resolutions")}
      </h3>
      {proposals.length === 0 && !busy && <p>{t("diplomacy.nobodyHasProposedAnythingYet")}</p>}
      <ol className="entries">
        {proposals.map((one, place) => (
          <li key={one.proposer}>
            <p className={one.nation === own ? "blocked" : undefined}>
              <ProposedBy
                who={one.proposer === own ? undefined : nationName(one.proposer)}
                resolution={atStart(describeResolution(one, props, own))}
              />
              {place === 0 && !tooFew(congress, props.catalogue) && (
                <strong> {t("diplomacy.thisOneWouldComeToA")}</strong>
              )}
            </p>
            {one.proposer === own && (
              <button
                type="button"
                className="button quiet"
                aria-disabled={busy}
                onClick={() => busy || diplomacy.withdrawResolution()}
              >
                {t("diplomacy.withdrawYourResolution")}
              </button>
            )}
          </li>
        ))}
      </ol>
      <p className="hint">{t("diplomacy.firstComesTheNationThatHas")}</p>
      {votes && <ResolutionForm {...props} congress={congress} mine={mine} />}
    </section>
  );
}

const KINDS = [
  [EMBARGO, t("diplomacy.anEmbargoOnANation")],
  [CLAIM, t("diplomacy.aClaimToAProvince")],
  [CONDEMNATION, t("diplomacy.aCondemnationOfANation")],
] as const;

function ResolutionForm({ congress, mine, ...props }: WithCongress & { mine: boolean }) {
  const id = useId();
  const { diplomacy, catalogue, nationName, own } = props;
  const { resolution: draft, setResolution: change, resolving: busy } = diplomacy;
  const claims = congress.claims.map(({ province, nation }) => ({
    key: province,
    name: t("diplomacy.heldBy", {
      province: catalogue.province(province),
      nation: nationName(nation),
    }),
  }));
  const nations = congress.delegates
    .filter(({ nation }) => nation !== own)
    .map(({ nation }) => ({ key: nation, name: nationName(nation) }));
  const claiming = draft.kind === CLAIM;
  const choices = (claiming ? claims : nations).sort((a, b) => compareTexts(a.name, b.name));
  // What was chosen may not be there any more.
  const wanted = claiming ? draft.province : draft.nation;
  const chosen = choices.some(({ key }) => key === wanted) ? wanted : "";
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!busy && chosen) {
      diplomacy.proposeResolution();
    }
  };
  return (
    <form className="stack" onSubmit={submit} aria-label={t("diplomacy.yourResolution")}>
      <fieldset>
        <legend>
          {mine ? t("diplomacy.proposeSomethingElseInstead") : t("diplomacy.proposeAResolution")}
        </legend>
        {KINDS.map(([kind, name]) => (
          <label key={kind} className="choice">
            <input
              type="radio"
              name={id}
              checked={draft.kind === kind}
              onChange={() => change({ ...draft, kind })}
            />
            <span>{name}</span>
          </label>
        ))}
      </fieldset>
      <p className="hint">{effectOf(draft.kind, props)}</p>
      {claiming && claims.length === 0 ? (
        <p>{t("diplomacy.youHaveNoClaimOneIs")}</p>
      ) : (
        <div>
          <label htmlFor={`${id}-choice`}>
            {claiming ? t("diplomacy.whichProvince") : t("diplomacy.whichNation")}
          </label>
          <select
            id={`${id}-choice`}
            required
            value={chosen}
            onChange={(event) =>
              change({ ...draft, [claiming ? "province" : "nation"]: event.target.value })
            }
          >
            <option value="">{t("diplomacy.chooseOne")}</option>
            {choices.map(({ key, name }) => (
              <option key={key} value={key}>
                {name}
              </option>
            ))}
          </select>
          <AboutNames text={choices.find(({ key }) => key === chosen)?.name ?? ""} />
        </div>
      )}
      <p className="hint">
        {t("diplomacy.everyNationSeesYourResolutionAnd")}{" "}
        {claiming && t("diplomacy.soAllLearnWhoHoldsThat")}
      </p>
      <div className="row">
        <button type="submit" className="button" aria-disabled={busy || !chosen}>
          {t("diplomacy.proposeIt")}
        </button>
        {busy && <span className="hint">{t("diplomacy.sent")}</span>}
      </div>
    </form>
  );
}

/** The last resolution and what became of it, in a sentence. */
function describeVerdict(verdict: ResolutionVerdict, resolution: string): string {
  switch (verdict) {
    case ResolutionVerdict.ADOPTED:
      return t("diplomacy.wasAdopted", { resolution });
    case ResolutionVerdict.REJECTED:
      return t("diplomacy.wasRejected", { resolution });
    default:
      return t("diplomacy.cameToNoResultBecauseA", { resolution });
  }
}

function LastResult({ last, ...props }: PageProps & { last: ResolutionResult }) {
  const { nationName, own } = props;
  const { resolution, verdict, votes } = last;
  const sideOf = (favour: boolean) => {
    const side = votes.filter((one) => one.favour === favour);
    return { side, sum: side.reduce((sum, one) => sum + one.votes, 0) };
  };
  return (
    <section aria-label={t("diplomacy.theLastVote")}>
      <h3>{t("diplomacy.theLastVote")}</h3>
      <p>
        {resolution &&
          describeVerdict(verdict, atStart(describeResolution(resolution, props, own)))}
      </p>
      {votes.length > 0 && (
        <dl className="facts">
          {[true, false].map((favour) => {
            const { side, sum } = sideOf(favour);
            return (
              <div key={String(favour)} className="fact-row">
                <dt>
                  {favour
                    ? t("diplomacy.votesFor", { votes: sum })
                    : t("diplomacy.votesAgainst", { votes: sum })}
                </dt>
                <dd>
                  <ul className="summary">
                    {side.map(({ nation, votes }) => (
                      <li key={nation}>
                        {t("diplomacy.nationWith", {
                          nation: nation === own ? t("diplomacy.you") : nationName(nation),
                          what: votes,
                        })}
                      </li>
                    ))}
                  </ul>
                </dd>
              </div>
            );
          })}
        </dl>
      )}
    </section>
  );
}

function Delegates({ congress, nationName, own }: WithCongress) {
  const list = [...congress.delegates].sort(
    (a, b) => b.votes - a.votes || compareTexts(nationName(a.nation), nationName(b.nation)),
  );
  return (
    <section aria-label={t("diplomacy.votesOfTheNations")}>
      <h3>{t("diplomacy.votesOfTheNations")}</h3>
      <ul className="summary">
        {list.map(({ nation, votes, wins }) => (
          <li key={nation}>
            {t(wins > 0 ? "diplomacy.votesAndWins" : "diplomacy.votes", {
              nation: nation === own ? t("diplomacy.you") : nationName(nation),
              votes,
              wins,
            })}
          </li>
        ))}
      </ul>
    </section>
  );
}

/** A resolution with the nation that proposed it, or undefined for the player's own. */
function ProposedBy({ who, resolution }: { who: string | undefined; resolution: ReactNode }) {
  return who === undefined ? (
    <Rich text="diplomacy.proposedByYou" values={{ resolution }} />
  ) : (
    <Rich text="diplomacy.proposedBy" values={{ resolution, nation: who }} />
  );
}
