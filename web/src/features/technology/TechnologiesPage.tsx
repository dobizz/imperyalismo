import { useId, useState } from "react";
import { compareTexts, formatFacts, t } from "../../i18n";
import { SpyMission, SpyOutcome, WaitReason } from "../../net/gen/imperyalismo/v1/server_pb";
import type { Espionage, Technology } from "../../net/view";
import { type Catalogue, joined, listAmounts } from "../economy/catalogue";
import type { Orders } from "../economy/useOrders";
import { useFallbackFocus } from "../market/shared";
import type { TechInfo } from "./catalogue";
import { formatMinutes, yearText } from "./time";
import { inTreeOrder, type Standing, standing } from "./tree";
import {
  describeBranch,
  describeEffect,
  describeKnowledgeProblem,
  describeResearchWait,
} from "./words";

interface Props {
  technology: Technology;
  /** The reports of the spies, which tell what they stole. */
  reports: Espionage["reports"];
  catalogue: Catalogue;
  /** The game year, or undefined while it is not known. */
  year: number | undefined;
  orders: Orders;
}

export function TechnologiesPage(props: Props) {
  return (
    <>
      <p className="hint">{t("technology.waysToLearnATechnologyResearch")}</p>
      <QueueSection {...props} />
      <TreeSection {...props} />
    </>
  );
}

/** Sends an order about one technology, unless one is under way already. */
function useResearchOrders({ send, pending }: Orders) {
  const busy = new Set(
    [...pending("queueResearch"), ...pending("moveResearch"), ...pending("cancelResearch")].map(
      ({ technology }) => technology,
    ),
  );
  return {
    busy: (key: string) => busy.has(key),
    queue: (technology: string) =>
      busy.has(technology) ||
      send({ case: "queueResearch", value: { technology } }, describeKnowledgeProblem),
    move: (technology: string, position: number) =>
      busy.has(technology) ||
      send({ case: "moveResearch", value: { technology, position } }, describeKnowledgeProblem),
    cancel: (technology: string) =>
      busy.has(technology) ||
      send({ case: "cancelResearch", value: { technology } }, describeKnowledgeProblem),
  };
}

function QueueSection({ technology, reports, catalogue, year, orders }: Props) {
  const { heading, around } = useFallbackFocus();
  const { busy, move, cancel } = useResearchOrders(orders);
  const { queue, known } = technology;
  const { knowledge } = catalogue;
  const sent = orders.pending("queueResearch");
  return (
    <section aria-label={t("technology.researchQueue")} {...around}>
      <h3 ref={heading} tabIndex={-1}>
        {t("technology.researchQueue")}
      </h3>
      {queue.length + sent.length === 0 && <p>{t("technology.nothingIsBeingResearched")}</p>}
      <ol className="entries">
        {queue.map((entry, place) => {
          const key = entry.technology;
          const name = knowledge.tech(key);
          const info = knowledge.techs.get(key);
          const missing = info?.needs.filter((need) => !known.has(need)).map(knowledge.tech) ?? [];
          // A button that is disabled loses the focus, so meanwhile they only do nothing.
          const leaving = busy(key);
          return (
            <li key={key}>
              <strong>{name}</strong>
              <p>{describeResearchWait(entry.wait, info?.year ?? year, missing)}</p>
              <Cost {...{ technology, reports, catalogue }} id={key} />
              <div className="row">
                <button
                  type="button"
                  className="button quiet"
                  aria-label={t("technology.researchEarlier", { name })}
                  aria-disabled={leaving || place === 0}
                  onClick={() => place > 0 && move(key, place - 1)}
                >
                  {t("technology.earlier")}
                </button>
                <button
                  type="button"
                  className="button quiet"
                  aria-label={t("technology.researchLater", { name })}
                  aria-disabled={leaving || place === queue.length - 1}
                  onClick={() => place < queue.length - 1 && move(key, place + 1)}
                >
                  {t("technology.later")}
                </button>
                <button
                  type="button"
                  className="button danger"
                  aria-label={t("technology.cancel", { name })}
                  aria-disabled={leaving}
                  onClick={() => cancel(key)}
                >
                  {t("technology.cancel2")}
                </button>
              </div>
            </li>
          );
        })}
        {sent.map(({ technology: key = "" }) => (
          <li key={`sent ${key}`} className="hint">
            {t("technology.sentNotYetInTheQueue", { name: knowledge.tech(key) })}
          </li>
        ))}
      </ol>
      {queue.length > 0 && (
        <p className="hint">{t("technology.cancellingPaysNothingBackTheWork")}</p>
      )}
    </section>
  );
}

