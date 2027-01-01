import { type FormEvent, useId, useMemo } from "react";
import { t } from "../../i18n";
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
import { describeChain, KIND_NAMES, sentence, TERM_TITLES } from "./words";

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
        {rule ? t("orders.changeARule") : t("orders.newRule")}
      </h3>
      <form className="stack" onSubmit={submit}>
        <SelectField
          label={t("orders.whatShouldItDo")}
          value={form.kind}
          set={(next) => change({ kind: next as Kind })}
          options={KINDS.map((key) => [key, KIND_NAMES[key]])}
        />
        <Fields {...fields} store={store} />
        <label className="choice">
          <input type="checkbox" checked={on} onChange={() => change({ on: !on })} />
          {t("orders.theRuleIsOn")}
        </label>
        <section aria-label={t("orders.theRule")} className="term">
          <p>
            <strong>{sentence(kind, names)}</strong>
          </p>
          <Risks kind={kind} />
          {chain && <p className="blocked">{chain}</p>}
          {complete ? (
            <>
              {mine && (
                <Now
                  shown={mine}
                  names={names}
                  title={preview.working ? t("orders.before") : t("orders.now")}
                />
              )}
              <PreviewStatus preview={preview} minute={minute} />
              <PreviewNote />
            </>
          ) : (
            <p className="hint">{t("orders.fillInTheRestToSee")}</p>
          )}
        </section>
        <div className="row">
          <button type="submit" className="button" aria-disabled={busy}>
            {rule ? t("orders.saveTheRule") : t("orders.addTheRule")}
          </button>
          {rule !== 0 && !busy && (
            <button
              type="button"
              className="button quiet"
              onClick={() => {
                setForm(EMPTY_FORM);
                orders.setPage("rules");
              }}
            >
              {t("orders.leaveItAsItIs")}
            </button>
          )}
          {busy && <span className="hint">{t("orders.sent")}</span>}
        </div>
        {rule === 0 && <p className="hint">{t("orders.aNewRuleIsTheLast")}</p>}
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
      label={t("orders.province")}
      value={form.province}
      set={(province) => change({ province })}
      options={optionsOf(economy.provinces.keys(), catalogue.province)}
      none={t("orders.chooseAProvince")}
    />
  );
}

function CountField({ form, change, wrong, hint }: FieldProps & { hint: string }) {
  const set = (count: string) => change({ count });
  return (
    <NumberField
      label={t("orders.atLeast")}
      value={form.count}
      wrong={wrong.count}
      {...{ hint, set }}
    />
  );
}

function TrainFields(props: FieldProps) {
  const { form, change } = props;
  return (
    <>
      <ProvinceField {...props} />
      <RadioField
        legend={t("orders.workers")}
        value={form.level}
        options={[
          [WorkerLevel.ARTISAN, t("orders.artisans")],
          [WorkerLevel.MASTER, t("orders.mastersWhoAreTrainedFromArtisans")],
        ]}
        set={(level) => change({ level })}
      />
      <CountField {...props} hint={t("orders.thoseWhoWaitForTheirTraining")} />
    </>
  );
}

