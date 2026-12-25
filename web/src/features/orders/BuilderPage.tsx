import { type FormEvent, useId, useMemo } from "react";
import { RuleAnswer, WorkerLevel } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";
import type { View } from "../../net/view";
import { othersOf } from "../diplomacy/shared";
import { joined } from "../economy/catalogue";
import { useFallbackFocus } from "../market/shared";
import { describeStance, STANCES } from "../units/words";
import {
  EMPTY_FORM,
  goodsOf,
  KINDS,
  type Kind,
  keyOf,
  LIMITS,
  type RuleForm,
  readForm,
  relationLimits,
  type StepForm,
  type Wrong,
} from "./rules";
import {
  Now,
  NumberField,
  optionsOf,
  type PageProps,
  PreviewNote,
  PreviewStatus,
  RadioField,
  Risks,
  SelectField,
  settingsOf,
} from "./shared";
import { usePreview } from "./usePreview";
import { describeChain, KIND_NAMES, sentence, TERM_NAMES } from "./words";

interface FieldProps extends PageProps {
  form: RuleForm;
  change: (changes: Partial<RuleForm>) => void;
  wrong: Wrong;
}

/** Writes a rule as a sentence with parts to fill in, and shows what it would do before it is saved. */
export function BuilderPage({ store, ...props }: PageProps & { store: MatchStore }) {
  const { standing, economy, orders, minute, ...names } = props;
  const { form, setForm } = orders;
  const id = useId();
  const { heading, around } = useFallbackFocus();
  const slots = economy.provinces.get(form.province)?.slots;
  const { kind, wrong } = readForm(form, names.catalogue, slots);
  const complete = Object.keys(wrong).length === 0;
  const { rule, on } = form;
  const preview = usePreview(
    store,
    complete ? { draft: { rule, on, kind } } : undefined,
    keyOf([settingsOf(standing), rule, on, kind]),
  );
  const mine = preview.rules.find((one) => one.draft && one.rule === rule);
  const others = standing.rules.filter((one) => one.on && one.rule !== rule);
  const treaties = kind.case === "answerProposals" || kind.case === "answerCalls";
  const chain = treaties
    ? describeChain([...others.map((one) => one.kind), ...(on ? [kind] : [])])
    : "";
  const busy = orders.isBusy(rule);
  const change = (changes: Partial<RuleForm>) => setForm({ ...form, ...changes });
  function submit(event: FormEvent) {
    event.preventDefault();
    if (complete && !busy) {
      orders.save(kind);
    }
  }
  const fields: FieldProps = { ...props, form, change, wrong };
  return (
    <section aria-labelledby={id} {...around}>
      <h3 id={id} ref={heading} tabIndex={-1}>
        {rule ? "Change a rule" : "New rule"}
      </h3>
      <form className="stack" onSubmit={submit}>
        <SelectField
          label="What should it do?"
          value={form.kind}
          set={(next) => change({ kind: next as Kind })}
          options={KINDS.map((key) => [key, KIND_NAMES[key]])}
        />
        <Fields {...fields} store={store} />
        <label className="choice">
          <input type="checkbox" checked={on} onChange={() => change({ on: !on })} />
          The rule is on
        </label>
        <section aria-label="The rule" className="term">
          <p>
            <strong>{sentence(kind, names)}</strong>
          </p>
          <Risks kind={kind} />
          {chain && <p className="blocked">{chain}</p>}
          {complete ? (
            <>
              {mine && (
                <Now shown={mine} names={names} title={preview.working ? "Before" : "Now"} />
              )}
              <PreviewStatus preview={preview} minute={minute} />
              <PreviewNote />
            </>
          ) : (
            <p className="hint">Fill in the rest to see what it would do now.</p>
          )}
        </section>
        <div className="row">
          <button type="submit" className="button" aria-disabled={busy}>
            {rule ? "Save the rule" : "Add the rule"}
          </button>
          {rule !== 0 && !busy && (
            <button
              type="button"
              className="button quiet"
              onClick={() => {
                setForm(EMPTY_FORM);
                orders.setPage("Rules");
              }}
            >
              Leave it as it is
            </button>
          )}
          {busy && <span className="hint">Sent…</span>}
        </div>
        {rule === 0 && (
          <p className="hint">A new rule is the last one. You can move it up in the list.</p>
        )}
      </form>
    </section>
  );
}

function Fields({ store, ...props }: FieldProps & { store: MatchStore }) {
  switch (props.form.kind) {
    case "trainWorkers":
      return <TrainFields {...props} />;
    case "buy":
    case "sell":
      return <TradeFields {...props} />;
    case "build":
      return <BuildFields {...props} />;
    case "recruit":
      return <RecruitFields {...props} />;
    case "stance":
    case "fallBack":
      return <UnitFields {...props} store={store} />;
    default:
      return <AnswerFields {...props} />;
  }
}

