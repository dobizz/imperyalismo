import { type FormEvent, useId, useState } from "react";
import {
  MinorFate,
  type MinorNation,
  SolvencyStage,
  SuitorRank,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { formatMoney } from "../economy/amounts";
import { AboutNames } from "../encyclopedia/NameLink";
import { useFallbackFocus } from "../market/shared";
import { War } from "./PeacePage";
import { Causes, type PageProps } from "./shared";
import { isWarWith, relationOf, stateOf } from "./standing";
import { signed } from "./words";

const FATES: Readonly<Record<MinorFate, string>> = {
  [MinorFate.UNSPECIFIED]: "",
  [MinorFate.JOINED_VIEWER]: "It has joined your nation.",
  [MinorFate.JOINED_OTHER]: "It has joined another nation.",
  [MinorFate.GONE]: "It is no more.",
};

/** Money comes in thousandths, and a subsidy in whole ducats. */
const ducats = (amount: number) => formatMoney(BigInt(amount) * 1000n);

const favourOf = ({ favour }: MinorNation, { catalogue }: PageProps) =>
  catalogue.minor ? `${favour} of ${catalogue.minor.joins}` : String(favour);

/** How the player stands next to the other nations that court it. */
function rankOf({ rank, favour }: MinorNation): string {
  switch (rank) {
    case SuitorRank.AHEAD:
      return "You are ahead: no other nation has as much favour.";
    case SuitorRank.BEHIND:
      return "You are behind: another nation has more favour.";
    case SuitorRank.EQUAL:
      return favour > 0
        ? "You are equal: another nation has as much favour, and none has more."
        : "No nation has its favour yet.";
    default:
      return "";
  }
}

const describeKind = (nation: string, { eliminated }: PageProps) =>
  eliminated.has(nation) ? "Minor nation, since its player lost the game" : "Minor nation";

/** The minor nations that the player knows, in a group of their own. */
export function MinorNations(props: PageProps) {
  const { minorNations, nationName, diplomacy } = props;
  const { heading, around } = useFallbackFocus();
  if (minorNations.size === 0) {
    return null;
  }
  const list = [...minorNations.values()].sort((a, b) =>
    nationName(a.nation).localeCompare(nationName(b.nation)),
  );
  return (
    <section aria-label="Minor nations" {...around}>
      <h3 ref={heading} tabIndex={-1}>
        Minor nations
      </h3>
      <p className="hint">No player leads these. They join the nation that courts them best.</p>
      <ul className="entries">
        {list.map((minor) => {
          const { nation, fate, subsidy } = minor;
          const state = stateOf(nation, props);
          return (
            <li key={nation}>
              <button type="button" className="link" onClick={() => diplomacy.setNation(nation)}>
                {nationName(nation)}
              </button>{" "}
              <span className="hint">{describeKind(nation, props)}</span>{" "}
              <AboutNames text={nationName(nation)} />
              {fate !== MinorFate.UNSPECIFIED ? (
                <p>{FATES[fate]}</p>
              ) : (
                <>
                  <p>
                    Favour: {favourOf(minor, props)}. {rankOf(minor)}
                    {subsidy > 0 && ` You pay ${ducats(subsidy)} an hour.`}
                  </p>
                  {state && <p className={state.threat ? "blocked" : undefined}>{state.words}</p>}
                </>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}

/** One minor nation: its favour, the subsidy, war and peace. It signs no treaty but peace, and nobody writes to it. */
export function Minor({ minor, ...props }: PageProps & { minor: MinorNation }) {
  const { nation, fate } = minor;
  const { diplomacy, nationName, relations } = props;
  const { heading, around } = useFallbackFocus();
  const name = nationName(nation);
  const free = fate === MinorFate.UNSPECIFIED;
  const war = isWarWith(nation, props);
  const state = free && stateOf(nation, props);
  const relation = relations.get(nation);
  return (
    <>
      <section aria-label={name} {...around}>
        <h3 ref={heading} tabIndex={-1}>
          {name}
        </h3>
        <p className="hint">{describeKind(nation, props)}</p>
        <div className="row">
          <button type="button" className="button quiet" onClick={() => diplomacy.setNation("")}>
            All nations
          </button>
          {free && !war && (
            <button
              type="button"
              className="button danger"
              onClick={() => diplomacy.askWar(nation)}
            >
              Declare war
            </button>
          )}
          {free && war && (
            <button
              type="button"
              className="button"
              aria-disabled={diplomacy.proposing}
              onClick={() => diplomacy.proposing || diplomacy.offerPeace(nation)}
            >
              Make peace
            </button>
          )}
        </div>
        {!free && <p>{FATES[fate]}</p>}
        {state && <p className={state.threat ? "blocked" : undefined}>{state.words}</p>}
        {free && war && (
          <p className="hint">
            It accepts peace at once, if nothing else is asked. Everybody keeps the provinces that
            they own.
          </p>
        )}
        {free && relation && (
          <div>
            <p>Relation: {relationOf(relation, props)}.</p>
            <Causes title={`Why your relation with ${name} is so`} causes={relation.causes} />
          </div>
        )}
      </section>
      {free && war && <War {...props} nation={nation} />}
      {free && <Favour {...props} minor={minor} />}
      {free && !war && <Subsidy {...props} minor={minor} name={name} />}
    </>
  );
}

function Favour({ minor, ...props }: PageProps & { minor: MinorNation }) {
  const { minor: rules } = props.catalogue;
  const against = obstacles(minor, props);
  return (
    <section aria-label="Favour">
      <h3>Favour</h3>
      <p>
        Favour for you: {favourOf(minor, props)}. In the last hour: {signed(minor.change)}.
      </p>
      <p>{rankOf(minor)}</p>
      {rules && (
        <p className="hint">
          At {rules.joins} it joins your nation with its land, if you are ahead of all others that
          it would join. Favour rises with a subsidy and with trade: a point for every{" "}
          {ducats(rules.trade_per_point)} of goods, at most one an hour. An hour without a rise
          costs {rules.decay}. A province taken from another minor nation costs {rules.conquest}. It
          joins nobody while it is at war or a town of it is occupied.
        </p>
      )}
      {against.length > 0 && (
        <>
          <p className="blocked">It would not join you now:</p>
          <ul className="summary" aria-label="Why it would not join you">
            {against.map((reason) => (
              <li key={reason}>{reason}</li>
            ))}
          </ul>
        </>
      )}
    </section>
  );
}

/** What the player can see that keeps a minor nation from joining, whatever its favour is. */
function obstacles({ nation }: MinorNation, props: PageProps): string[] {
  const { relations, own, economy, catalogue } = props;
  const least = catalogue.minor?.reputation ?? 0;
  return [
    isWarWith(nation, props) && "You are at war with it.",
    economy?.finances.stage === SolvencyStage.BANKRUPT && "Your nation is bankrupt.",
    (relations.get(own)?.reputation ?? least) < least && `Your reputation is below ${least}.`,
    (relations.get(nation)?.relation ?? 0) < 0 && "Your relation with it is negative.",
  ].filter((reason) => reason !== false);
}

function Subsidy({
  minor: { nation, subsidy, unpaid },
  name,
  ...props
}: PageProps & { minor: MinorNation; name: string }) {
  const { diplomacy, catalogue } = props;
  const { minor: rules } = catalogue;
  const id = useId();
  /** As typed. Undefined while the player has changed nothing. */
  const [draft, setDraft] = useState<string>();
  const text = draft ?? String(subsidy || "");
  const right = /^\d{1,6}$/.test(text.trim());
  const wrong = text !== "" && !right;
  const amount = right ? Number(text) : 0;
  const busy = diplomacy.subsidizing;
  const send = async (value: number) => {
    if (!busy && (await diplomacy.subsidize(nation, value))) {
      setDraft(undefined);
    }
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (right) {
      send(amount);
    }
  };
  return (
    <section aria-label="Subsidy">
      <h3>Subsidy</h3>
      <p>
        {subsidy > 0
          ? `You pay ${ducats(subsidy)} an hour, which is ${ducats(subsidy * 24)} a day.`
          : "You pay nothing."}
      </p>
      {unpaid && <p className="blocked">Your last subsidy ended because you could not pay it.</p>}
      <form className="stack" noValidate onSubmit={submit}>
        <div>
          <label htmlFor={id}>Ducats an hour for {name}</label>
          <input
            id={id}
            inputMode="numeric"
            autoComplete="off"
            value={text}
            aria-invalid={wrong}
            aria-describedby={`${id}-hint`}
            onChange={(event) => setDraft(event.target.value)}
          />
          <p id={`${id}-hint`} className={wrong ? "blocked" : "hint"}>
            {wrong
              ? "Write a whole number, such as 100."
              : rules &&
                `Every ${rules.subsidy_per_point} ducats bring a point of favour in each hour. The most is ${rules.subsidy_maximum}.`}
          </p>
        </div>
        {amount > 0 && amount !== subsidy && (
          <p>
            That costs {ducats(amount * 24)} a day
            {rules &&
              amount <= rules.subsidy_maximum &&
              ` and brings ${signed(Math.floor(amount / rules.subsidy_per_point))} favour an hour`}
            . It ends by itself if you cannot pay.
          </p>
        )}
        <div className="row">
          <button type="submit" className="button" aria-disabled={busy || !right}>
            Set the subsidy
          </button>
          {subsidy > 0 && (
            <button
              type="button"
              className="button quiet"
              aria-disabled={busy}
              onClick={() => send(0)}
            >
              Stop the subsidy
            </button>
          )}
          {busy && <span className="hint">Sent…</span>}
        </div>
      </form>
    </section>
  );
}
