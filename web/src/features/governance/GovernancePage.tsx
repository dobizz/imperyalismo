import { useId, useMemo, useState, useSyncExternalStore } from "react";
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

const points = (n: number) => (n === 1 ? "1 point" : `${n} points`);
const hours = (n: number) => (n === 1 ? "1 hour" : `${n} hours`);

function Summary({ economy, rules }: { economy: Economy; rules: SentRules | undefined }) {
  const { governance } = economy;
  if (!governance) {
    return <p>The server has not said how the nation is governed.</p>;
  }
  const { load, capacity, overextensionPercent: over } = governance;
  const rate = Math.max(0, ...[...economy.provinces.values()].map((p) => p.unrestPerHour));
  return (
    <section aria-label="Summary">
      <h3>Load and capacity</h3>
      <dl className="facts">
        <dt>Load</dt>
        <dd data-guide="load">
          {load} of a capacity of {capacity}
        </dd>
        <dt>Overextension</dt>
        <dd>{over}%</dd>
        <dt>Taxes that come in</dt>
        <dd>{governance.taxEfficiencyPercent}%</dd>
        <dt>Army and navy upkeep</dt>
        <dd>{governance.armyUpkeepPercent}%</dd>
        <dt>Unrest</dt>
        <dd>{rate > 0 ? `+${rate} an hour in every province` : "Does not rise"}</dd>
      </dl>
      {over > 0 ? (
        <p className="blocked">
          The nation is overextended: its load is {points(load - capacity)} over its capacity. Less
          tax comes in, the army and navy cost more{rate > 0 && ", and unrest grows"}.
        </p>
      ) : (
        <p>
          {load > capacity
            ? "The load is over the capacity by too little to matter yet."
            : `All is well. There is room for ${points(capacity - load)} more load.`}
        </p>
      )}
      {rules && (
        <p className="hint">
          What helps: a governor's seat adds {rules.capacity_per_governor_seat} to the capacity, and
          can be built on the Provinces page. Fewer provinces mean less load.
        </p>
      )}
    </section>
  );
}

const MEASURES: readonly (readonly [Measure | undefined, string])[] = [
  [undefined, "Off"],
  ["load", "Load"],
  ["unrest", "Unrest"],
];

