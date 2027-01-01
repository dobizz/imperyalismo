import { useId, useMemo, useState, useSyncExternalStore } from "react";
import { compareTexts, formatNumber, formatSigned, type PlainKey, t } from "../../i18n";
import { Connection } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";
import type { Economy, View } from "../../net/view";
import type { Catalogue } from "../economy/catalogue";
import { Swatch } from "./Legend";
import { candidates, loadOf, type Measure, ownProvinces, STEPS, townsOf } from "./model";
import {
  estimate,
  type GovernanceData,
  hoursToRebellion,
  type Judgement,
  type Load,
  type SentRules,
  totalLoad,
} from "./rules";
import type { Governance } from "./useGovernance";

/** How the nation copes with its provinces, what another one would add, and the overlay of the map. */
export function GovernancePage({
  store,
  economy,
  catalogue,
  governance,
}: {
  store: MatchStore;
  economy: Economy;
  catalogue: Catalogue;
  governance: Governance;
}) {
  return (
    <>
      <Summary economy={economy} rules={catalogue.governance?.rules} />
      <Overlay governance={governance} />
      <Addition store={store} economy={economy} catalogue={catalogue} governance={governance} />
      <Provinces economy={economy} catalogue={catalogue} />
    </>
  );
}

const points = (count: number) => t("governance.points", { count });
const percent = (share: number) => t("economy.percent", { share });

function Summary({ economy, rules }: { economy: Economy; rules: SentRules | undefined }) {
  const { governance } = economy;
  if (!governance) {
    return <p>{t("governance.theServerHasNotSaidHow")}</p>;
  }
  const { load, capacity, overextensionPercent: over } = governance;
  const rate = Math.max(0, ...[...economy.provinces.values()].map((p) => p.unrestPerHour));
  return (
    <section aria-label={t("governance.summary")}>
      <h3>{t("governance.loadAndCapacity")}</h3>
      <dl className="facts">
        <dt>{t("governance.load")}</dt>
        <dd data-guide="load">{t("governance.ofACapacityOf", { load, capacity })}</dd>
        <dt>{t("governance.overextension")}</dt>
        <dd>{percent(over)}</dd>
        <dt>{t("governance.taxesThatComeIn")}</dt>
        <dd>{percent(governance.taxEfficiencyPercent)}</dd>
        <dt>{t("governance.armyAndNavyUpkeep")}</dt>
        <dd>{percent(governance.armyUpkeepPercent)}</dd>
        <dt>{t("governance.unrest")}</dt>
        <dd>
          {rate > 0 ? t("governance.anHourInEveryProvince", { rate }) : t("governance.doesNotRise")}
        </dd>
      </dl>
      {over > 0 ? (
        <p className="blocked">
          {t(rate > 0 ? "governance.overextendedAndUnrest" : "governance.overextended", {
            points: points(load - capacity),
          })}
        </p>
      ) : (
        <p>
          {load > capacity
            ? t("governance.theLoadIsOverTheCapacity")
            : t("governance.allIsWellThereIsRoom", { capacity: points(capacity - load) })}
        </p>
      )}
      {rules && (
        <p className="hint">
          {t("governance.whatHelpsAGovernorsSeatAdds", {
            capacity: rules.capacity_per_governor_seat,
          })}
        </p>
      )}
    </section>
  );
}

const MEASURES: readonly (readonly [Measure | undefined, string])[] = [
  [undefined, t("governance.off")],
  ["load", t("governance.load")],
  ["unrest", t("governance.unrest")],
];

function Overlay({ governance }: { governance: Governance }) {
  const { measure, show, chosen } = governance;
  return (
    <section aria-label={t("governance.mapOverlay")}>
      <h3>{t("governance.onTheMap")}</h3>
      <fieldset className="row">
        <legend className="unseen">{t("governance.colourMyProvincesBy")}</legend>
        {MEASURES.map(([value, name]) => (
          <button
            key={value ?? "off"}
            type="button"
            className="button quiet"
            aria-pressed={measure === value}
            onClick={() => show(value)}
          >
            {name}
          </button>
        ))}
      </fieldset>
      {measure && (
        <ul className="legend" aria-label={t("governance.legend")}>
          {STEPS[measure].map((words, step) => (
            <li key={words}>
              <Swatch look={step as 0 | 1 | 2} />
              {t(words)}
            </li>
          ))}
          {chosen && (
            <li>
              <Swatch look={3} />
              {t("governance.chosenToBeAdded")}
            </li>
          )}
        </ul>
      )}
      {measure && <p className="hint">{t("governance.itStaysOnTheMapWhen")}</p>}
    </section>
  );
}

