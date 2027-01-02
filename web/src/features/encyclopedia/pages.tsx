import { type ReactNode, useId } from "react";
import { formatFacts, type Line, t } from "../../i18n";
import { formatAmount, formatMoney } from "../economy/amounts";
import { type Amount, amounts, type Catalogue, joined } from "../economy/catalogue";
import { describeWork } from "../economy/words";
import { choiceName } from "../history/catalogue";
import { Effects } from "../history/HistoryPanel";
import { inTreeOrder } from "../technology/tree";
import { describeBranch, describeEffect } from "../technology/words";
import type { Records } from "./data";
import type { Kind } from "./names";
import { Sources } from "./Sources";
import {
  describeCulture,
  describeDeposit,
  describeLeaning,
  describeStart,
  describeTier,
  describeTimes,
  describeWindow,
  formatYear,
} from "./words";

export interface PageProps {
  /** The key of the good, nation, technology, event or topic. */
  id: string;
  catalogue: Catalogue;
  records: Records;
}

/** The pages of each kind. They show the content as it is, and nothing of any match. */
export const PAGES: Readonly<Record<Kind, (props: PageProps) => ReactNode>> = {
  good: GoodPage,
  nation: NationPage,
  technology: TechnologyPage,
  event: EventPage,
  topic: TopicPage,
};

function Section({ title, children }: { title: string; children: ReactNode }) {
  const id = useId();
  return (
    <section aria-labelledby={id}>
      <h3 id={id}>{title}</h3>
      {children}
    </section>
  );
}

/** What the content says about history, in its own words. */
function Story({ text }: { text: string }) {
  return text !== "" && text.split("\n").map((paragraph) => <p key={paragraph}>{paragraph}</p>);
}

function Difference({ explanation }: { explanation: string }) {
  return (
    explanation && (
      <Section title={t("encyclopedia.whereTheGameDiffersFromHistory")}>
        <p>{explanation}</p>
      </Section>
    )
  );
}

function SourceSection({ sources }: { sources: readonly string[] }) {
  return (
    <Section title={t("encyclopedia.sources")}>
      {sources.length > 0 ? (
        <Sources sources={sources} />
      ) : (
        <p>{t("encyclopedia.theGameDataGivesNone")}</p>
      )}
    </Section>
  );
}

function GoodPage({ id, catalogue, records }: PageProps) {
  const good = records.goods.get(id);
  if (!good) {
    return null;
  }
  const { regions, coin_value: coin, sources } = good;
  const start = describeStart(good.start, good.tier);
  const workOf = (side: "inputs" | "outputs") =>
    catalogue.buildings.flatMap((building) => {
      const work = (catalogue.info(building)?.work ?? []).filter((one) =>
        one[side].some((part) => part.good === id),
      );
      return work.length > 0 ? [{ building, work }] : [];
    });
  const amountIn = (cost: readonly Amount[]) => cost.find((part) => part.good === id)?.amount;
  const withAmount = (name: string, cost: readonly Amount[]) => {
    const amount = amountIn(cost);
    return amount === undefined
      ? []
      : [t("encyclopedia.thingAndAmount", { name, amount: formatAmount(amount) })];
  };
  const built = catalogue.buildings.flatMap((key) =>
    withAmount(catalogue.building(key), catalogue.info(key)?.cost ?? []),
  );
  const recruited = records.units.flatMap(({ key, cost }) =>
    withAmount(catalogue.knowledge.unit(key), amounts(cost)),
  );
  const supplied = [...catalogue.military.units].flatMap(([key, { supplies }]) =>
    withAmount(catalogue.knowledge.unit(key), supplies),
  );
  const trained = [
    ...withAmount(t("encyclopedia.anArtisan"), catalogue.artisanCost),
    ...withAmount(t("encyclopedia.aMaster"), catalogue.masterCost),
  ];
  const changes = [...catalogue.knowledge.techs.values()].flatMap(({ key, name, effects }) => {
    const own = effects.filter((effect) => effect.kind === "output" && effect.good === id);
    return own.map((effect, i) => ({
      key: `${key} ${i}`,
      text: t("encyclopedia.changeBy", { name, effect: describeEffect(effect, catalogue) }),
    }));
  });
  const makers = workOf("outputs");
  const users = workOf("inputs");
  const uses: Line[] = [
    good.tier === "food" && { key: "food", text: t("encyclopedia.peopleAndUnitsEatIt") },
    good.luxury && { key: "luxury", text: t("encyclopedia.artisansAndMastersConsumeItAs") },
    coin > 0 && {
      key: "money",
      text: t("encyclopedia.itBecomesMoneyForEachUnit", { coin: formatMoney(BigInt(coin)) }),
    },
    good.research && { key: "research", text: t("encyclopedia.researchUsesItUp") },
    built.length > 0 && {
      key: "building",
      text: t("encyclopedia.building", { built: joined(built) }),
    },
    recruited.length > 0 && {
      key: "recruiting",
      text: t("encyclopedia.recruitingBeforeTechnologiesChangeIt", {
        recruited: joined(recruited),
      }),
    },
    supplied.length > 0 && {
      key: "supplies",
      text: t("encyclopedia.suppliesOfAUnitEachMinute", { supplied: joined(supplied) }),
    },
    trained.length > 0 && {
      key: "training",
      text: t("encyclopedia.training", { trained: joined(trained) }),
    },
  ].filter((use) => use !== false);
  return (
    <>
      <Story text={good.text} />
      <dl className="facts">
        <dt>{t("encyclopedia.kind")}</dt>
        <dd>{describeTier(good.tier)}</dd>
        <dt>{t("encyclopedia.deposit")}</dt>
        <dd>{describeDeposit(good.deposit)}</dd>
      </dl>
      {start && <p>{start}</p>}
      <Section title={t("encyclopedia.whatMakesIt")}>
        <WorkList list={makers} good={id} catalogue={catalogue} />
      </Section>
      <Section title={t("encyclopedia.whatUsesIt")}>
        <WorkList list={users} good="" catalogue={catalogue} />
        <ul className="summary">
          {uses.map(({ key, text }) => (
            <li key={key}>{text}</li>
          ))}
        </ul>
        {users.length + uses.length === 0 && <p>{t("encyclopedia.nothingItCanBeTraded")}</p>}
      </Section>
      {changes.length > 0 && (
        <Section title={t("encyclopedia.technologies")}>
          <ul className="summary">
            {changes.map(({ key, text }) => (
              <li key={key}>{text}</li>
            ))}
          </ul>
        </Section>
      )}
      {regions.length > 0 && (
        <Section title={t("encyclopedia.whereItCanLieWithSources")}>
          <p className="hint">{t("encyclopedia.eachMatchPlacesItsDepositsAnew")}</p>
          <ul className="entries">
            {regions.map((region) => (
              <li key={region.key}>
                <strong>{region.name}</strong>
                {region.explanation && <p>{region.explanation}</p>}
                <Sources sources={region.sources} />
              </li>
            ))}
          </ul>
        </Section>
      )}
      <Difference explanation={good.explanation} />
      {(sources.length > 0 || regions.length === 0) && <SourceSection sources={sources} />}
    </>
  );
}

