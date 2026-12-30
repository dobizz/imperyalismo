import { type FormEvent, useId, useRef, useState } from "react";
import { t } from "../../i18n";
import { KINDS, LONGEST, type SanctionKind } from "./moderation";

export interface NewSanction {
  kind: SanctionKind;
  reason: string;
  /** Null for one without an end. */
  days: number | null;
}

interface Props {
  busy: boolean;
  /** Resolves to whether it was issued. */
  onIssue: (sanction: NewSanction) => Promise<boolean>;
}

/** Decides about a sanction. The server checks whether the length fits the kind. */
export function SanctionForm({ busy, onIssue }: Props) {
  const id = useId();
  const form = useRef<HTMLFormElement>(null);
  const [kind, setKind] = useState<SanctionKind>("warning");
  const hasLength = kind !== "warning" && kind !== "ban";

  async function issue(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    const days = fields.get("days");
    const issued = await onIssue({
      kind,
      reason: String(fields.get("reason")),
      days: days ? Number(days) : null,
    });
    if (issued) {
      form.current?.reset();
      setKind("warning");
    }
  }

  return (
    <form ref={form} className="stack" onSubmit={issue}>
      <h4>{t("admin.issueASanction")}</h4>
      <label htmlFor={`${id}-kind`}>{t("admin.sanction")}</label>
      <select
        id={`${id}-kind`}
        value={kind}
        onChange={(event) => setKind(event.target.value as SanctionKind)}
      >
        {Object.entries(KINDS).map(([key, text]) => (
          <option key={key} value={key}>
            {text}
          </option>
        ))}
      </select>
      {hasLength && (
        <>
          <label htmlFor={`${id}-days`}>
            {kind === "suspension" ? t("admin.days") : t("admin.daysOrEmptyUntilSomebodyLifts")}
          </label>
          <input
            id={`${id}-days`}
            name="days"
            type="number"
            min={1}
            max={365}
            step={1}
            required={kind === "suspension"}
          />
        </>
      )}
      <label htmlFor={`${id}-reason`}>{t("admin.reason2")}</label>
      <textarea
        id={`${id}-reason`}
        name="reason"
        rows={4}
        required
        aria-describedby={`${id}-hint`}
      />
      <p id={`${id}-hint`} className="hint">
        {t("admin.thePlayerReadsThisSoDo", { most: LONGEST })}
      </p>
      <button type="submit" className="button danger" disabled={busy}>
        {t("admin.issueTheSanction")}
      </button>
    </form>
  );
}
