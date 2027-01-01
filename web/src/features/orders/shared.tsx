import { type ReactNode, useId } from "react";
import { compareTexts, t } from "../../i18n";
import { Rich } from "../../i18n/Rich";
import type {
  RulePreview,
  StandingOrders,
  StandingRule,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { Economy, View } from "../../net/view";
import { AboutNames } from "../encyclopedia/NameLink";
import { formatMinutes, TICKS_PER_MINUTE } from "../technology/time";
import type { Preview } from "./usePreview";
import type { Orders } from "./useStandingOrders";
import { describePreview, type Names, risksOf } from "./words";

/** What every page about standing orders gets. */
export interface PageProps extends Names, Pick<View, "relations" | "minorNations"> {
  readonly standing: Readonly<StandingOrders>;
  readonly economy: Economy;
  /** The key of the player's nation. */
  readonly own: string;
  readonly minute: number;
  readonly orders: Orders;
}

/** What a preview depends on in the orders as they are. It leaves out what came of the last run. */
export const settingsOf = ({ rules, reserves }: StandingOrders) => [
  rules.map(({ rule, on, kind }) => [rule, on, kind]),
  reserves,
];

/** Says how old a preview is, why there is none, and lets the player ask again. */
export function PreviewStatus({ preview, minute }: { preview: Preview; minute: number }) {
  const { tick, working, problem, again } = preview;
  const age = tick === undefined ? 0 : minute - Math.floor(tick / TICKS_PER_MINUTE);
  const old = t("orders.thisPreviewIsOldTheRules", { age: formatMinutes(age) });
  return (
    <div className="row">
      <div role="status" className="grow">
        {working && <span className="hint">{t("orders.workingOutWhatTheRulesWould")}</span>}
        {problem && <span className="blocked">{problem}</span>}
        {!working && !problem && age > 0 && <span>{old}</span>}
        {!working && !problem && age <= 0 && tick !== undefined && (
          <span className="hint">{t("orders.thePreviewIsUpToDate")}</span>
        )}
      </div>
      <button
        type="button"
        className="button quiet"
        aria-disabled={working}
        onClick={working ? undefined : again}
      >
        {t("orders.lookAgain")}
      </button>
    </div>
  );
}

export function PreviewNote() {
  return <p className="hint">{t("orders.theServerWorksOutWhatYour")}</p>;
}

/** What one rule would do now. */
export function Now({
  shown,
  names,
  title = t("orders.now"),
}: {
  shown: RulePreview;
  names: Names;
  title?: string;
}) {
  return (
    <p>
      <Rich
        text="orders.previewOf"
        values={{ title: <strong>{title}</strong>, preview: describePreview(shown, names) }}
      />
    </p>
  );
}

export function Risks({ kind }: { kind: StandingRule["kind"] }) {
  const risks = risksOf(kind);
  return (
    risks.length > 0 && (
      <ul className="risks" aria-label={t("orders.whatThisRuleRisks")}>
        {risks.map((risk) => (
          <li key={risk}>{t(risk)}</li>
        ))}
      </ul>
    )
  );
}

/** A label with an input for a number, and below it what is wrong or a hint. */
export function NumberField({
  label,
  value,
  wrong,
  hint,
  set,
  guide,
}: {
  label: string;
  value: string;
  /** What is wrong with the value, or nothing. */
  wrong: string | undefined;
  hint?: string;
  set: (text: string) => void;
  /** How the guide of the tutorial finds it. */
  guide?: string;
}) {
  const id = useId();
  const shown = value.trim() ? wrong : undefined; // The browser asks for a field that is empty.
  return (
    <div>
      <label htmlFor={id}>{label}</label>
      <input
        id={id}
        data-guide={guide}
        required
        inputMode="decimal"
        autoComplete="off"
        value={value}
        aria-invalid={shown !== undefined}
        aria-describedby={`${id}-hint`}
        onChange={(event) => set(event.target.value)}
      />
      <p id={`${id}-hint`} className={shown ? "blocked" : "hint"}>
        {shown ?? hint}
      </p>
    </div>
  );
}

/** Names with keys, by name. */
export type Option = readonly [key: string, name: string];

export const optionsOf = (keys: Iterable<string>, name: (key: string) => string): Option[] =>
  [...new Set(keys)]
    .map((key): Option => [key, name(key)])
    .sort(([, a], [, b]) => compareTexts(a, b));

export function SelectField({
  label,
  value,
  set,
  options,
  groups = [],
  none,
  hint,
  guide,
}: {
  label: string;
  value: string;
  set: (value: string) => void;
  options: readonly Option[];
  /** More options below a heading. */
  groups?: readonly {
    readonly key: string;
    readonly title: string;
    readonly options: readonly Option[];
  }[];
  /** What it says when nothing is chosen. */
  none?: string;
  hint?: ReactNode;
  /** How the guide of the tutorial finds it. */
  guide?: string;
}) {
  const id = useId();
  const all = [...options, ...groups.flatMap((group) => group.options)];
  const known = !value || all.some(([key]) => key === value);
  return (
    <div>
      <label htmlFor={id}>{label}</label>
      <select
        id={id}
        data-guide={guide}
        required={none !== undefined}
        value={value}
        onChange={(event) => set(event.target.value)}
      >
        {none !== undefined && <option value="">{none}</option>}
        {!known && (
          <option value={value}>{t("orders.gone", { name: value.replaceAll("_", " ") })}</option>
        )}
        <Options options={options} />
        {groups.map((group) => (
          <optgroup key={group.key} label={group.title}>
            <Options options={group.options} />
          </optgroup>
        ))}
      </select>
      <AboutNames text={all.find(([key]) => key === value)?.[1] ?? ""} />
      {hint && <p className="hint">{hint}</p>}
    </div>
  );
}

const Options = ({ options }: { options: readonly Option[] }) =>
  options.map(([key, name]) => (
    <option key={key} value={key}>
      {name}
    </option>
  ));

export function RadioField<Value extends string | number | boolean>({
  legend,
  value,
  options,
  set,
}: {
  legend: string;
  value: Value;
  options: readonly (readonly [Value, string])[];
  set: (value: Value) => void;
}) {
  const id = useId();
  return (
    <fieldset>
      <legend>{legend}</legend>
      {options.map(([option, name]) => (
        <label key={String(option)} className="choice">
          <input type="radio" name={id} checked={option === value} onChange={() => set(option)} />
          {name}
        </label>
      ))}
    </fieldset>
  );
}
