import { type FormEvent, type ReactNode, useEffect, useId, useRef, useState } from "react";
import { atStart, compareTexts, inText, t } from "../../i18n";
import type { TreatyTerm } from "../../net/gen/imperyalismo/v1/treaty_pb";
import { formatMoney } from "../economy/amounts";
import { listAmounts } from "../economy/catalogue";
import { AboutNames } from "../encyclopedia/NameLink";
import { useFallbackFocus } from "../market/shared";
import {
  addTerm,
  changeNation,
  changeTerm,
  EMPTY_DRAFT,
  type Field,
  isShort,
  type Kind,
  kindName,
  kindsFor,
  type Problems,
  readTerm,
  removeTerm,
  setAside,
  type TermDraft,
} from "./drafts";
import { othersOf, type PageProps, Question, Terms } from "./shared";
import { hiddenDebts, warningOf } from "./vassals";
import type { Direction } from "./words";

/** Writes a proposal, or the answer to one. */
export function BuilderPage(props: PageProps) {
  const { catalogue, nationName, diplomacy, economy, treaties, annexed, eliminated } = props;
  const { draft, setDraft, proposing } = diplomacy;
  const { nation, answers, terms } = draft;
  const rules = catalogue.diplomacy;
  const id = useId();
  const { heading, around } = useFallbackFocus();
  /** Mistakes show once the player has tried to send, in the terms before this one. */
  const [tried, setTried] = useState(0);
  /** The draft that the player is asked about. Changing it takes the question back. */
  const [asked, setAsked] = useState<typeof draft>();
  const read = terms.map((term) => readTerm(term, rules));
  const right = read.flatMap(({ term }) => (term ? [term] : []));
  const complete = right.length === terms.length && terms.length > 0 && nation !== "";
  const full = rules !== undefined && terms.length >= rules.terms_maximum;
  const answered = treaties.some(
    (one) => one.nation === nation && one.number === answers && !one.signed,
  );
  const name = nationName(nation);

  const warning = warningOf(right, name);
  const mistaken =
    !nation || terms.length === 0 || terms.some(({ id }, i) => id < tried && read[i]?.problems);

  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (proposing) {
      return;
    }
    setTried(complete ? 0 : draft.next);
    if (complete && warning) {
      setAsked(draft);
    } else if (complete) {
      diplomacy.propose(right);
    }
  };
  const column = (who: Direction, title: string) => (
    <Column
      {...{ props, who, title, full }}
      terms={terms.flatMap((term, i) =>
        term.who === who ? [{ term, problems: (term.id < tried && read[i]?.problems) || {} }] : [],
      )}
    />
  );
  return (
    <section aria-labelledby={`${id}-title`} {...around}>
      <h3 id={`${id}-title`} ref={heading} tabIndex={-1}>
        {answers === undefined
          ? t("diplomacy.writeATreaty")
          : t("diplomacy.answerWithOtherTerms", { name })}
      </h3>
      <form className="stack" noValidate onSubmit={submit}>
        {answers === undefined ? (
          <Select
            label={t("diplomacy.with")}
            none={t("diplomacy.chooseANation")}
            value={nation}
            problem={tried > 0 && !nation ? t("diplomacy.chooseANation2") : ""}
            set={(key) => setDraft(changeNation(draft, key))}
            options={othersOf(props)
              .filter((one) => !annexed.has(one.nation) && !eliminated.has(one.nation))
              .map((one) => [one.nation, nationName(one.nation)])}
          />
        ) : (
          <p className="notice">
            {answered
              ? t("diplomacy.sendingThisEndsTheirProposal")
              : t("diplomacy.theirProposalIsGoneItWas")}
          </p>
        )}
        <div className="columns">
          {column("give", t("diplomacy.youGive"))}
          {column("get", t("diplomacy.youGet"))}
          {column("both", t("diplomacy.bothOfYou"))}
        </div>
        {terms.some(({ kind }) => kind === "annexation") && (
          <p className="hint">{t("diplomacy.anAnnexationIsTheOnlyTerm")}</p>
        )}
        {full && (
          <p className="hint">
            {t("diplomacy.aTreatyHasAtMostTerms", { most: rules.terms_maximum })}
          </p>
        )}
        {right.length > 0 && <Meaning {...{ props, terms: right, economy }} />}
        {tried > 0 && mistaken && (
          <p role="alert">
            {terms.length === 0
              ? t("diplomacy.addAtLeastOneTerm")
              : t("diplomacy.somethingIsMissingLookAtThe")}
          </p>
        )}
        {warning && complete && asked === draft && !proposing && (
          <Question
            title={warning.title}
            yes={warning.yes}
            no={warning.no}
            danger
            onYes={() => {
              setAsked(undefined);
              diplomacy.propose(right);
            }}
            onNo={() => setAsked(undefined)}
          >
            <p className="blocked">{warning.words}</p>
            <p>{t("diplomacy.thisIsSoAsSoonAs", { name })}</p>
          </Question>
        )}
        <div className="row">
          <button type="submit" className="button" aria-disabled={proposing}>
            {answers === undefined ? t("diplomacy.sendProposal") : t("diplomacy.sendAnswer")}
          </button>
          {!proposing && (terms.length > 0 || answers !== undefined) && (
            <button
              type="button"
              className="button quiet"
              onClick={() => {
                setTried(0);
                setDraft(EMPTY_DRAFT);
              }}
            >
              {t("diplomacy.startAgain")}
            </button>
          )}
          {proposing && <span className="hint">{t("diplomacy.sent")}</span>}
        </div>
      </form>
    </section>
  );
}

