import { formatFacts, formatNumber, t } from "../../i18n";
import type { Embassy, Relation } from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";
import { formatAmount, formatMoney } from "../economy/amounts";
import { AboutNames } from "../encyclopedia/NameLink";
import { useFallbackFocus } from "../market/shared";
import { SeatLetter } from "../match/SeatLetter";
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
  withNumber(reputationWord(reputation, catalogue.diplomacy), formatNumber(reputation));

function Overview(props: PageProps) {
  const { relations, own, diplomacy, nationName } = props;
  const { heading, around } = useFallbackFocus();
  const mine = relations.get(own);
  return (
    <>
      <OnUs {...props} />
      <section aria-label={t("diplomacy.nations")} {...around}>
        <h3 ref={heading} tabIndex={-1}>
          {t("diplomacy.nations")}
        </h3>
        <Annexed {...props} nation={own} />
        {mine && (
          <div>
            <p>
              {t("diplomacy.yourReputationEveryNationSeesIt", {
                reputation: reputationOf(mine, props),
              })}
            </p>
            <Causes title={t("diplomacy.whyYourReputationIsSo")} causes={mine.reputationCauses} />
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
                <div>
                  <SeatLetter nation={nation} />
                  <button
                    type="button"
                    className="link"
                    onClick={() => diplomacy.setNation(nation)}
                  >
                    {nationName(nation)}
                  </button>
                  {mark && <strong> {mark}</strong>} <AboutNames text={nationName(nation)} />
                </div>
                <p>
                  {t("diplomacy.relationReputation", {
                    relation: relationOf(relation, props),
                    reputation: reputationOf(relation, props),
                  })}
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
  return formatFacts(
    [
      peaceTalks?.conferences.some((one) => one.nation === nation) &&
        t("diplomacy.aPeaceConferenceOnThemIs"),
      called && t("diplomacy.theyCallYouToWar"),
      received > 0 && t("diplomacy.theyWaitForYourAnswerTo", { count: received }),
      sent > 0 && t("diplomacy.youHaveSentThem", { count: sent }),
    ],
    " ",
  );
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
        title={t("diplomacy.openProposals")}
        none={t("diplomacy.thereIsNoOpenProposalBetween")}
        treaties={ours.filter(({ signed }) => !signed)}
      />
      <ProposalList
        {...props}
        title={t("diplomacy.treatiesInForce")}
        none={t("diplomacy.thereIsNoTreatyBetweenYou")}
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
        <SeatLetter nation={nation} />
        {name}
      </h3>
      <div className="row">
        <button type="button" className="button quiet" onClick={() => diplomacy.setNation("")}>
          {t("diplomacy.allNations")}
        </button>
        {!ended && (
          <button type="button" className="button" onClick={() => diplomacy.start(nation)}>
            {t("diplomacy.proposeATreaty")}
          </button>
        )}
        {!eliminated.has(nation) && (
          <button type="button" className="button" onClick={() => diplomacy.writeTo(nation)}>
            {t("diplomacy.messages")}
          </button>
        )}
        {!ended && overlord === nation && !isWarWith(nation, props) && (
          <button type="button" className="button danger" onClick={() => diplomacy.askWar(nation)}>
            {t("diplomacy.declareWar")}
          </button>
        )}
      </div>
      <Annexed {...props} nation={nation} />
      {!annexed.has(nation) && mark && <p>{t("diplomacy.sentence", { words: mark })}</p>}
      {state && <p className={state.threat ? "blocked" : undefined}>{state.words}</p>}
      {!ended && overlord !== nation && (
        <p className="hint">
          {t("diplomacy.asTheVassalOfYouCannot", { overlord: nationName(overlord), name })}
        </p>
      )}
      <div>
        <p>{t("diplomacy.relation", { relation: relationOf(chosen, props) })}</p>
        <Causes title={t("diplomacy.whyYourRelationWithIsSo", { name })} causes={chosen.causes} />
      </div>
      <div>
        <p>{t("diplomacy.reputation", { reputation: reputationOf(chosen, props) })}</p>
        <Causes
          title={t("diplomacy.whyTheReputationOfIsSo", { name })}
          causes={chosen.reputationCauses}
        />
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
    <section aria-label={t("diplomacy.embassy")}>
      <h3>{t("diplomacy.embassy")}</h3>
      {embassy ? (
        <>
          <p className="hint">
            {t("diplomacy.roughFiguresTakenNewOnesCome", { when: timeSince(embassy, minute) })}
          </p>
          <dl className="facts">
            <dt>{t("diplomacy.provinces")}</dt>
            <dd>{formatNumber(embassy.provinces)}</dd>
            <dt>{t("diplomacy.population")}</dt>
            <dd>{formatAmount(embassy.population)}</dd>
            <dt>{t("diplomacy.money")}</dt>
            <dd>{formatMoney(embassy.money)}</dd>
            <dt>{t("diplomacy.income")}</dt>
            <dd>{t("diplomacy.anHour", { income: formatMoney(embassy.income) })}</dd>
            <dt>{t("diplomacy.soldiers")}</dt>
            <dd>{t("diplomacy.units", { count: embassy.soldiers })}</dd>
            <dt>{t("diplomacy.warships")}</dt>
            <dd>{t("diplomacy.units", { count: embassy.warships })}</dd>
          </dl>
        </>
      ) : (
        <p>{t("diplomacy.youSeeNoFiguresOfAn", { name })}</p>
      )}
    </section>
  );
}

const timeSince = ({ tick }: Embassy, minute: number) => {
  const minutes = minute - Math.floor(tick / 300);
  return minutes < 1 ? t("diplomacy.justNow") : t("diplomacy.minAgo", { minutes });
};