function ProvinceField({ economy, catalogue, form, change }: FieldProps) {
  return (
    <SelectField
      label="Province"
      value={form.province}
      set={(province) => change({ province })}
      options={optionsOf(economy.provinces.keys(), catalogue.province)}
      none="Choose a province"
    />
  );
}

function CountField({ form, change, wrong, hint }: FieldProps & { hint: string }) {
  const set = (count: string) => change({ count });
  return <NumberField label="At least" value={form.count} wrong={wrong.count} {...{ hint, set }} />;
}

function TrainFields(props: FieldProps) {
  const { form, change } = props;
  return (
    <>
      <ProvinceField {...props} />
      <RadioField
        legend="Workers"
        value={form.level}
        options={[
          [WorkerLevel.ARTISAN, "Artisans"],
          [WorkerLevel.MASTER, "Masters, who are trained from artisans"],
        ]}
        set={(level) => change({ level })}
      />
      <CountField {...props} hint="Those who wait for their training count." />
    </>
  );
}

function TradeFields({ catalogue, form, change, wrong }: FieldProps) {
  const buying = form.kind === "buy";
  return (
    <>
      <SelectField
        label="Good"
        value={form.good}
        set={(good) => change({ good })}
        options={optionsOf(catalogue.goods, catalogue.good)}
        none="Choose a good"
      />
      <NumberField
        label="Most in one offer"
        value={form.quantity}
        wrong={wrong.quantity}
        hint="In whole units."
        set={(quantity) => change({ quantity })}
      />
      <NumberField
        label="Price for a unit, in ducats"
        value={form.price}
        wrong={wrong.price}
        hint={
          buying
            ? "The most you pay, with your own tariff, which goes to your treasury."
            : "The least you get, after the tariff of the buyer."
        }
        set={(price) => change({ price })}
      />
      <NumberField
        label={buying ? "While the stock is under" : "While the stock is over"}
        value={form.stock}
        wrong={wrong.stock}
        hint={buying ? "What is on its way counts as stock." : "Write 0 to sell all there is."}
        set={(stock) => change({ stock })}
      />
    </>
  );
}

function BuildFields(props: FieldProps) {
  const { catalogue, form, change, wrong } = props;
  const { steps } = form;
  const edit = (id: number, changes: Partial<StepForm>) =>
    change({ steps: steps.map((step) => (step.id === id ? { ...step, ...changes } : step)) });
  const next = Math.max(...steps.map(({ id }) => id)) + 1;
  return (
    <>
      <ProvinceField {...props} />
      <p className="hint">
        The rule orders the first building of the list that is missing, whenever nothing else is
        being built there.
      </p>
      {steps.map(({ id, building, good, count }, place) => {
        const goods = goodsOf(building, catalogue);
        return (
          <fieldset key={id} className="term">
            <legend>Building {place + 1}</legend>
            <SelectField
              label="Building"
              value={building}
              set={(building) => edit(id, { building, good: "" })}
              options={optionsOf(catalogue.buildings, catalogue.building)}
              none="Choose a building"
            />
            {goods.length > 0 && (
              <SelectField
                label="Good to extract"
                value={good}
                set={(good) => edit(id, { good })}
                options={optionsOf(goods, catalogue.good)}
                none="Choose a good"
              />
            )}
            <NumberField
              label="Until the province has"
              value={count}
              wrong={wrong[`count ${place}`]}
              set={(count) => edit(id, { count })}
            />
            {steps.length > 1 && (
              <button
                type="button"
                className="button quiet"
                aria-label={`Leave out building ${place + 1}`}
                onClick={() => change({ steps: steps.filter((step) => step.id !== id) })}
              >
                Leave out
              </button>
            )}
          </fieldset>
        );
      })}
      {steps.length < LIMITS.steps && (
        <div className="row">
          <button
            type="button"
            className="button quiet"
            onClick={() =>
              change({ steps: [...steps, { id: next, building: "", good: "", count: "1" }] })
            }
          >
            Then another building
          </button>
        </div>
      )}
    </>
  );
}

function RecruitFields(props: FieldProps) {
  const { economy, catalogue, form, change } = props;
  const { unit } = catalogue.knowledge;
  const terms = economy.unitTerms.find((one) => one.unit === form.unit);
  const needs = catalogue.military.units.get(form.unit)?.requires ?? [];
  return (
    <>
      <RadioField
        legend="Where?"
        value={form.borders}
        options={[
          [false, "In one province"],
          [true, "In each border province"],
        ]}
        set={(borders) => change({ borders })}
      />
      {form.borders ? (
        <p className="hint">
          A border province touches one that you last saw another nation hold, unless that is your
          ally.
        </p>
      ) : (
        <ProvinceField {...props} />
      )}
      <SelectField
        label="Unit"
        value={form.unit}
        set={(unit) => change({ unit })}
        options={optionsOf(
          economy.unitTerms.map((one) => one.unit),
          unit,
        )}
        none="Choose a unit"
        hint={
          terms?.locked &&
          `Your nation cannot recruit it yet${needs.length > 0 ? `: it needs ${joined(needs.map(catalogue.knowledge.tech))}` : ""}. The rule waits for that.`
        }
      />
      <CountField {...props} hint="Those in training there count too." />
    </>
  );
}