function Addition({
  store,
  economy,
  catalogue,
  governance,
}: {
  store: MatchStore;
  economy: Economy;
  catalogue: Catalogue;
  governance: Governance;
}) {
  const id = useId();
  const [filter, setFilter] = useState("");
  // Towns are found as the player explores, and seldom.
  const towns = useSyncExternalStore(store.subscribe, () => store.getState().view?.towns);
  // biome-ignore lint/correctness/useExhaustiveDependencies: the view is read when these change.
  const known = useMemo(() => {
    // There is a view, because there is an economy.
    const view = store.getState().view as View;
    const byProvince = townsOf(view);
    return { own: ownProvinces(view, byProvince), others: candidates(view, byProvince) };
  }, [store, towns, economy]);
  const nation = useSyncExternalStore(store.subscribe, () => store.getState().view?.nation);

  const others = known.others
    .map((one) => ({ ...one, name: catalogue.province(one.province) }))
    .sort((a, b) => compareTexts(a.name, b.name));
  const chosen = others.find((one) => one.province === governance.chosen);
  const wanted = filter.trim().toLocaleLowerCase();
  const listed = others.filter(
    (one) => one === chosen || one.name.toLocaleLowerCase().includes(wanted),
  );
  const data = catalogue.governance;
  return (
    <section aria-label={t("governance.addAProvince")}>
      <h3>{t("governance.addAProvince")}</h3>
      {others.length === 0 ? (
        <p>{t("governance.youKnowTheTownOfNo")}</p>
      ) : (
        <>
          <p className="hint">{t("governance.seeWhatAProvinceOfOthers")}</p>
          <div>
            <label htmlFor={`${id}-filter`}>{t("governance.filterByName")}</label>
            <input
              id={`${id}-filter`}
              type="search"
              value={filter}
              onChange={(event) => setFilter(event.target.value)}
            />
          </div>
          <div>
            <label htmlFor={`${id}-province`}>{t("governance.provinceToAdd")}</label>
            <select
              id={`${id}-province`}
              value={chosen?.province ?? ""}
              onChange={(event) => governance.choose(event.target.value)}
            >
              <option value="">
                {listed.length === 0
                  ? t("governance.noProvinceHasThatName")
                  : t("governance.chooseOne")}
              </option>
              {listed.map((one) => (
                <option key={one.province} value={one.province}>
                  {one.name}
                </option>
              ))}
            </select>
          </div>
          <div className="row">
            <button type="button" className="button quiet" onClick={governance.pick}>
              {t("governance.chooseOnTheMap")}
            </button>
          </div>
        </>
      )}
      {chosen && economy.governance && data && (
        <Estimated
          // What was typed for one province must not go to another.
          key={chosen.province}
          data={data}
          catalogue={catalogue}
          question={{
            rules: data.rules,
            nationCulture: data.nationCulture(nation as string),
            nation: economy.governance,
            own: known.own,
            candidate: {
              province: chosen.province,
              town: chosen.town,
              culture: data.provinceCulture(chosen.province),
            },
          }}
        />
      )}
      {chosen && !data && <p>{t("governance.theNumbersForTheEstimateAre")}</p>}
    </section>
  );
}

const ROWS: readonly (readonly [PlainKey, (j: Judgement) => string])[] = [
  ["governance.load", (j) => formatNumber(j.load)],
  ["governance.capacity", (j) => formatNumber(j.capacity)],
  ["governance.overextension", (j) => percent(j.overextension)],
  ["governance.taxesThatComeIn", (j) => percent(j.taxEfficiency)],
  ["governance.armyAndNavyUpkeep", (j) => percent(j.armyUpkeep)],
  ["governance.unrestAnHour", (j) => formatSigned(j.unrestPerHour)],
];

