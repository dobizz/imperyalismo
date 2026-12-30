import type { Embassy, Relation } from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";
import { formatAmount, formatMoney } from "../economy/amounts";
import { AboutNames } from "../encyclopedia/NameLink";
import { useFallbackFocus } from "../market/shared";
import { Calls } from "./CallsPage";
import { Minor, MinorNations } from "./MinorPage";
import { OnUs, War } from "./PeacePage";
import { ProposalList } from "./ProposalsPage";
import { Causes, othersOf, type PageProps } from "./shared";
import { isWarWith, relationOf, stateOf } from "./standing";
import { Annexed, Vassalage } from "./Vassalage";
import { bondWith, markOf } from "./vassals";
import { reputationWord, withNumber } from "./words";

/** All nations of the match, or one of them in full. */
export function NationsPage(props: PageProps) {
  const chosen = props.relations.get(props.diplomacy.nation);
  const minor = props.minorNations.get(props.diplomacy.nation);
  return minor ? (
    <Minor key={minor.nation} {...props} minor={minor} />
  ) : chosen ? (
    <Nation key={chosen.nation} {...props} chosen={chosen} />
  ) : (
    <Overview {...props} />
  );
}

const reputationOf = ({ reputation }: Relation, { catalogue }: PageProps) =>
  withNumber(reputationWord(reputation, catalogue.diplomacy), String(reputation));

function Overview(props: PageProps) {
  const { relations, own, diplomacy, nationName } = props;
  const { heading, around } = useFallbackFocus();
  const mine = relations.get(own);
  return (
    <>
      <OnUs {...props} />
      <section aria-label="Nations" {...around}>
        <h3 ref={heading} tabIndex={-1}>
          Nations
        </h3>
        <Annexed {...props} nation={own} />
        {mine && (
          <div>
            <p>Your reputation: {reputationOf(mine, props)}. Every nation sees it.</p>
            <Causes title="Why your reputation is so" causes={mine.reputationCauses} />
          </div>
        )}
        <ul className="entries">
          {othersOf(props).map((relation) => {
            const { nation } = relation;
            const state = stateOf(nation, props);
            const open = openWith(nation, props);
            const mark = markOf(nation, props);
            return (
              <li key={nation}>
                <button type="button" className="link" onClick={() => diplomacy.setNation(nation)}>
                  {nationName(nation)}
                </button>
                {mark && <strong> {mark}</strong>} <AboutNames text={nationName(nation)} />
                <p>
                  Relation: {relationOf(relation, props)}. Reputation:{" "}
                  {reputationOf(relation, props)}.
                </p>
                {state && <p className={state.threat ? "blocked" : undefined}>{state.words}</p>}
                {open && <p>{open}</p>}
              </li>
            );
          })}
        </ul>
      </section>
      <MinorNations {...props} />
    </>
  );
}

/** What is open with a nation, in a sentence, or nothing. */
function openWith(nation: string, { treaties, obligations, peaceTalks }: PageProps): string {
  const proposals = treaties.filter((one) => one.nation === nation && !one.signed);
  const received = proposals.filter(({ proposed }) => !proposed).length;
  const sent = proposals.length - received;
  const called = obligations?.calls.some((one) => one.received && one.nation === nation);
  const count = (n: number) => (n === 1 ? "a proposal" : `${n} proposals`);
  return [
    peaceTalks?.conferences.some((one) => one.nation === nation) &&
      "A peace conference on them is open.",
    called && "They call you to war.",
    received > 0 && `They wait for your answer to ${count(received)}.`,
    sent > 0 && `You have sent them ${count(sent)}.`,
  ]
    .filter(Boolean)
    .join(" ");
}