function UnitFields({
  store,
  economy,
  catalogue,
  minute,
  form,
  change,
  wrong,
}: FieldProps & { store: MatchStore }) {
  // biome-ignore lint/correctness/useExhaustiveDependencies: the map is large, so it is read once a minute.
  const elsewhere = useMemo(() => {
    const places = placesIn((store.getState().view as View).hexes);
    return [...places].filter((key) => !economy.provinces.has(key));
  }, [store, economy, minute]);
  return (
    <>
      <RadioField
        legend="Which units?"
        value={form.scope}
        options={[
          ["land", "All land units"],
          ["sea", "All warships"],
          ["place", "Military units in one province or sea zone"],
        ]}
        set={(scope) => change({ scope })}
      />
      {form.scope === "place" && (
        <SelectField
          label="Province or sea zone"
          value={form.place}
          set={(place) => change({ place })}
          options={[]}
          groups={[
            {
              title: "Your provinces",
              options: optionsOf(economy.provinces.keys(), catalogue.province),
            },
            { title: "Elsewhere", options: optionsOf(elsewhere, catalogue.province) },
          ]}
          none="Choose a place"
          hint="The rule is about the units that are there at that time."
        />
      )}
      {form.kind === "stance" ? (
        <RadioField
          legend="Stance"
          value={form.stance}
          options={STANCES.map((stance) => [stance, describeStance(stance)] as const)}
          set={(stance) => change({ stance })}
        />
      ) : (
        <NumberField
          label="At how much of their full strength, in percent"
          value={form.percent}
          wrong={wrong.percent}
          hint={`From 0 to ${LIMITS.fallBack}. With 0 they never fall back, whatever the rules below say.`}
          set={(percent) => change({ percent })}
        />
      )}
      <p className="hint">If several rules are about a unit, the first one in the list decides.</p>
    </>
  );
}

/** All provinces and sea zones on the part of the map that the player knows. */
function placesIn(hexes: View["hexes"]): Set<string> {
  const places = new Set<string>();
  for (const row of hexes) {
    for (const hex of row) {
      if (hex?.province) {
        places.add(hex.province);
      }
    }
  }
  return places;
}

function AnswerFields(props: FieldProps) {
  const { catalogue, nationName, form, change, wrong } = props;
  const calls = form.kind === "answerCalls";
  const { answer, terms } = form;
  const accepts = answer === RuleAnswer.ACCEPT;
  const [least, most] = relationLimits(catalogue);
  return (
    <>
      <RadioField
        legend="What should it answer?"
        value={answer}
        options={[
          [RuleAnswer.ACCEPT, calls ? "Join the war" : "Accept"],
          [RuleAnswer.REFUSE, calls ? "Refuse" : "Decline"],
          [RuleAnswer.LEAVE, "Nothing: leave it for me"],
        ]}
        set={(answer) => change({ answer })}
      />
      <SelectField
        label="From"
        value={form.nation}
        set={(nation) => change({ nation })}
        options={[
          ["", "Anybody"],
          ...othersOf(props).map(({ nation }) => [nation, nationName(nation)] as const),
        ]}
      />
      <NumberField
        label={accepts ? "When our relation is at least" : "When our relation is at most"}
        value={form.relation}
        wrong={wrong.relation}
        hint={`From ${least} to ${most}. 0 is neutral.`}
        set={(relation) => change({ relation })}
      />
      {calls ? (
        <RadioField
          legend="In which wars?"
          value={form.attacked}
          options={[
            [true, "Only those in which the caller was attacked"],
            [false, "All wars of the caller"],
          ]}
          set={(attacked) => change({ attacked })}
        />
      ) : (
        <fieldset>
          <legend>{accepts ? "Which terms may it accept?" : "With any of which terms?"}</legend>
          {TERM_NAMES.map(([term, name]) => (
            <label key={term} className="choice">
              <input
                type="checkbox"
                checked={terms.includes(term)}
                onChange={() =>
                  change({
                    terms: terms.includes(term)
                      ? terms.filter((one) => one !== term)
                      : [...terms, term],
                  })
                }
              />
              {name.replace(/^an? /, "").replace(/^./, (first) => first.toUpperCase())}
            </label>
          ))}
          <p className="hint">
            {accepts
              ? "What the other side gives for nothing is accepted too. A proposal that asks goods, money or anything else of your nation never is."
              : "Without any, it is about every proposal."}
          </p>
        </fieldset>
      )}
      <p className="hint">
        The first rule in the list that is about a {calls ? "call" : "proposal"} decides. What no
        rule is about waits for you.
      </p>
    </>
  );
}