/** Says what a proposal means, and what it sets aside at once. */
function Meaning({
  props: { catalogue, nationName, diplomacy },
  terms,
  economy,
}: {
  props: PageProps;
  terms: readonly TreatyTerm[];
  economy: PageProps["economy"];
}) {
  const rules = catalogue.diplomacy;
  const needs = setAside(terms);
  const { nation } = diplomacy.draft;
  const debts = hiddenDebts(terms, nation ? nationName(nation) : t("diplomacy.theOtherNation"));
  return (
    <section aria-label={t("diplomacy.whatItMeans")} className="notice">
      <h4>
        {nation
          ? t("diplomacy.ifSignThis", { nation: nationName(nation) })
          : t("diplomacy.ifTheySignThis")}
      </h4>
      <Terms {...{ terms, catalogue, nationName }} />
      {debts && <p className="blocked">{debts}</p>}
      <p>
        {needs.length > 0
          ? t("diplomacy.sendingItSetsAsideAtOnce", { needs: listAmounts(needs, catalogue) })
          : t("diplomacy.sendingItSetsNothingAside")}{" "}
        {rules && t("diplomacy.itStaysOpenForHours", { hours: rules.proposal_hours })}
      </p>
      {economy && isShort(needs, economy) && (
        <p className="blocked">{t("diplomacy.thatIsMoreThanYouHave")}</p>
      )}
    </section>
  );
}

function Column({
  props,
  who,
  title,
  full,
  terms,
}: {
  props: PageProps;
  who: Direction;
  title: string;
  full: boolean;
  terms: readonly { term: TermDraft; problems: Problems }[];
}) {
  const id = useId();
  const { diplomacy, catalogue } = props;
  const { draft, setDraft } = diplomacy;
  const kinds = kindsFor(who, draft.terms);
  const [wanted, setWanted] = useState<Kind>();
  const kind = kinds.find((one) => one === wanted) ?? (kinds[0] as Kind); // Nothing fits only if no list is shown.
  const added = useRef(0);
  return (
    <fieldset className={who === "both" ? "stack wide" : "stack"}>
      <legend>{title}</legend>
      {terms.map(({ term, problems }) => (
        <Term
          key={term.id}
          {...{ props, term, problems, title }}
          isNew={term.id === added.current}
        />
      ))}
      {!full && kinds.length > 0 && (
        <div className="row">
          <label className="unseen" htmlFor={id}>
            {t("diplomacy.kindOfTerm", { title })}
          </label>
          <select id={id} value={kind} onChange={(event) => setWanted(event.target.value as Kind)}>
            {kinds.map((one) => (
              <option key={one} value={one}>
                {kindName(one)}
              </option>
            ))}
          </select>
          <button
            type="button"
            className="button quiet"
            onClick={() => {
              added.current = draft.next;
              setDraft(addTerm(draft, who, kind, catalogue.diplomacy));
            }}
          >
            {t("diplomacy.add")} <span className="unseen">{t("diplomacy.to", { title })}</span>
          </button>
        </div>
      )}
    </fieldset>
  );
}