function TradeFields({ catalogue, form, change, wrong }: FieldProps) {
  const buying = form.kind === "buy";
  return (
    <>
      <SelectField
        label={t("orders.good")}
        value={form.good}
        set={(good) => change({ good })}
        options={optionsOf(catalogue.goods, catalogue.good)}
        none={t("orders.chooseAGood")}
      />
      <NumberField
        label={t("orders.mostInOneOffer")}
        value={form.quantity}
        wrong={wrong.quantity}
        hint={t("orders.inWholeUnits")}
        set={(quantity) => change({ quantity })}
      />
      <NumberField
        label={t("orders.priceForAUnitInDucats")}
        value={form.price}
        wrong={wrong.price}
        hint={buying ? t("orders.theMostYouPayWithYour") : t("orders.theLeastYouGetAfterThe")}
        set={(price) => change({ price })}
      />
      <NumberField
        label={buying ? t("orders.whileTheStockIsUnder") : t("orders.whileTheStockIsOver")}
        value={form.stock}
        wrong={wrong.stock}
        hint={buying ? t("orders.whatIsOnItsWayCounts") : t("orders.write0ToSellAllThere")}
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
      <p className="hint">{t("orders.theRuleOrdersTheFirstBuilding")}</p>
      {steps.map(({ id, building, good, count }, place) => {
        const goods = goodsOf(building, catalogue);
        return (
          <fieldset key={id} className="term">
            <legend>{t("orders.building", { place: place + 1 })}</legend>
            <SelectField
              label={t("orders.building2")}
              value={building}
              set={(building) => edit(id, { building, good: "" })}
              options={optionsOf(catalogue.buildings, catalogue.building)}
              none={t("orders.chooseABuilding")}
            />
            {goods.length > 0 && (
              <SelectField
                label={t("orders.goodToExtract")}
                value={good}
                set={(good) => edit(id, { good })}
                options={optionsOf(goods, catalogue.good)}
                none={t("orders.chooseAGood")}
              />
            )}
            <NumberField
              label={t("orders.untilTheProvinceHas")}
              value={count}
              wrong={wrong[`count ${place}`]}
              set={(count) => edit(id, { count })}
            />
            {steps.length > 1 && (
              <button
                type="button"
                className="button quiet"
                aria-label={t("orders.leaveOutBuilding", { place: place + 1 })}
                onClick={() => change({ steps: steps.filter((step) => step.id !== id) })}
              >
                {t("orders.leaveOut")}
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
            {t("orders.thenAnotherBuilding")}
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
        legend={t("orders.where")}
        value={form.borders}
        options={[
          [false, t("orders.inOneProvince")],
          [true, t("orders.inEachBorderProvince")],
        ]}
        set={(borders) => change({ borders })}
      />
      {form.borders ? (
        <p className="hint">{t("orders.aBorderProvinceTouchesOneThat")}</p>
      ) : (
        <ProvinceField {...props} />
      )}
      <SelectField
        label={t("orders.unit")}
        value={form.unit}
        set={(unit) => change({ unit })}
        options={optionsOf(
          economy.unitTerms.map((one) => one.unit),
          unit,
        )}
        none={t("orders.chooseAUnit")}
        hint={
          terms?.locked &&
          (needs.length > 0
            ? t("orders.yourNationCannotRecruitItYetNeeds", {
                technologies: joined(needs.map(catalogue.knowledge.tech)),
              })
            : t("orders.yourNationCannotRecruitItYet"))
        }
      />
      <CountField {...props} hint={t("orders.thoseInTrainingThereCountToo")} />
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
        legend={t("orders.whichUnits")}
        value={form.scope}
        options={[
          ["land", t("orders.allLandUnits")],
          ["sea", t("orders.allWarships")],
          ["place", t("orders.militaryUnitsInOneProvinceOr")],
        ]}
        set={(scope) => change({ scope })}
      />
      {form.scope === "place" && (
        <SelectField
          label={t("orders.provinceOrSeaZone")}
          value={form.place}
          set={(place) => change({ place })}
          options={[]}
          groups={[
            {
              key: "own",
              title: t("orders.yourProvinces"),
              options: optionsOf(economy.provinces.keys(), catalogue.province),
            },
            {
              key: "elsewhere",
              title: t("orders.elsewhere"),
              options: optionsOf(elsewhere, catalogue.province),
            },
          ]}
          none={t("orders.chooseAPlace")}
          hint={t("orders.theRuleIsAboutTheUnits")}
        />
      )}
      {form.kind === "stance" ? (
        <RadioField
          legend={t("orders.stance")}
          value={form.stance}
          options={STANCES.map((stance) => [stance, describeStance(stance)] as const)}
          set={(stance) => change({ stance })}
        />
      ) : (
        <NumberField
          label={t("orders.atHowMuchOfTheirFull")}
          value={form.percent}
          wrong={wrong.percent}
          hint={t("orders.from0ToWith0They", { fallBack: LIMITS.fallBack })}
          set={(percent) => change({ percent })}
        />
      )}
      <p className="hint">{t("orders.ifSeveralRulesAreAboutA")}</p>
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
        legend={t("orders.whatShouldItAnswer")}
        value={answer}
        options={[
          [RuleAnswer.ACCEPT, calls ? t("orders.joinTheWar") : t("orders.accept")],
          [RuleAnswer.REFUSE, calls ? t("orders.refuse") : t("orders.decline")],
          [RuleAnswer.LEAVE, t("orders.nothingLeaveItForMe")],
        ]}
        set={(answer) => change({ answer })}
      />
      <SelectField
        label={t("orders.from")}
        value={form.nation}
        set={(nation) => change({ nation })}
        options={[
          ["", t("orders.anybody")],
          ...othersOf(props).map(({ nation }) => [nation, nationName(nation)] as const),
        ]}
      />
      <NumberField
        label={accepts ? t("orders.whenOurRelationIsAtLeast") : t("orders.whenOurRelationIsAtMost")}
        value={form.relation}
        wrong={wrong.relation}
        hint={t("orders.fromTo0IsNeutral", { least, most })}
        set={(relation) => change({ relation })}
      />
      {calls ? (
        <RadioField
          legend={t("orders.inWhichWars")}
          value={form.attacked}
          options={[
            [true, t("orders.onlyThoseInWhichTheCaller")],
            [false, t("orders.allWarsOfTheCaller")],
          ]}
          set={(attacked) => change({ attacked })}
        />
      ) : (
        <fieldset>
          <legend>
            {accepts ? t("orders.whichTermsMayItAccept") : t("orders.withAnyOfWhichTerms")}
          </legend>
          {TERM_TITLES.map(([term, name]) => (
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
              {name}
            </label>
          ))}
          <p className="hint">
            {accepts ? t("orders.whatTheOtherSideGivesFor") : t("orders.withoutAnyItIsAboutEvery")}
          </p>
        </fieldset>
      )}
      <p className="hint">{calls ? t("orders.aboutCalls") : t("orders.aboutProposals")}</p>
    </>
  );
}