function Nation({ chosen, ...props }: PageProps & { chosen: Relation }) {
  const { nation } = chosen;
  const { nationName, treaties, embassies, obligations, minute, vassals, own } = props;
  const bond = bondWith(nation, vassals, own);
  const calls = (obligations?.calls ?? []).filter((call) => call.nation === nation);
  const ours = treaties.filter((treaty) => treaty.nation === nation);
  return (
    <>
      <Standing {...props} chosen={chosen} />
      {bond && <Vassalage {...props} {...{ nation, bond }} />}
      {isWarWith(nation, props) && <War {...props} nation={nation} />}
      {calls.length > 0 && <Calls {...props} calls={calls} />}
      <ProposalList
        {...props}
        title="Open proposals"
        none="There is no open proposal between you."
        treaties={ours.filter(({ signed }) => !signed)}
      />
      <ProposalList
        {...props}
        title="Treaties in force"
        none="There is no treaty between you."
        treaties={ours.filter(({ signed }) => signed)}
      />
      <Figures name={nationName(nation)} embassy={embassies.get(nation)} minute={minute} />
    </>
  );
}

function Standing({ chosen, ...props }: PageProps & { chosen: Relation }) {
  const { heading, around } = useFallbackFocus();
  const { diplomacy, nationName, annexed, eliminated, vassals, own } = props;
  const { nation } = chosen;
  const ended = annexed.has(nation) || annexed.has(own) || eliminated.has(nation);
  const overlord = vassals.get(own)?.overlord ?? nation;
  const mark = markOf(nation, props);
  const name = nationName(nation);
  const state = stateOf(nation, props);
  return (
    <section aria-label={name} {...around}>
      <h3 ref={heading} tabIndex={-1}>
        {name}
      </h3>
      <div className="row">
        <button type="button" className="button quiet" onClick={() => diplomacy.setNation("")}>
          All nations
        </button>
        {!ended && (
          <button type="button" className="button" onClick={() => diplomacy.start(nation)}>
            Propose a treaty
          </button>
        )}
        {!eliminated.has(nation) && (
          <button type="button" className="button" onClick={() => diplomacy.writeTo(nation)}>
            Messages
          </button>
        )}
        {!ended && overlord === nation && !isWarWith(nation, props) && (
          <button type="button" className="button danger" onClick={() => diplomacy.askWar(nation)}>
            Declare war
          </button>
        )}
      </div>
      <Annexed {...props} nation={nation} />
      {!annexed.has(nation) && mark && <p>{mark}.</p>}
      {state && <p className={state.threat ? "blocked" : undefined}>{state.words}</p>}
      {!ended && overlord !== nation && (
        <p className="hint">
          As the vassal of {nationName(overlord)} you cannot declare war on {name}.
        </p>
      )}
      <div>
        <p>Relation: {relationOf(chosen, props)}.</p>
        <Causes title={`Why your relation with ${name} is so`} causes={chosen.causes} />
      </div>
      <div>
        <p>Reputation: {reputationOf(chosen, props)}.</p>
        <Causes title={`Why the reputation of ${name} is so`} causes={chosen.reputationCauses} />
      </div>
    </section>
  );
}

function Figures({
  name,
  embassy,
  minute,
}: {
  name: string;
  embassy: ReturnType<View["embassies"]["get"]>;
  minute: number;
}) {
  return (
    <section aria-label="Embassy">
      <h3>Embassy</h3>
      {embassy ? (
        <>
          <p className="hint">
            Rough figures, taken {timeSince(embassy, minute)}. New ones come every hour.
          </p>
          <dl className="facts">
            <dt>Provinces</dt>
            <dd>{embassy.provinces}</dd>
            <dt>Population</dt>
            <dd>{formatAmount(embassy.population)}</dd>
            <dt>Money</dt>
            <dd>{formatMoney(embassy.money)}</dd>
            <dt>Income</dt>
            <dd>{formatMoney(embassy.income)} an hour</dd>
            <dt>Soldiers</dt>
            <dd>{embassy.soldiers} units</dd>
            <dt>Warships</dt>
            <dd>{embassy.warships} units</dd>
          </dl>
        </>
      ) : (
        <p>You see no figures of {name}. An embassy shows some, from the next full hour on.</p>
      )}
    </section>
  );
}

const timeSince = ({ tick }: Embassy, minute: number) => {
  const minutes = minute - Math.floor(tick / 300);
  return minutes < 1 ? "just now" : `${minutes} min ago`;
};