function Term({
  props,
  term,
  problems,
  title,
  isNew,
}: {
  props: PageProps;
  term: TermDraft;
  problems: Problems;
  title: string;
  /** The player has just added it, so it gets the focus. */
  isNew: boolean;
}) {
  const { catalogue, diplomacy, economy, technology, nationName } = props;
  const { draft, setDraft } = diplomacy;
  const { kind, who, id } = term;
  const box = useRef<HTMLFieldSetElement>(null);
  // biome-ignore lint/correctness/useExhaustiveDependencies: only when it appears.
  useEffect(() => {
    if (isNew) {
      const term = box.current as HTMLFieldSetElement;
      const fields = term.querySelectorAll<HTMLElement>("input, select, button");
      (fields[1] ?? fields[0])?.focus(); // The first is the button that removes it.
    }
  }, []);
  const field = (name: Field) => ({
    value: term[name],
    problem: problems[name] ?? "",
    set: (value: string) => setDraft(changeTerm(draft, id, { [name]: value })),
  });
  const has =
    who === "give" && economy
      ? t("diplomacy.youHave", {
          listAmounts: listAmounts(
            [
              {
                good: term.good,
                amount: term.good ? (economy.stock.get(term.good) ?? 0n) : economy.finances.money,
              },
            ],
            catalogue,
          ),
        })
      : "";
  const them = draft.nation ? nationName(draft.nation) : t("diplomacy.theOtherNation");
  const asset = (
    <>
      <Select
        label={t("diplomacy.what")}
        none={t("diplomacy.money")}
        {...field("good")}
        options={[...catalogue.goods]
          .map((key) => [key, catalogue.good(key)] as const)
          .sort(([, a], [, b]) => compareTexts(a, b))}
      />
      <Text
        label={term.good ? t("diplomacy.howMuch") : t("diplomacy.howManyDucats")}
        hint={has}
        {...field("amount")}
      />
    </>
  );
  const schedule = (
    <>
      <Text label={t("diplomacy.everyHowManyHours")} {...field("every")} />
      <Text label={t("diplomacy.howManyTimes")} {...field("times")} />
    </>
  );
  const parts: Record<Kind, ReactNode> = {
    payment: (
      <>
        {asset}
        <Text
          label={t("diplomacy.afterHowManyHours")}
          hint={t("diplomacy.n0IsAtOnce")}
          {...field("hours")}
        />
      </>
    ),
    technology: (
      <Select
        label={t("diplomacy.technology")}
        none={t("diplomacy.chooseATechnology")}
        {...field("technology")}
        options={technologies(who, technology, props)}
      />
    ),
    subsidy: (
      <>
        {asset}
        {schedule}
      </>
    ),
    loan: (
      <>
        <Text
          label={t("diplomacy.howManyDucatsAreLent")}
          hint={
            who === "give" && economy
              ? t("diplomacy.youHave2", { money: formatMoney(economy.finances.money) })
              : ""
          }
          {...field("amount")}
        />
        <Text label={t("diplomacy.howManyArePaidBackIn")} {...field("repayment")} />
        {schedule}
      </>
    ),
    embargo: (
      <>
        <Select
          label={t("diplomacy.noTradeWith")}
          none={t("diplomacy.chooseANation")}
          {...field("nation")}
          options={othersOf(props)
            .filter(({ nation }) => nation !== draft.nation)
            .map(({ nation }) => [nation, nationName(nation)])}
        />
        <Hours {...field("hours")} />
      </>
    ),
    embassy: <Hours hint={t("diplomacy.eachSeesRoughFiguresOfThe")} {...field("hours")} />,
    tradeAgreement: <Hours hint={t("diplomacy.itNeedsEmbassies")} {...field("hours")} />,
    peace: <p className="hint">{t("diplomacy.theWarBetweenYouEndsWith")}</p>,
    nonAggressionPact: <Hours hint={t("diplomacy.warNeedsANoticeFirst")} {...field("hours")} />,
    defensivePact: (
      <Hours hint={t("diplomacy.eachCallsTheOtherWhenAttacked")} {...field("hours")} />
    ),
    vassalage: (
      <>
        <p className="hint">
          {who === "give"
            ? t("diplomacy.youBecomeTheVassalOf", { them })
            : t("diplomacy.becomesYourVassal", { them: atStart(them) })}
        </p>
        <Text label={t("diplomacy.tributeInPercentOfTheTaxes")} {...field("tribute")} />
      </>
    ),
    annexation: (
      <p className={who === "give" ? "blocked" : "hint"}>
        {who === "give"
          ? t("diplomacy.yourNationEndsAllItsProvinces", { them })
          : t("diplomacy.endsAsANationAndAll", { them: atStart(them) })}
      </p>
    ),
    alliance: <Hours hint={t("diplomacy.eachCallsTheOtherToEvery")} {...field("hours")} />,
  };
  return (
    <fieldset
      ref={box}
      className="term"
      aria-label={t("diplomacy.termOf", { title, kind: kindName(kind) })}
    >
      <div className="row">
        <strong className="grow">{kindName(kind)}</strong>
        <button
          type="button"
          className="button quiet"
          onClick={() => setDraft(removeTerm(draft, id))}
        >
          {t("diplomacy.remove")} <span className="unseen">{inText(kindName(kind))}</span>
        </button>
      </div>
      {parts[kind]}
    </fieldset>
  );
}

