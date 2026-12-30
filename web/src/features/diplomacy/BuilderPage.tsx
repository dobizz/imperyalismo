import { type FormEvent, type ReactNode, useEffect, useId, useRef, useState } from "react";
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
        {answers === undefined ? "Write a treaty" : `Answer ${name} with other terms`}
      </h3>
      <form className="stack" noValidate onSubmit={submit}>
        {answers === undefined ? (
          <Select
            label="With"
            none="Choose a nation"
            value={nation}
            problem={tried > 0 && !nation ? "Choose a nation." : ""}
            set={(key) => setDraft(changeNation(draft, key))}
            options={othersOf(props)
              .filter((one) => !annexed.has(one.nation) && !eliminated.has(one.nation))
              .map((one) => [one.nation, nationName(one.nation)])}
          />
        ) : (
          <p className="notice">
            {answered
              ? "Sending this ends their proposal."
              : "Their proposal is gone. It was withdrawn or has lapsed, so it can no longer be answered."}
          </p>
        )}
        <div className="columns">
          {column("give", "You give")}
          {column("get", "You get")}
          {column("both", "Both of you")}
        </div>
        {terms.some(({ kind }) => kind === "annexation") && (
          <p className="hint">An annexation is the only term of its treaty.</p>
        )}
        {full && <p className="hint">A treaty has at most {rules.terms_maximum} terms.</p>}
        {right.length > 0 && <Meaning {...{ props, terms: right, economy }} />}
        {tried > 0 && mistaken && (
          <p role="alert">
            {terms.length === 0
              ? "Add at least one term."
              : "Something is missing. Look at the fields above."}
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
            <p>This is so as soon as {name} signs your proposal. You are not asked again.</p>
          </Question>
        )}
        <div className="row">
          <button type="submit" className="button" aria-disabled={proposing}>
            {answers === undefined ? "Send proposal" : "Send answer"}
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
              Start again
            </button>
          )}
          {proposing && <span className="hint">Sent…</span>}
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
  const debts = hiddenDebts(terms, nation ? nationName(nation) : "the other nation");
  return (
    <section aria-label="What it means" className="notice">
      <h4>If {nation ? nationName(nation) : "they"} sign this</h4>
      <Terms {...{ terms, catalogue, nationName }} />
      {debts && <p className="blocked">{debts}</p>}
      <p>
        {needs.length > 0
          ? `Sending it sets aside ${listAmounts(needs, catalogue)} at once. You get that back if it is declined, withdrawn or lapses.`
          : "Sending it sets nothing aside."}
        {rules && ` It stays open for ${rules.proposal_hours} hours.`}
      </p>
      {economy && isShort(needs, economy) && <p className="blocked">That is more than you have.</p>}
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
            Kind of term: {title}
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
            Add <span className="unseen">to: {title}</span>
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
      ? `You have ${listAmounts(
          [
            {
              good: term.good,
              amount: term.good ? (economy.stock.get(term.good) ?? 0n) : economy.finances.money,
            },
          ],
          catalogue,
        )}.`
      : "";
  const them = draft.nation ? nationName(draft.nation) : "the other nation";
  const asset = (
    <>
      <Select
        label="What"
        none="Money"
        {...field("good")}
        options={[...catalogue.goods]
          .map((key) => [key, catalogue.good(key)] as const)
          .sort(([, a], [, b]) => a.localeCompare(b))}
      />
      <Text label={term.good ? "How much" : "How many ducats"} hint={has} {...field("amount")} />
    </>
  );
  const schedule = (
    <>
      <Text label="Every how many hours" {...field("every")} />
      <Text label="How many times" {...field("times")} />
    </>
  );
  const parts: Record<Kind, ReactNode> = {
    payment: (
      <>
        {asset}
        <Text label="After how many hours" hint="0 is at once." {...field("hours")} />
      </>
    ),
    technology: (
      <Select
        label="Technology"
        none="Choose a technology"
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
          label="How many ducats are lent"
          hint={who === "give" && economy ? `You have ${formatMoney(economy.finances.money)}.` : ""}
          {...field("amount")}
        />
        <Text label="How many are paid back in all" {...field("repayment")} />
        {schedule}
      </>
    ),
    embargo: (
      <>
        <Select
          label="No trade with"
          none="Choose a nation"
          {...field("nation")}
          options={othersOf(props)
            .filter(({ nation }) => nation !== draft.nation)
            .map(({ nation }) => [nation, nationName(nation)])}
        />
        <Hours {...field("hours")} />
      </>
    ),
    embassy: <Hours hint="Each sees rough figures of the other." {...field("hours")} />,
    tradeAgreement: <Hours hint="It needs embassies." {...field("hours")} />,
    peace: <p className="hint">The war between you ends with the signature.</p>,
    nonAggressionPact: <Hours hint="War needs a notice first." {...field("hours")} />,
    defensivePact: <Hours hint="Each calls the other when attacked." {...field("hours")} />,
    vassalage: (
      <>
        <p className="hint">
          {who === "give"
            ? `You become the vassal of ${them}`
            : `${upper(them)} becomes your vassal`}
          , without an end date.{" "}
          {who === "give"
            ? "You keep your nation, but cannot declare war or sign closer pacts, and those that you have end."
            : "You are called to every war that somebody declares on them. If you refuse, they are free."}
        </p>
        <Text label="Tribute, in percent of the taxes" {...field("tribute")} />
      </>
    ),
    annexation: (
      <p className={who === "give" ? "blocked" : "hint"}>
        {who === "give"
          ? `Your nation ends. All its provinces, goods, money and units go to ${them}.`
          : `${upper(them)} ends as a nation, and all it has goes to you, its debts too. Only a vassal can be annexed.`}
      </p>
    ),
    alliance: (
      <Hours
        hint="Each calls the other to every war, and sees what they see."
        {...field("hours")}
      />
    ),
  };
  return (
    <fieldset ref={box} className="term" aria-label={`${title}: ${kindName(kind)}`}>
      <div className="row">
        <strong className="grow">{kindName(kind)}</strong>
        <button
          type="button"
          className="button quiet"
          onClick={() => setDraft(removeTerm(draft, id))}
        >
          Remove <span className="unseen">{kindName(kind).toLowerCase()}</span>
        </button>
      </div>
      {parts[kind]}
    </fieldset>
  );
}

const upper = (words: string) => words.charAt(0).toUpperCase() + words.slice(1);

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
    .map(({ key, name, year }) => [key, `${name} (from ${year})`] as const)
    .sort(([, a], [, b]) => a.localeCompare(b));
}

interface FieldProps {
  value: string;
  /** What is wrong with it, or empty. */
  problem: string;
  set: (value: string) => void;
}

const Hours = (props: FieldProps & { hint?: string }) => (
  <Text label="For how many hours" {...props} />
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