function Estimated({
  data,
  catalogue,
  question,
}: {
  data: GovernanceData;
  catalogue: Catalogue;
  question: Omit<Parameters<typeof estimate>[0], "population">;
}) {
  const id = useId();
  const start = data.rules.start_population_province;
  const usual = (start - (start % 1000)) / 1000;
  const [typed, setTyped] = useState(String(usual));
  const population = /^\d{1,4}$/.test(typed) ? Number(typed) : undefined;
  const name = catalogue.province(question.candidate.province);
  const result = population === undefined ? undefined : estimate({ ...question, population });
  const others = result ? result.after.load - result.before.load - totalLoad(result.added) : 0;
  return (
    <>
      <h4>{t("governance.estimateFor", { name })}</h4>
      <div>
        <label htmlFor={id}>{t("governance.peopleThere")}</label>
        <input
          id={id}
          type="number"
          min={0}
          max={9999}
          step={1}
          inputMode="numeric"
          value={typed}
          aria-invalid={population === undefined}
          aria-describedby={`${id}-hint`}
          onChange={(event) => setTyped(event.target.value)}
        />
        <p id={`${id}-hint`} className="hint">
          {t("governance.youCannotKnowHowManyLive", { usual })}
        </p>
      </div>
      {!result && <p className="blocked">{t("governance.enterAWholeNumberOfPeople")}</p>}
      {result && (
        <>
          <p>
            {t("governance.itWouldAddOfLoad", {
              points: points(totalLoad(result.added)),
              parts: describeParts(result.added),
            })}
          </p>
          {others !== 0 && (
            <p>
              {t("governance.withNoCapitalDistancesAreMeasured", { change: formatSigned(others) })}
            </p>
          )}
          <table>
            <caption>{t("governance.estimateNowAndWith", { name })}</caption>
            <thead>
              <tr>
                <th scope="col">{t("governance.what")}</th>
                <th scope="col">{t("governance.now")}</th>
                <th scope="col">{t("governance.withIt")}</th>
              </tr>
            </thead>
            <tbody>
              {ROWS.map(([what, value]) => (
                <tr key={what}>
                  <th scope="row">{t(what)}</th>
                  <td>{value(result.before)}</td>
                  <td>{value(result.after)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="hint">{t("governance.thisIsAnEstimateDistanceIs")}</p>
        </>
      )}
    </>
  );
}

const describeParts = (load: Load) =>
  t("governance.basePeopleDistanceNew", {
    base: load.base,
    population: load.population,
    distance: load.distance,
    new: load.new,
    culture: load.culture,
  });

function Provinces({ economy, catalogue }: { economy: Economy; catalogue: Catalogue }) {
  const rules = catalogue.governance?.rules;
  const list = [...economy.provinces.values()]
    .map((province) => ({
      province,
      name: catalogue.province(province.province),
      load: loadOf(province),
    }))
    .sort((a, b) => totalLoad(b.load) - totalLoad(a.load) || compareTexts(a.name, b.name));
  return (
    <section aria-label={t("governance.loadByProvince")}>
      <h3>{t("governance.provinces")}</h3>
      {list.length === 0 ? (
        <p>{t("governance.theNationHasNoProvinces")}</p>
      ) : (
        <p className="hint">{t("governance.theGreatestLoadComesFirstA")}</p>
      )}
      <ul className="entries">
        {list.map(({ province, name, load }) => {
          const { unrest, unrestPerHour: perHour } = province;
          const capital = province.connection === Connection.CAPITAL;
          return (
            <li key={province.province}>
              <strong>
                {t(capital ? "governance.loadOfTheCapital" : "governance.loadOf", {
                  name,
                  load: totalLoad(load),
                })}
              </strong>
              <span className="hint">{describeParts(load)}</span>
              <span>
                {perHour === 0
                  ? t("governance.unrestOf100", { unrest })
                  : t(perHour > 0 ? "governance.unrestRising" : "governance.unrestFalling", {
                      unrest,
                      change: Math.abs(perHour),
                    })}
              </span>
              {capital && <span>{t("governance.theCapitalNeverRebelsItsUnrest")}</span>}
              {!capital && perHour > 0 && rules && (
                <span className="blocked">
                  {t("governance.atThisRateItRebelsIn", {
                    hours: hoursToRebellion(unrest, perHour, rules),
                  })}
                </span>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