/** What the player can teach, or what they could learn next. Whether the others know it is not told. */
function technologies(
  who: Direction,
  technology: PageProps["technology"],
  { catalogue: { knowledge } }: PageProps,
): (readonly [string, string])[] {
  const known = technology?.known ?? new Set();
  return [...knowledge.techs.values()]
    .filter(({ key, needs }) =>
      who === "give" ? known.has(key) : !known.has(key) && needs.every((need) => known.has(need)),
    )
    .map(({ key, name, year }) => [key, t("diplomacy.from", { name, year: String(year) })] as const)
    .sort(([, a], [, b]) => compareTexts(a, b));
}

interface FieldProps {
  value: string;
  /** What is wrong with it, or empty. */
  problem: string;
  set: (value: string) => void;
}

const Hours = (props: FieldProps & { hint?: string }) => (
  <Text label={t("diplomacy.forHowManyHours")} {...props} />
);

function Text({
  label,
  hint = "",
  value,
  problem,
  set,
}: FieldProps & { label: string; hint?: string }) {
  const id = useId();
  return (
    <div>
      <label htmlFor={id}>{label}</label>
      <input
        id={id}
        inputMode="decimal"
        autoComplete="off"
        value={value}
        aria-invalid={problem !== ""}
        aria-describedby={problem || hint ? `${id}-hint` : undefined}
        onChange={(event) => set(event.target.value)}
      />
      <div id={`${id}-hint`}>
        {problem && <p className="blocked">{problem}</p>}
        {hint && <p className="hint">{hint}</p>}
      </div>
    </div>
  );
}

function Select({
  label,
  none,
  options,
  value,
  problem,
  set,
}: FieldProps & {
  label: string;
  /** What it says while nothing is chosen. */
  none: string;
  options: readonly (readonly [string, string])[];
}) {
  const id = useId();
  return (
    <div>
      <label htmlFor={id}>{label}</label>
      <select
        id={id}
        value={value}
        aria-invalid={problem !== ""}
        aria-describedby={problem ? `${id}-hint` : undefined}
        onChange={(event) => set(event.target.value)}
      >
        <option value="">{none}</option>
        {options.map(([key, name]) => (
          <option key={key} value={key}>
            {name}
          </option>
        ))}
      </select>
      <AboutNames text={options.find(([key]) => key === value)?.[1] ?? ""} />
      {problem && (
        <p id={`${id}-hint`} className="blocked">
          {problem}
        </p>
      )}
    </div>
  );
}