function WorkList({
  list,
  good,
  catalogue,
}: {
  list: readonly { building: string; work: Parameters<typeof describeWork>[0] }[];
  good: string;
  catalogue: Catalogue;
}) {
  return (
    list.length > 0 && (
      <ul className="entries">
        {list.map(({ building, work }) => (
          <li key={building}>
            <strong>{catalogue.building(building)}</strong>
            <p>{describeWork(work, good, catalogue)}</p>
          </li>
        ))}
      </ul>
    )
  );
}

function NationPage({ id, catalogue, records }: PageProps) {
  const nation = records.nations.get(id);
  if (!nation) {
    return null;
  }
  const { rulers, provinces, head_start: head, regional, leaning } = nation;
  const { tech } = catalogue.knowledge;
  const events = [...records.events.values()].filter(({ actors }) => actors.includes(id));
  return (
    <>
      <Story text={nation.text} />
      {nation.minor && <p>{t("encyclopedia.aMinorNationWhichNoPlayer")}</p>}
      <dl className="facts">
        {rulers.length > 0 && (
          <>
            <dt>
              {rulers.length === 1 ? t("encyclopedia.rulerIn1500") : t("encyclopedia.rulersIn1500")}
            </dt>
            <dd>
              <ul className="summary">
                {rulers.map(({ name, title, from, circa }) => (
                  <li key={name}>
                    {t("encyclopedia.from", { name, title, from: formatYear(from, circa) })}
                  </li>
                ))}
              </ul>
            </dd>
          </>
        )}
        <dt>{t("encyclopedia.mainCulture")}</dt>
        <dd>{describeCulture(nation.culture)}</dd>
        {nation.capital && (
          <>
            <dt>{t("encyclopedia.capitalAtTheStart")}</dt>
            <dd>{catalogue.province(nation.capital)}</dd>
          </>
        )}
        {provinces.length > 0 && (
          <>
            <dt>{t("encyclopedia.provincesAtTheStart")}</dt>
            <dd>{joined(provinces.map(catalogue.province))}</dd>
          </>
        )}
        {head && (
          <>
            <dt>{t("encyclopedia.headStart")}</dt>
            <dd>
              {tech(head)}
              <p className="hint">{t("encyclopedia.noOtherNationKnowsItAt")}</p>
            </dd>
          </>
        )}
        {regional.length > 0 && (
          <>
            <dt>{t("encyclopedia.alsoKnowsAtTheStart")}</dt>
            <dd>{joined(regional.map(tech))}</dd>
          </>
        )}
      </dl>
      {nation.circa && <p className="hint">{t("encyclopedia.datesHereAreUncertain")}</p>}
      {leaning && (
        <Section
          title={t("encyclopedia.leaningAround1500", { kind: describeLeaning(leaning.kind) })}
        >
          <p>{leaning.reason}</p>
          <p className="hint">{t("encyclopedia.aBotThatPlaysThisNation")}</p>
          <Sources sources={leaning.sources} />
        </Section>
      )}
      <Difference explanation={nation.explanation} />
      {events.length > 0 && (
        <Section title={t("encyclopedia.historicalEventsThatCanConcernIt")}>
          <ul className="summary">
            {events.map(({ key }) => (
              <li key={key}>{catalogue.history.event(key)}</li>
            ))}
          </ul>
        </Section>
      )}
      <SourceSection sources={nation.sources} />
    </>
  );
}

