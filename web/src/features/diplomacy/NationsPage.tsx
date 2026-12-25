import type { Embassy, Relation } from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";
import { formatAmount, formatMoney } from "../economy/amounts";
import { useFallbackFocus } from "../market/shared";
import { atWar } from "../units/orders";
import { Calls } from "./CallsPage";
import { OnUs, War } from "./PeacePage";
import { ProposalList } from "./ProposalsPage";
import { Causes, othersOf, type PageProps, timeTo } from "./shared";
import { pactName, relationWord, reputationWord, signed, withNumber } from "./words";

/** All nations of the match, or one of them in full. */
export function NationsPage(props: PageProps) {
  const chosen = props.relations.get(props.diplomacy.nation);
  return chosen ? (
    <Nation key={chosen.nation} {...props} chosen={chosen} />
  ) : (
    <Overview {...props} />
  );
}

const reputationOf = ({ reputation }: Relation, { catalogue }: PageProps) =>
  withNumber(reputationWord(reputation, catalogue.diplomacy), String(reputation));
const relationOf = ({ relation }: Relation, { catalogue }: PageProps) =>
  withNumber(relationWord(relation, catalogue.diplomacy), signed(relation));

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
            return (
              <li key={nation}>
                <button type="button" className="link" onClick={() => diplomacy.setNation(nation)}>
                  {nationName(nation)}
                </button>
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
    </>
  );
}

const isWarWith = (nation: string, { warfare, own }: PageProps) =>
  atWar({ warfare, nation: own }, nation);

/** War, truce, notice or pact with a nation, in a sentence. */
function stateOf(nation: string, props: PageProps): { words: string; threat: boolean } | undefined {
  const { warfare, obligations, minute } = props;
  if (isWarWith(nation, props)) {
    const points = props.peaceTalks?.points.find((one) => one.nation === nation);
    const score = points ? ` War points: ${points.own} to their ${points.other}.` : "";
    return { words: `You are at war.${score}`, threat: true };
  }
  const notice = obligations?.notices.find((one) => one.nation === nation);
  if (notice) {
    const who = notice.given ? "You have" : "They have";
    const words = `${who} given notice: war starts in ${timeTo(notice.startTick, minute)}.`;
    return { words, threat: true };
  }
  const pact = pactName(obligations?.pacts.find((one) => one.nation === nation)?.kind ?? 0);
  const truce = warfare?.truces.find((one) => one.nation === nation);
  const words = [
    pact && `${pact}.`,
    truce && `Truce for another ${timeTo(truce.untilTick, minute)}.`,
  ].filter(Boolean);
  return words.length > 0 ? { words: words.join(" "), threat: false } : undefined;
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
  const { nationName, treaties, embassies, obligations, minute } = props;
  const calls = (obligations?.calls ?? []).filter((call) => call.nation === nation);
  const ours = treaties.filter((treaty) => treaty.nation === nation);
  return (
    <>
      <Standing {...props} chosen={chosen} />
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
  const { diplomacy, nationName } = props;
  const { nation } = chosen;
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
        <button type="button" className="button" onClick={() => diplomacy.start(nation)}>
          Propose a treaty
        </button>
        <button type="button" className="button" onClick={() => diplomacy.writeTo(nation)}>
          Messages
        </button>
        {!isWarWith(nation, props) && (
          <button type="button" className="button danger" onClick={() => diplomacy.askWar(nation)}>
            Declare war
          </button>
        )}
      </div>
      {state && <p className={state.threat ? "blocked" : undefined}>{state.words}</p>}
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
