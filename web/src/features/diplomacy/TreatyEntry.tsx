import { useId, useState } from "react";
import type { Treaty, TreatyClause } from "../../net/gen/imperyalismo/v1/server_pb";
import type { TreatyTerm } from "../../net/gen/imperyalismo/v1/treaty_pb";
import { contractKey } from "../../net/view";
import { listAmounts } from "../economy/catalogue";
import { isShort, setAside } from "./drafts";
import { type PageProps, Question, Terms, timeTo, useFocusAfter } from "./shared";
import { hiddenDebts, makesVassal, warningOf } from "./vassals";
import { describeContract, signed } from "./words";

/** A treaty in force or an open proposal, with what the player can do with it. */
export function TreatyEntry({ treaty, ...props }: PageProps & { treaty: Treaty }) {
  const { catalogue, nationName, minute, diplomacy } = props;
  const { nation, number, proposed, signed: inForce, lapseTick, breakable } = treaty;
  const [asking, setAsking] = useState(false);
  const heading = useFocusAfter(asking);
  const id = useId();
  const name = nationName(nation);
  const terms = treaty.clauses.map(({ term }) => term as TreatyTerm); // The server sends no clause without it.
  const busy = diplomacy.isBusy(treaty);
  const act = (action: () => void) => () => busy || action();
  const which = `${inForce ? "treaty" : "proposal"} ${number} with ${name}`;
  return (
    <li aria-labelledby={id}>
      <h4 id={id} ref={heading} tabIndex={-1}>
        {inForce ? `Treaty with ${name}` : proposed ? `You propose to ${name}` : `${name} proposes`}
      </h4>
      <Terms
        {...{ terms, catalogue, nationName }}
        note={inForce ? (i) => describeState(treaty, i, props) : undefined}
      />
      {!inForce && (
        <p className="hint">
          {proposed ? "Open" : "You can answer"} for another {timeTo(lapseTick, minute)}.
        </p>
      )}
      {asking && !busy ? (
        inForce ? (
          <BreakQuestion {...props} treaty={treaty} close={() => setAsking(false)} />
        ) : (
          <SignQuestion {...{ ...props, treaty, terms }} close={() => setAsking(false)} />
        )
      ) : (
        <div className="row">
          {!inForce && !proposed && (
            <>
              <Act name="Accept" {...{ which, busy }} act={act(() => setAsking(true))} />
              <Act
                name="Counter"
                {...{ which, busy }}
                act={act(() => diplomacy.counter(treaty, terms))}
              />
              <Act
                name="Decline"
                {...{ which, busy }}
                act={act(() => diplomacy.closeProposal(treaty))}
              />
            </>
          )}
          {!inForce && proposed && (
            <Act
              name="Withdraw"
              {...{ which, busy }}
              act={act(() => diplomacy.closeProposal(treaty))}
            />
          )}
          {inForce && breakable && (
            <Act name="Break" danger {...{ which, busy }} act={act(() => setAsking(true))} />
          )}
          {busy && <span className="hint">Sent…</span>}
        </div>
      )}
    </li>
  );
}

function Act({
  name,
  which,
  busy,
  danger = false,
  act,
}: {
  name: string;
  /** Says for a screen reader what the button is about. */
  which: string;
  busy: boolean;
  danger?: boolean;
  act: () => void;
}) {
  return (
    <button
      type="button"
      className={danger ? "button danger" : "button quiet"}
      aria-disabled={busy}
      onClick={act}
    >
      {name} <span className="unseen">{which}</span>
    </button>
  );
}

/** How a term in force stands. */
function describeState(
  { nation, number, clauses }: Treaty,
  term: number,
  { contracts, minute, catalogue }: PageProps,
): string {
  const { done, dueTick, term: about } = clauses[term] as TreatyClause;
  const contract = contracts.get(contractKey({ nation, number, term }));
  if (contract) {
    return describeContract(contract, `in ${timeTo(contract.dueTick, minute)}`, catalogue);
  }
  if (done) {
    return "done";
  }
  const verb = about?.term.case === "payment" ? "paid in" : "ends in";
  return dueTick ? `${verb} ${timeTo(dueTick, minute)}` : "";
}

interface QuestionProps extends PageProps {
  treaty: Treaty;
  close: () => void;
}

function SignQuestion({
  treaty,
  terms,
  close,
  economy,
  catalogue,
  nationName,
  diplomacy,
}: QuestionProps & { terms: readonly TreatyTerm[] }) {
  const needs = setAside(terms);
  const name = nationName(treaty.nation);
  const warning = warningOf(terms, name);
  const debts = hiddenDebts(terms, name);
  return (
    <Question
      title={warning?.title ?? `Sign this with ${name}?`}
      yes={warning?.yes ?? "Yes, sign"}
      no={warning?.no ?? "Not now"}
      danger={warning !== undefined}
      onYes={() => {
        close();
        diplomacy.accept(treaty);
      }}
      onNo={close}
    >
      {warning && <p className="blocked">{warning.words}</p>}
      <Terms {...{ terms, catalogue, nationName }} />
      {debts && <p className="blocked">{debts}</p>}
      <p>
        {needs.length > 0
          ? `Your signature takes ${listAmounts(needs, catalogue)} from you at once. What is paid later is set aside until then.`
          : "Your signature takes nothing from you at once."}
      </p>
      {economy && isShort(needs, economy) && <p className="blocked">That is more than you have.</p>}
    </Question>
  );
}

export function BreakQuestion({ treaty, close, catalogue, nationName, diplomacy }: QuestionProps) {
  const vassalage = makesVassal(treaty);
  const name = nationName(treaty.nation);
  const costs = catalogue.military.war;
  return (
    <Question
      title={vassalage?.ours ? `Break away from ${name}?` : `Break this treaty with ${name}?`}
      yes="Yes, break it"
      no="Keep it"
      danger
      onYes={() => {
        close();
        diplomacy.breakTreaty(treaty);
      }}
      onNo={close}
    >
      {vassalage && (
        <p>
          {vassalage.ours
            ? "You are no longer their vassal: you pay no more tribute, and they do not protect you."
            : "They are no longer your vassal. You can release them on their page instead, which costs nothing."}
        </p>
      )}
      <p>
        All of it ends at once, and {name} gets a cause for war.
        {costs &&
          ` It costs ${signed(costs.relationTreatyBroken)} relation with ${name} and ${signed(costs.reputationTreatyBroken)} reputation, which every nation sees.`}{" "}
        What you still owe on a loan is due at once, and what they owe you on one is forgiven.
      </p>
    </Question>
  );
}