function TechnologyPage({ id, catalogue, records }: PageProps) {
  const { knowledge } = catalogue;
  const tech = knowledge.techs.get(id);
  const record = records.techs.get(id);
  if (!tech || !record) {
    return null;
  }
  const next = inTreeOrder(knowledge.techs).filter(({ needs }) => needs.includes(id));
  const nations = [...records.nations.values()];
  const heads = nations.filter((nation) => nation.head_start === id);
  const shared = nations.filter((nation) => nation.regional.includes(id));
  const names = (list: typeof nations) => joined(list.map(({ key }) => records.nationName(key)));
  return (
    <>
      <Story text={record.text} />
      <dl className="facts">
        <dt>{t("encyclopedia.branch")}</dt>
        <dd>{describeBranch(tech.branch)}</dd>
        <dt>{t("encyclopedia.notBefore")}</dt>
        <dd>{formatYear(tech.year, record.circa)}</dd>
        <dt>{t("encyclopedia.worth")}</dt>
        <dd>{t("encyclopedia.points", { points: tech.points })}</dd>
        <dt>{t("encyclopedia.needs")}</dt>
        <dd>
          {tech.needs.length > 0
            ? joined(tech.needs.map(knowledge.tech))
            : t("encyclopedia.nothing")}
        </dd>
        {next.length > 0 && (
          <>
            <dt>{t("encyclopedia.leadsTo")}</dt>
            <dd>{joined(next.map(({ name }) => name))}</dd>
          </>
        )}
        <dt>{t("encyclopedia.knownAtTheStartBy")}</dt>
        <dd>
          {formatFacts([
            record.common && t("encyclopedia.everyNation"),
            heads.length > 0 && t("encyclopedia.onlyThese", { names: names(heads) }),
            shared.length > 0 && names(shared),
          ]) || t("encyclopedia.nobody")}
        </dd>
      </dl>
      <Section title={t("encyclopedia.whatItDoes")}>
        {tech.effects.length > 0 ? (
          <ul className="summary">
            {tech.effects.map((effect, i) => (
              // biome-ignore lint/suspicious/noArrayIndexKey: effects have only their place, and two can read the same.
              <li key={i}>{describeEffect(effect, catalogue)}</li>
            ))}
          </ul>
        ) : (
          <p>{t("encyclopedia.itChangesNoNumbers")}</p>
        )}
      </Section>
      <Difference explanation={record.explanation} />
      <SourceSection sources={record.sources} />
    </>
  );
}

function EventPage({ id, catalogue, records }: PageProps) {
  const info = catalogue.history.info(id);
  const record = records.events.get(id);
  if (!info || !record) {
    return null;
  }
  const names = { catalogue, nationName: records.nationName };
  const [first = "", ...others] = record.actors;
  return (
    <>
      <dl className="facts">
        <dt>{t("encyclopedia.whenItCanHappen")}</dt>
        <dd>{describeWindow(record.from, record.to, record.circa)}</dd>
        <dt>{t("encyclopedia.howOftenInAMatch")}</dt>
        <dd>{describeTimes(record.times, record.every_years)}</dd>
        <dt>{t("encyclopedia.concerns")}</dt>
        <dd>{joined([first, ...others].map(records.nationName))}</dd>
      </dl>
      <p>{info.text}</p>
      <p className="hint">{t("encyclopedia.itHappensInAMatchOnly")}</p>
      {info.effects.length > 0 && (
        <Section title={t("encyclopedia.whatItChangesInAMatch")}>
          <Effects effects={info.effects} names={names} />
        </Section>
      )}
      {info.choices.length > 0 && (
        <Section title={t("encyclopedia.whatCanChoose", { first: records.nationName(first) })}>
          <ul className="entries">
            {info.choices.map(({ key, effects }) => (
              <li key={key}>
                <strong>{choiceName(info, key)}</strong>
                {key === record.default && (
                  <p>
                    {t("encyclopedia.thisAppliesWithoutAnAnswerWithin", { hours: record.hours })}
                  </p>
                )}
                <Effects effects={effects} names={names} />
              </li>
            ))}
          </ul>
        </Section>
      )}
      <Difference explanation={info.explanation} />
      <SourceSection sources={info.sources} />
    </>
  );
}

function TopicPage({ id, records }: PageProps) {
  const topic = records.topics.get(id);
  return (
    topic && (
      <>
        <Story text={topic.text} />
        <Difference explanation={topic.explanation} />
        <SourceSection sources={topic.sources} />
      </>
    )
  );
}
