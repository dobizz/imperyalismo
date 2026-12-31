import {
  type FormEvent,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";
import { compareTexts, t } from "../../i18n";
import { type Spy, SpyMission } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";
import type { Espionage, HexRow, Technology } from "../../net/view";
import { formatMoney } from "../economy/amounts";
import type { Catalogue } from "../economy/catalogue";
import type { Orders } from "../economy/useOrders";
import { AboutNames } from "../encyclopedia/NameLink";
import { useFallbackFocus } from "../market/shared";
import { formatMinutes, TICKS_PER_MINUTE } from "../technology/time";
import { inTreeOrder, standing } from "../technology/tree";
import { describeKnowledgeProblem } from "../technology/words";
import { foreignProvinces } from "./provinces";
import {
  describeAge,
  describeDuty,
  describeReport,
  explainMission,
  MISSIONS,
  type Names,
} from "./words";

interface Props {
  espionage: Espionage;
  technology: Technology;
  catalogue: Catalogue;
  nationName: (key: string) => string;
  /** The keys of the other nations in the match. */
  rivals: readonly string[];
  year: number | undefined;
  orders: Orders;
  store: MatchStore;
}

/** A spy can take a mission unless it is on one abroad. */
const isFree = ({ mission }: Spy) =>
  mission === SpyMission.UNSPECIFIED || mission === SpyMission.COUNTER_SPY;

const NO_MAP: readonly HexRow[] = [];

export function SpiesPage(props: Props) {
  const { store } = props;
  // In whole minutes, so that it is drawn once a minute and not with every view.
  const minute = useSyncExternalStore(store.subscribe, () =>
    Math.floor((store.getState().view?.tick ?? 0) / TICKS_PER_MINUTE),
  );
  const [chosen, setChosen] = useState(0);
  const mission = useRef<HTMLSelectElement>(null);
  const plan = (id: number) => {
    setChosen(id);
    mission.current?.focus();
  };
  return (
    <>
      <SpyList {...props} minute={minute} plan={plan} />
      <MissionForm {...props} chosen={chosen} setChosen={setChosen} missionSelect={mission} />
      <Reports {...props} minute={minute} />
    </>
  );
}

type Question = { spy: number; action: "recall" | "dismiss" };

function SpyList(props: Props & { minute: number; plan: (spy: number) => void }) {
  const { espionage, orders, minute, plan } = props;
  const { heading, around } = useFallbackFocus();
  const [question, setQuestion] = useState<Question>();
  const keep = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (question) {
      keep.current?.focus();
    }
  }, [question]);
  const spies = [...espionage.spies.values()].sort((a, b) => a.id - b.id);
  const hiring = orders.pending("recruitSpy").length > 0;
  const busy = new Set(
    [
      ...orders.pending("sendSpy"),
      ...orders.pending("recallSpy"),
      ...orders.pending("dismissSpy"),
    ].map(({ spy }) => spy),
  );
  const carryOut = ({ spy, action }: Question) => {
    setQuestion(undefined);
    const value = { spy };
    orders.send(
      action === "recall" ? { case: "recallSpy", value } : { case: "dismissSpy", value },
      describeKnowledgeProblem,
    );
  };
  return (
    <section aria-label={t("espionage.yourSpies")} {...around}>
      <h3 ref={heading} tabIndex={-1}>
        {t("espionage.yourSpies")}
      </h3>
      <p>{t("espionage.ofAtMost", { length: spies.length, mostSpies: espionage.mostSpies })}</p>
      {/* A button that is disabled loses the focus, so meanwhile they only do nothing. */}
      <div className="row">
        <button
          type="button"
          className="button"
          aria-disabled={hiring}
          onClick={() =>
            hiring || orders.send({ case: "recruitSpy", value: {} }, describeKnowledgeProblem)
          }
        >
          {t("espionage.hireASpyFor", { recruitPrice: formatMoney(espionage.recruitPrice) })}
        </button>
        {hiring && <span className="hint">{t("espionage.hiring")}</span>}
      </div>
      <ul className="entries">
        {spies.map((spy) => {
          const { id, skill, mission } = spy;
          const waiting = busy.has(id);
          const ask = (action: Question["action"]) => () =>
            waiting || setQuestion({ spy: id, action });
          return (
            <li key={id}>
              <h4>{t("espionage.spy", { id })}</h4>
              <p>{t("espionage.skill", { skill })}</p>
              <p>{describeDuty(spy, minute, props)}</p>
              {question?.spy === id ? (
                <fieldset className="stack">
                  <legend>
                    {question.action === "recall"
                      ? t("espionage.recallSpyNothingIsPaidBack", { id })
                      : t("espionage.dismissSpyForGoodNothingIs", { id })}
                  </legend>
                  <div className="row">
                    <button
                      type="button"
                      className="button danger"
                      onClick={() => carryOut(question)}
                    >
                      {question.action === "recall"
                        ? t("espionage.yesRecall")
                        : t("espionage.yesDismiss")}
                    </button>
                    <button
                      type="button"
                      ref={keep}
                      className="button quiet"
                      onClick={() => setQuestion(undefined)}
                    >
                      {t("espionage.noKeepAsItIs")}
                    </button>
                  </div>
                </fieldset>
              ) : (
                <div className="row">
                  {isFree(spy) && (
                    <button
                      type="button"
                      className="button quiet"
                      aria-label={t("espionage.sendSpy", { id })}
                      aria-disabled={waiting}
                      onClick={() => waiting || plan(id)}
                    >
                      {t("espionage.send")}
                    </button>
                  )}
                  {mission !== SpyMission.UNSPECIFIED && (
                    <button
                      type="button"
                      className="button quiet"
                      aria-label={t("espionage.recallSpy", { id })}
                      aria-disabled={waiting}
                      onClick={ask("recall")}
                    >
                      {t("espionage.recall")}
                    </button>
                  )}
                  <button
                    type="button"
                    className="button danger"
                    aria-label={t("espionage.dismissSpy", { id })}
                    aria-disabled={waiting}
                    onClick={ask("dismiss")}
                  >
                    {t("espionage.dismiss")}
                  </button>
                  {waiting && <span className="hint">{t("espionage.waiting")}</span>}
                </div>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}

function Choice({
  label,
  value,
  set,
  none,
  options,
  select,
}: {
  label: string;
  value: string;
  set: (value: string) => void;
  none: string;
  options: readonly (readonly [string, string])[];
  select?: React.RefObject<HTMLSelectElement | null>;
}) {
  const id = useId();
  return (
    <div>
      <label htmlFor={id}>{label}</label>
      <select id={id} ref={select} required value={value} onChange={(e) => set(e.target.value)}>
        <option value="">{none}</option>
        {options.map(([key, name]) => (
          <option key={key} value={key}>
            {name}
          </option>
        ))}
      </select>
      <AboutNames text={options.find(([key]) => key === value)?.[1] ?? ""} />
    </div>
  );
}

function MissionForm({
  espionage,
  technology,
  catalogue,
  nationName,
  rivals,
  year,
  orders,
  store,
  chosen,
  setChosen,
  missionSelect,
}: Props & {
  chosen: number;
  setChosen: (spy: number) => void;
  missionSelect: React.RefObject<HTMLSelectElement | null>;
}) {
  const { heading, around } = useFallbackFocus();
  const [wanted, setWanted] = useState("");
  const [province, setProvince] = useState("");
  const [nation, setNation] = useState("");
  const [tech, setTech] = useState("");
  const hexes = useSyncExternalStore(store.subscribe, () => store.getState().view?.hexes ?? NO_MAP);
  const own = useSyncExternalStore(store.subscribe, () => store.getState().view?.nation);
  const minors = useSyncExternalStore(store.subscribe, () => store.getState().view?.minorNations);
  const foreign = useMemo(
    () => foreignProvinces(hexes, own).filter(({ owner }) => !minors?.has(owner)),
    [hexes, own, minors],
  );

  const free = [...espionage.spies.values()].filter(isFree).sort((a, b) => a.id - b.id);
  const spy = free.find(({ id }) => id === chosen) ?? free[0];
  const missions = MISSIONS.filter(
    ([kind]) => kind !== SpyMission.COUNTER_SPY || spy?.mission !== SpyMission.COUNTER_SPY,
  );
  const mission = missions.find(([kind]) => String(kind) === wanted)?.[0];

  const provinces = foreign
    .map(
      (at) =>
        [at.province, `${catalogue.province(at.province)} (${nationName(at.owner)})`] as const,
    )
    .sort(([, a], [, b]) => compareTexts(a, b));
  const nations = rivals
    .map((key) => [key, nationName(key)] as const)
    .sort(([, a], [, b]) => compareTexts(a, b));
  const technologies = inTreeOrder(catalogue.knowledge.techs)
    .filter((info) => {
      const { state } = standing(info, technology, year);
      // Theft adds to research that is queued too, as long as it could go on.
      return (
        year !== undefined &&
        info.year <= year &&
        state !== "known" &&
        info.needs.every((need) => technology.known.has(need))
      );
    })
    .map(({ key, name }) => [key, name] as const);
  // What was chosen may have gone since.
  const offered = (value: string, options: readonly (readonly [string, string])[]) =>
    options.some(([key]) => key === value) ? value : "";
  const inProvince = mission === SpyMission.SCOUT || mission === SpyMission.SABOTAGE;
  const stealing = mission === SpyMission.STEAL_TECHNOLOGY;
  const terms = espionage.missions.find((entry) => entry.mission === mission);
  const chance = spy?.chances.find((entry) => entry.mission === mission);
  const sending = orders.pending("sendSpy").length > 0;

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (sending || !spy || mission === undefined) {
      return;
    }
    const accepted = await orders.send(
      {
        case: "sendSpy",
        value: {
          spy: spy.id,
          mission,
          ...(inProvince && { province: offered(province, provinces) }),
          ...(stealing && {
            nation: offered(nation, nations),
            technology: offered(tech, technologies),
          }),
        },
      },
      describeKnowledgeProblem,
    );
    if (accepted) {
      setWanted("");
    }
  }

  return (
    <section aria-label={t("espionage.planAMission")} {...around}>
      <h3 ref={heading} tabIndex={-1}>
        {t("espionage.planAMission")}
      </h3>
      {!spy && <p>{t("espionage.noSpyIsFreeHireOne")}</p>}
      {spy && (
        <form className="stack" onSubmit={submit}>
          <Choice
            label={t("espionage.spy2")}
            none={t("espionage.chooseASpy")}
            value={String(spy.id)}
            set={(value) => setChosen(Number(value))}
            options={free.map(({ id, skill }) => [
              String(id),
              t("espionage.spySkill", { id, skill }),
            ])}
          />
          <Choice
            label={t("espionage.mission")}
            none={t("espionage.chooseAMission")}
            select={missionSelect}
            value={mission === undefined ? "" : wanted}
            set={setWanted}
            options={missions.map(([kind, name]) => [String(kind), name])}
          />
          {inProvince && (
            <>
              <Choice
                label={t("espionage.province")}
                none={t("espionage.chooseAProvince")}
                value={offered(province, provinces)}
                set={setProvince}
                options={provinces}
              />
              <p className="hint">
                {provinces.length > 0
                  ? t("espionage.provincesOfOthersThatYouHave")
                  : t("espionage.youHaveSeenNoProvinceOf")}
              </p>
            </>
          )}
          {stealing && (
            <>
              <Choice
                label={t("espionage.nation")}
                none={t("espionage.chooseANation")}
                value={offered(nation, nations)}
                set={setNation}
                options={nations}
              />
              <Choice
                label={t("espionage.technology")}
                none={t("espionage.chooseATechnology")}
                value={offered(tech, technologies)}
                set={setTech}
                options={technologies}
              />
              <p className="hint">{t("espionage.technologiesWhoseYearHasComeAnd")}</p>
            </>
          )}
          {mission !== undefined && <p>{explainMission(mission)}</p>}
          {terms && (
            <>
              <dl className="facts">
                <dt>{t("espionage.price")}</dt>
                <dd>{t("espionage.paidNowAndNotPaidBack", { price: formatMoney(terms.price) })}</dd>
                <dt>{t("espionage.length")}</dt>
                <dd>{formatMinutes(terms.minutes)}</dd>
                {chance && (
                  <>
                    <dt>{t("espionage.chanceOfSuccess")}</dt>
                    <dd>{chance.successPercent}%</dd>
                    <dt>{t("espionage.chanceOfCapture")}</dt>
                    <dd>
                      {t("espionage.atLeast", { leastCapturePercent: chance.leastCapturePercent })}
                    </dd>
                  </>
                )}
              </dl>
              <p className="hint">{t("espionage.nobodyCanKnowAboutTheCounter")}</p>
            </>
          )}
          <div className="row">
            <button type="submit" className="button" aria-disabled={sending}>
              {t("espionage.sendOnTheMission")}
            </button>
          </div>
        </form>
      )}
    </section>
  );
}

function Reports({ espionage, minute, ...names }: Props & { minute: number }) {
  const reports = [...espionage.reports.values()].sort((a, b) => b.number - a.number);
  const shared: Names = names;
  return (
    <section aria-label={t("espionage.reports")}>
      <h3>{t("espionage.reports")}</h3>
      {reports.length === 0 && <p>{t("espionage.thereAreNoReportsYet")}</p>}
      <ol className="entries">
        {reports.map((report) => (
          <li key={report.number}>
            <p>{describeReport(report, minute, shared)}</p>
            <p className="hint">{describeAge(report.tick, minute)}</p>
          </li>
        ))}
      </ol>
    </section>
  );
}
