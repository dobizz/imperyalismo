import { useId, useState } from "react";
import { t } from "../../i18n";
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
  const which = t(inForce ? "diplomacy.treatyNumber" : "diplomacy.proposalNumber", {
    number,
    name,
  });
  return (
    <li aria-labelledby={id}>
      <h4 id={id} ref={heading} tabIndex={-1}>
        {inForce
          ? t("diplomacy.treatyWith", { name })
          : proposed
            ? t("diplomacy.youProposeTo", { name })
            : t("diplomacy.proposes", { name })}
      </h4>
      <Terms
        {...{ terms, catalogue, nationName }}
        note={inForce ? (i) => describeState(treaty, i, props) : undefined}
      />
      {!inForce && (
        <p className="hint">
          {t(proposed ? "diplomacy.openForAnother" : "diplomacy.youCanAnswerForAnother", {
            time: timeTo(lapseTick, minute),
          })}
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
              <Act
                name={t("diplomacy.accept")}
                {...{ which, busy }}
                act={act(() => setAsking(true))}
              />
              <Act
                name={t("diplomacy.counter")}
                {...{ which, busy }}
                act={act(() => diplomacy.counter(treaty, terms))}
              />
              <Act
                name={t("diplomacy.decline")}
                {...{ which, busy }}
                act={act(() => diplomacy.closeProposal(treaty))}
              />
            </>
          )}
          {!inForce && proposed && (
            <Act
              name={t("diplomacy.withdraw")}
              {...{ which, busy }}
              act={act(() => diplomacy.closeProposal(treaty))}
            />
          )}
          {inForce && breakable && (
            <Act
              name={t("diplomacy.break")}
              danger
              {...{ which, busy }}
              act={act(() => setAsking(true))}
            />
          )}
          {busy && <span className="hint">{t("diplomacy.sent")}</span>}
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
    return describeContract(contract, timeTo(contract.dueTick, minute), catalogue);
  }
  if (done) {
    return t("diplomacy.done");
  }
  return dueTick
    ? t(about?.term.case === "payment" ? "diplomacy.paidIn" : "diplomacy.endsIn", {
        time: timeTo(dueTick, minute),
      })
    : "";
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
      title={warning?.title ?? t("diplomacy.signThisWith", { name })}
      yes={warning?.yes ?? t("diplomacy.yesSign")}
      no={warning?.no ?? t("diplomacy.notNow")}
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
          ? t("diplomacy.yourSignatureTakesFromYouAt", { needs: listAmounts(needs, catalogue) })
          : t("diplomacy.yourSignatureTakesNothingFromYou")}
      </p>
      {economy && isShort(needs, economy) && (
        <p className="blocked">{t("diplomacy.thatIsMoreThanYouHave")}</p>
      )}
    </Question>
  );
}

export function BreakQuestion({ treaty, close, catalogue, nationName, diplomacy }: QuestionProps) {
  const vassalage = makesVassal(treaty);
  const name = nationName(treaty.nation);
  const costs = catalogue.military.war;
  return (
    <Question
      title={
        vassalage?.ours
          ? t("diplomacy.breakAwayFrom", { name })
          : t("diplomacy.breakThisTreatyWith", { name })
      }
      yes={t("diplomacy.yesBreakIt")}
      no={t("diplomacy.keepIt")}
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
            ? t("diplomacy.youAreNoLongerTheirVassal")
            : t("diplomacy.theyAreNoLongerYourVassal")}
        </p>
      )}
      <p>
        {t("diplomacy.allOfItEndsAtOnce", { name })}{" "}
        {costs &&
          t("diplomacy.itCostsRelationWithAndReputation", {
            relation: signed(costs.relationTreatyBroken),
            name,
            reputation: signed(costs.reputationTreatyBroken),
          })}
        {costs && " "}
        {t("diplomacy.whatYouStillOweOnA")}
      </p>
    </Question>
  );
}