/** What a technology that the nation does not know costs, and how far the work is. */
function Cost({
  technology,
  reports,
  catalogue,
  id,
}: Pick<Props, "technology" | "reports" | "catalogue"> & { id: string }) {
  const unknown = technology.unknown.get(id);
  if (!unknown) {
    return null;
  }
  const { discountPercent, money, paper, done } = unknown;
  const entry = technology.queue.find((queued) => queued.technology === id);
  const amounts = (ducats: bigint, sheets: bigint) =>
    listAmounts(
      [
        { good: "", amount: ducats },
        { good: "paper", amount: sheets },
      ],
      catalogue,
    );
  const { needed } = technology;
  const thefts = [...reports.values()].filter(
    (report) =>
      report.mission === SpyMission.STEAL_TECHNOLOGY &&
      report.outcome === SpyOutcome.SUCCESS &&
      report.technology === id,
  ).length;
  return (
    <>
      <dl className="facts">
        <dt>{t("technology.discount")}</dt>
        <dd>
          {discountPercent > 0
            ? t("technology.lessBecauseNeighboursAndPartnersKnow", { discountPercent })
            : t("technology.none")}
        </dd>
        <dt>
          {discountPercent > 0 ? t("technology.priceWithDiscount") : t("technology.fullPrice")}
        </dt>
        <dd>{amounts(money, paper)}</dd>
        {entry && (
          <>
            <dt>{t("technology.leftToPay")}</dt>
            <dd>{amounts(entry.moneyLeft, entry.paperLeft)}</dd>
          </>
        )}
        <dt>{t("technology.time")}</dt>
        <dd>
          {done > 0
            ? t("technology.leftOf", {
                left: formatMinutes(needed - done),
                all: formatMinutes(needed),
              })
            : formatMinutes(needed)}
        </dd>
      </dl>
      {thefts > 0 && <p>{t("technology.yourSpiesStolePartOfThe", { thefts })}</p>}
    </>
  );
}

function describeStanding(
  how: Standing,
  tech: TechInfo,
  technology: Technology,
  catalogue: Catalogue,
): string {
  switch (how.state) {
    case "known":
      return t("technology.known");
    case "queued":
      return technology.queue[how.place]?.wait === WaitReason.UNSPECIFIED
        ? t("technology.beingResearched")
        : t("technology.queuedNumber", { place: how.place + 1 });
    case "early":
      return t("technology.notYetPossibleItCannotBe", { year: yearText(tech.year) });
    case "locked":
      return t("technology.needsFirst", {
        tech: joined(how.missing.map(catalogue.knowledge.tech)),
      });
    case "open":
      return t("technology.canBeQueued");
    case "unsure":
      return t("technology.notKnownYet");
  }
}

function TreeSection(props: Props) {
  const { technology, catalogue, year, orders } = props;
  const { knowledge } = catalogue;
  const { heading, around } = useFallbackFocus();
  const [chosen, setChosen] = useState("");
  const select = useId();
  const { busy, queue } = useResearchOrders(orders);
  const ordered = inTreeOrder(knowledge.techs);
  const branches = [...new Set(ordered.map((tech) => tech.branch))].sort((a, b) =>
    compareTexts(describeBranch(a), describeBranch(b)),
  );
  const branch = chosen || (branches[0] ?? "");
  const leadsTo = (key: string) =>
    ordered.filter((tech) => tech.needs.includes(key)).map((tech) => tech.name);
  const withState = (key: string) =>
    t(technology.known.has(key) ? "technology.withKnown" : "technology.withNotKnown", {
      name: knowledge.tech(key),
    });
  return (
    <section aria-label={t("technology.allTechnologies")} {...around}>
      <h3 ref={heading} tabIndex={-1}>
        {t("technology.allTechnologies")}
      </h3>
      {ordered.length === 0 && <p>{t("technology.theTechnologiesAreLoading")}</p>}
      {ordered.length > 0 && (
        <div>
          <label htmlFor={select}>{t("technology.branch")}</label>
          <select id={select} value={branch} onChange={(event) => setChosen(event.target.value)}>
            {branches.map((key) => (
              <option key={key} value={key}>
                {describeBranch(key)}
              </option>
            ))}
          </select>
        </div>
      )}
      <ol className="entries">
        {ordered
          .filter((tech) => tech.branch === branch)
          .map((tech) => {
            const { key, name, needs, effects } = tech;
            const how = standing(tech, technology, year);
            const next = leadsTo(key);
            const free = how.state !== "known" && how.state !== "queued";
            return (
              <li key={key}>
                <h4>{name}</h4>
                <p>
                  <strong>{describeStanding(how, tech, technology, catalogue)}</strong>
                </p>
                <p className="hint">
                  {t("technology.yearPoints", {
                    year: yearText(tech.year),
                    points: tech.points,
                  })}
                </p>
                <p>
                  {effects.length
                    ? formatFacts(
                        effects.map((effect) => describeEffect(effect, catalogue)),
                        " ",
                      )
                    : t("technology.changesNoNumbers")}
                </p>
                {needs.length > 0 && (
                  <p>{t("technology.needs", { technologies: joined(needs.map(withState)) })}</p>
                )}
                {next.length > 0 && <p>{t("technology.leadsTo", { next: joined(next) })}</p>}
                <Cost {...props} id={key} />
                {free && (
                  <div className="row">
                    <button
                      type="button"
                      className="button quiet"
                      aria-label={t("technology.queue", { name })}
                      aria-disabled={busy(key)}
                      onClick={() => queue(key)}
                    >
                      {t("technology.addToTheQueue")}
                    </button>
                  </div>
                )}
              </li>
            );
          })}
      </ol>
    </section>
  );
}
