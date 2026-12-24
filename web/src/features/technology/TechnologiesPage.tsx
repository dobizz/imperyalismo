import { useId, useState } from "react";
import { SpyMission, SpyOutcome, WaitReason } from "../../net/gen/imperyalismo/v1/server_pb";
import type { Espionage, Technology } from "../../net/view";
import { type Catalogue, joined, listAmounts } from "../economy/catalogue";
import type { Orders } from "../economy/useOrders";
import { useFallbackFocus } from "../market/shared";
import type { TechInfo } from "./catalogue";
import { formatMinutes } from "./time";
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
      <p className="hint">
        Ways to learn a technology: research it, which costs less for each neighbour or treaty
        partner that knows it, get it as a term of a treaty, or let spies steal the work on it.
        Units that a technology makes stronger are only those made afterwards.
      </p>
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
    <section aria-label="Research queue" {...around}>
      <h3 ref={heading} tabIndex={-1}>
        Research queue
      </h3>
      {queue.length + sent.length === 0 && <p>Nothing is being researched.</p>}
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
                  aria-label={`Research ${name} earlier`}
                  aria-disabled={leaving || place === 0}
                  onClick={() => place > 0 && move(key, place - 1)}
                >
                  Earlier
                </button>
                <button
                  type="button"
                  className="button quiet"
                  aria-label={`Research ${name} later`}
                  aria-disabled={leaving || place === queue.length - 1}
                  onClick={() => place < queue.length - 1 && move(key, place + 1)}
                >
                  Later
                </button>
                <button
                  type="button"
                  className="button danger"
                  aria-label={`Cancel ${name}`}
                  aria-disabled={leaving}
                  onClick={() => cancel(key)}
                >
                  Cancel
                </button>
              </div>
            </li>
          );
        })}
        {sent.map(({ technology: key = "" }) => (
          <li key={`sent ${key}`} className="hint">
            {knowledge.tech(key)}: sent, not yet in the queue.
          </li>
        ))}
      </ol>
      {queue.length > 0 && (
        <p className="hint">
          Cancelling pays nothing back. The work that is done stays with the technology for when you
          queue it again.
        </p>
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
        <dt>Discount</dt>
        <dd>
          {discountPercent > 0
            ? `${discountPercent}% less, because neighbours and partners know it`
            : "None"}
        </dd>
        <dt>{discountPercent > 0 ? "Price with discount" : "Full price"}</dt>
        <dd>{amounts(money, paper)}</dd>
        {entry && (
          <>
            <dt>Left to pay</dt>
            <dd>{amounts(entry.moneyLeft, entry.paperLeft)}</dd>
          </>
        )}
        <dt>Time</dt>
        <dd>
          {done > 0
            ? `${formatMinutes(needed - done)} left of ${formatMinutes(needed)}`
            : formatMinutes(needed)}
        </dd>
      </dl>
      {thefts > 0 && (
        <p>
          Your spies stole part of the work on this ({thefts === 1 ? "once" : `${thefts} times`} in
          the latest reports). It is counted in the time that is left.
        </p>
      )}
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
      return "Known";
    case "queued":
      return technology.queue[how.place]?.wait === WaitReason.UNSPECIFIED
        ? "Being researched"
        : `Queued, number ${how.place + 1}`;
    case "early":
      return `Not yet possible: it cannot be had before the year ${tech.year}`;
    case "locked":
      return `Needs ${joined(how.missing.map(catalogue.knowledge.tech))} first`;
    case "open":
      return "Can be queued";
    case "unsure":
      return "Not known yet";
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
    describeBranch(a).localeCompare(describeBranch(b)),
  );
  const branch = chosen || (branches[0] ?? "");
  const leadsTo = (key: string) =>
    ordered.filter((tech) => tech.needs.includes(key)).map((tech) => tech.name);
  const withState = (key: string) =>
    `${knowledge.tech(key)} (${technology.known.has(key) ? "known" : "not known"})`;
  return (
    <section aria-label="All technologies" {...around}>
      <h3 ref={heading} tabIndex={-1}>
        All technologies
      </h3>
      {ordered.length === 0 && <p>The technologies are loading.</p>}
      {ordered.length > 0 && (
        <div>
          <label htmlFor={select}>Branch</label>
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
                  Year {tech.year < 0 ? `${-tech.year} BC` : tech.year}, {tech.points} points
                </p>
                <p>
                  {effects.length
                    ? effects.map((effect) => describeEffect(effect, catalogue)).join(" ")
                    : "Changes no numbers."}
                </p>
                {needs.length > 0 && <p>Needs: {joined(needs.map(withState))}.</p>}
                {next.length > 0 && <p>Leads to: {joined(next)}.</p>}
                <Cost {...props} id={key} />
                {free && (
                  <div className="row">
                    <button
                      type="button"
                      className="button quiet"
                      aria-label={`Queue ${name}`}
                      aria-disabled={busy(key)}
                      onClick={() => queue(key)}
                    >
                      Add to the queue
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