function Overlay({ governance }: { governance: Governance }) {
  const { measure, show, chosen } = governance;
  return (
    <section aria-label="Map overlay">
      <h3>On the map</h3>
      <fieldset className="row">
        <legend className="unseen">Colour my provinces by</legend>
        {MEASURES.map(([value, name]) => (
          <button
            key={name}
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
        <ul className="legend" aria-label="Legend">
          {STEPS[measure].map((words, step) => (
            <li key={words}>
              <Swatch look={step as 0 | 1 | 2} />
              {words}
            </li>
          ))}
          {chosen && (
            <li>
              <Swatch look={3} />
              Chosen to be added
            </li>
          )}
        </ul>
      )}
      {measure && <p className="hint">It stays on the map when this panel closes.</p>}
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
    .sort((a, b) => a.name.localeCompare(b.name));
  const chosen = others.find((one) => one.province === governance.chosen);
  const wanted = filter.trim().toLocaleLowerCase();
  const listed = others.filter(
    (one) => one === chosen || one.name.toLocaleLowerCase().includes(wanted),
  );
  const data = catalogue.governance;
  return (
    <section aria-label="Add a province">
      <h3>Add a province</h3>
      {others.length === 0 ? (
        <p>You know the town of no province but your own. Explore to find one.</p>
      ) : (
        <>
          <p className="hint">See what a province of others would add to the load.</p>
          <div>
            <label htmlFor={`${id}-filter`}>Filter by name</label>
            <input
              id={`${id}-filter`}
              type="search"
              value={filter}
              onChange={(event) => setFilter(event.target.value)}
            />
          </div>
          <div>
            <label htmlFor={`${id}-province`}>Province to add</label>
            <select
              id={`${id}-province`}
              value={chosen?.province ?? ""}
              onChange={(event) => governance.choose(event.target.value)}
            >
              <option value="">
                {listed.length === 0 ? "No province has that name" : "Choose one"}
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
              Choose on the map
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
      {chosen && !data && <p>The numbers for the estimate are not there yet.</p>}
    </section>
  );
}

const ROWS: readonly (readonly [string, (j: Judgement) => string])[] = [
  ["Load", (j) => String(j.load)],
  ["Capacity", (j) => String(j.capacity)],
  ["Overextension", (j) => `${j.overextension}%`],
  ["Taxes that come in", (j) => `${j.taxEfficiency}%`],
  ["Army and navy upkeep", (j) => `${j.armyUpkeep}%`],
  ["Unrest an hour", (j) => `+${j.unrestPerHour}`],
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
      <h4>Estimate for {name}</h4>
      <div>
        <label htmlFor={id}>People there</label>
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
          You cannot know how many live there. Every province but a capital starts with {usual}.
        </p>
      </div>
      {!result && <p className="blocked">Enter a whole number of people, from 0 to 9999.</p>}
      {result && (
        <>
          <p>
            It would add {points(totalLoad(result.added))} of load: {describeParts(result.added)}.
          </p>
          {others !== 0 && (
            <p>
              With no capital, distances are measured from the first province. That would be this
              one, so your other provinces' load changes by {others > 0 && "+"}
              {others}.
            </p>
          )}
          <table>
            <caption>Estimate, now and with {name}</caption>
            <thead>
              <tr>
                <th scope="col">What</th>
                <th scope="col">Now</th>
                <th scope="col">With it</th>
              </tr>
            </thead>
            <tbody>
              {ROWS.map(([what, value]) => (
                <tr key={what}>
                  <th scope="row">{what}</th>
                  <td>{value(result.before)}</td>
                  <td>{value(result.after)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          <p className="hint">
            This is an estimate. Distance is a straight line to your capital, and may get shorter
            once the province is connected. The load for being new ends after a while. A governor's
            seat already there would add capacity; none is counted.
          </p>
        </>
      )}
    </>
  );
}

const describeParts = (load: Load) =>
  `base ${load.base}, people ${load.population}, distance ${load.distance}, new ${load.new}, ` +
  `culture ${load.culture}`;

function Provinces({ economy, catalogue }: { economy: Economy; catalogue: Catalogue }) {
  const rules = catalogue.governance?.rules;
  const list = [...economy.provinces.values()]
    .map((province) => ({
      province,
      name: catalogue.province(province.province),
      load: loadOf(province),
    }))
    .sort((a, b) => totalLoad(b.load) - totalLoad(a.load) || a.name.localeCompare(b.name));
  return (
    <section aria-label="Load by province">
      <h3>Provinces</h3>
      {list.length === 0 ? (
        <p>The nation has no provinces.</p>
      ) : (
        <p className="hint">
          The greatest load comes first. A nation loses at most one province an hour to rebellion,
          the one with the greatest load.
        </p>
      )}
      <ul className="entries">
        {list.map(({ province, name, load }) => {
          const { unrest, unrestPerHour: perHour } = province;
          const capital = province.connection === Connection.CAPITAL;
          return (
            <li key={province.province}>
              <strong>
                {name}
                {capital && " (capital)"}: load {totalLoad(load)}
              </strong>
              <span className="hint">{describeParts(load)}</span>
              <span>
                Unrest {unrest} of 100
                {perHour > 0 && `, rising by ${perHour} an hour`}
                {perHour < 0 && `, falling by ${-perHour} an hour`}.
              </span>
              {capital && <span>The capital never rebels: its unrest stops at 99.</span>}
              {!capital && perHour > 0 && rules && (
                <span className="blocked">
                  At this rate it rebels in about {hours(hoursToRebellion(unrest, perHour, rules))}.
                </span>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
