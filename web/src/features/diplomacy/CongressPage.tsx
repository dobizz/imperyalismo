import { type FormEvent, useId } from "react";
import {
  type Congress,
  type Resolution,
  ResolutionKind,
  type ResolutionResult,
  ResolutionVerdict,
} from "../../net/gen/imperyalismo/v1/congress_pb";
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
    return <p>This match has no Congress.</p>;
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

const count = (votes: number) => (votes === 1 ? "1 vote" : `${votes} votes`);
const sentence = (words: string) => `${words.charAt(0).toUpperCase()}${words.slice(1)}`;

/** Whether there are too few nations left for a vote. */
const tooFew = ({ delegates }: Congress, { congress }: PageProps["catalogue"]) =>
  congress !== undefined && delegates.length < congress.nations_minimum;

function Schedule({ congress, catalogue, minute, own }: WithCongress) {
  const { session, voteTick, decideTick, motion, delegates } = congress;
  const rules = catalogue.congress;
  return (
    <section aria-label="Congress">
      <h3>Congress</h3>
      {session === 0 ? (
        <p>No other Congress follows before the match ends.</p>
      ) : motion ? (
        <p>The Congress votes. The result follows in {timeTo(decideTick, minute)}.</p>
      ) : voteTick >= minute * TICKS_PER_MINUTE ? (
        <p>
          Nations can propose resolutions for another {timeTo(voteTick, minute)}. Then one of them
          comes to a vote.
        </p>
      ) : (
        <p>
          There is nothing to vote on this time. Nations can propose resolutions again in{" "}
          {timeTo(decideTick, minute)}.
        </p>
      )}
      <p className="hint">
        {rules && `The nations vote every ${rules.years} years of the game. `}A nation has as many
        votes as reputation{rules && `, but at least ${rules.votes_minimum}`}. A resolution needs
        more votes for it than against it, and takes effect at once.
      </p>
      {rules && tooFew(congress, catalogue) && (
        <p className="blocked">
          There is no vote with fewer than {rules.nations_minimum} nations of players.
        </p>
      )}
      {!delegates.some(({ nation }) => nation === own) && <p>Your nation has no vote.</p>}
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
      return `Until the next Congress has voted, no nation of a player trades with ${onUs ? "you" : "them"}. Treaties and relations stay as they are, goods under way arrive, and minor nations may still trade.`;
    case CLAIM:
      return `Until the next Congress has voted, the province costs the claimant ${
        rules ? `only ${rules.claim_percent}% of its points` : "fewer points"
      } in a peace conference. It does not change hands by itself.`;
    case CONDEMNATION:
      return `${onUs ? "You" : "They"} lose reputation${
        rules ? ` (${signed(rules.reputation_condemned)})` : ""
      }, and with it votes, once.`;
    default:
      return "";
  }
}

function InForce({ congress, law, minute, ...props }: WithCongress & { law: Resolution }) {
  return (
    <section aria-label="In force">
      <h3>In force</h3>
      <p className={law.nation === props.own ? "blocked" : undefined}>
        {sentence(describeResolution(law, props, props.own))}, for another{" "}
        {timeTo(congress.untilTick, minute)}.
      </p>
      <p className="hint">{effectOf(law.kind, props, law.nation === props.own)}</p>
    </section>
  );
}

function Vote({ congress, motion, ...props }: WithCongress & { motion: Resolution }) {
  const { heading, around } = useFallbackFocus();
  const { own, nationName, diplomacy } = props;
  const { favour, mayVote, silentFavour, session } = congress;
  const by = motion.proposer === own ? "you" : nationName(motion.proposer);
  const [ally, enemy] = [nationName(motion.proposer), nationName(motion.nation)];
  const busy = diplomacy.voting;
  return (
    <section aria-label="The vote" {...around}>
      <h3 ref={heading} tabIndex={-1}>
        The vote
      </h3>
      <p className={motion.nation === own ? "blocked" : undefined}>
        <strong>{sentence(describeResolution(motion, props, own))}</strong>, proposed by {by}.
      </p>
      <p className="hint">{effectOf(motion.kind, props, motion.nation === own)}</p>
      {motion.proposer === own && <p>You vote for it, because you proposed it.</p>}
      {motion.nation === own && <p>You vote against it, because it is about you.</p>}
      {mayVote && (
        <>
          <p role="status">
            {favour === undefined
              ? `You have not voted. If you stay silent, your nation votes ${
                  silentFavour ? "for" : "against"
                } it, because its relation with ${ally} is ${silentFavour ? "better than" : "no better than"} that with ${enemy}.`
              : `You have voted ${favour ? "for" : "against"} it. You can change that until the end.`}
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
                  {choice ? "Vote for it" : "Vote against it"}
                </button>
              );
            })}
            {busy && <span className="hint">Sent…</span>}
          </div>
        </>
      )}
      <p className="hint">
        Nobody sees how others vote until the result, which names the vote of every nation.
      </p>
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
    <section aria-label="Resolutions" {...around}>
      <h3 ref={heading} tabIndex={-1}>
        Resolutions
      </h3>
      {proposals.length === 0 && <p>Nobody has proposed anything yet.</p>}
      <ol className="entries">
        {proposals.map((one, place) => (
          <li key={one.proposer}>
            <p className={one.nation === own ? "blocked" : undefined}>
              {sentence(describeResolution(one, props, own))}, proposed by{" "}
              {one.proposer === own ? "you" : nationName(one.proposer)}.
              {place === 0 && !tooFew(congress, props.catalogue) && (
                <strong> This one would come to a vote now.</strong>
              )}
            </p>
            {one.proposer === own && (
              <button
                type="button"
                className="button quiet"
                aria-disabled={busy}
                onClick={() => busy || diplomacy.withdrawResolution()}
              >
                Withdraw your resolution
              </button>
            )}
          </li>
        ))}
      </ol>
      <p className="hint">
        First comes the nation that has brought the fewest resolutions to a vote, then the one with
        the highest reputation.
      </p>
      {votes && <ResolutionForm {...props} congress={congress} mine={mine} />}
    </section>
  );
}

const KINDS = [
  [EMBARGO, "An embargo on a nation"],
  [CLAIM, "A claim to a province"],
  [CONDEMNATION, "A condemnation of a nation"],
] as const;

function ResolutionForm({ congress, mine, ...props }: WithCongress & { mine: boolean }) {
  const id = useId();
  const { diplomacy, catalogue, nationName, own } = props;
  const { resolution: draft, setResolution: change, resolving: busy } = diplomacy;
  const claims = congress.claims.map(({ province, nation }) => ({
    key: province,
    name: `${catalogue.province(province)}, held by ${nationName(nation)}`,
  }));
  const nations = congress.delegates
    .filter(({ nation }) => nation !== own)
    .map(({ nation }) => ({ key: nation, name: nationName(nation) }));
  const claiming = draft.kind === CLAIM;
  const choices = (claiming ? claims : nations).sort((a, b) => a.name.localeCompare(b.name));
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
    <form className="stack" onSubmit={submit} aria-label="Your resolution">
      <fieldset>
        <legend>{mine ? "Propose something else instead" : "Propose a resolution"}</legend>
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
        <p>
          You have no claim. One is to a province that was yours at the start or that was taken from
          you, while the nation of another player holds it as far as you know.
        </p>
      ) : (
        <div>
          <label htmlFor={`${id}-choice`}>{claiming ? "Which province" : "Which nation"}</label>
          <select
            id={`${id}-choice`}
            required
            value={chosen}
            onChange={(event) =>
              change({ ...draft, [claiming ? "province" : "nation"]: event.target.value })
            }
          >
            <option value="">Choose one</option>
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
        Every nation sees your resolution, and who proposed it.
        {claiming && " So all learn who holds that province."}
      </p>
      <div className="row">
        <button type="submit" className="button" aria-disabled={busy || !chosen}>
          Propose it
        </button>
        {busy && <span className="hint">Sent…</span>}
      </div>
    </form>
  );
}

const VERDICTS: Partial<Record<ResolutionVerdict, string>> = {
  [ResolutionVerdict.ADOPTED]: "was adopted",
  [ResolutionVerdict.REJECTED]: "was rejected",
};

function LastResult({ last, ...props }: PageProps & { last: ResolutionResult }) {
  const { nationName, own } = props;
  const { resolution, verdict, votes } = last;
  const sideOf = (favour: boolean) => {
    const side = votes.filter((one) => one.favour === favour);
    return { side, sum: side.reduce((sum, one) => sum + one.votes, 0) };
  };
  return (
    <section aria-label="The last vote">
      <h3>The last vote</h3>
      <p>
        {resolution && sentence(describeResolution(resolution, props, own))}{" "}
        {VERDICTS[verdict] ??
          "came to no result, because a nation in it lost the game or too few were left"}
        .
      </p>
      {votes.length > 0 && (
        <dl className="facts">
          {[true, false].map((favour) => {
            const { side, sum } = sideOf(favour);
            return (
              <div key={String(favour)} className="fact-row">
                <dt>
                  {favour ? "For" : "Against"}: {count(sum)}
                </dt>
                <dd>
                  <ul className="summary">
                    {side.map(({ nation, votes }) => (
                      <li key={nation}>
                        {nation === own ? "You" : nationName(nation)}: {votes}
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
    (a, b) => b.votes - a.votes || nationName(a.nation).localeCompare(nationName(b.nation)),
  );
  return (
    <section aria-label="Votes of the nations">
      <h3>Votes of the nations</h3>
      <ul className="summary">
        {list.map(({ nation, votes, wins }) => (
          <li key={nation}>
            {nation === own ? "You" : nationName(nation)}: {count(votes)}
            {wins > 0 && `, ${wins} ${wins === 1 ? "resolution" : "resolutions"} won`}
          </li>
        ))}
      </ul>
    </section>
  );
}
