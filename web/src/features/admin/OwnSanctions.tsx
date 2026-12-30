import { type FormEvent, useId, useState } from "react";
import { formatFacts, t } from "../../i18n";
import { request } from "../../net/api";
import { useAction } from "../lobby/useAction";
import {
  type AppealStatus,
  appealApi,
  EFFECTS,
  KINDS,
  LONGEST,
  lasts,
  moment,
  OWN_SANCTIONS,
  type OwnSanction,
  REFUSALS,
} from "./moderation";
import { Outcome } from "./Outcome";
import { useLoaded } from "./useLoaded";

/** A warning has no end, so after this time it is only on the account page. */
const WARNING_SHOWN = 30 * 24 * 60 * 60 * 1000;

const APPEALS: Readonly<Record<AppealStatus, string>> = {
  open: t("admin.youHaveAppealedSomebodyElseThan"),
  granted: t("admin.yourAppealWasGranted"),
  rejected: t("admin.yourAppealWasRejectedThisIs"),
};

/**
 * Tells a player what moderators decided about them, and takes an appeal. It shows nothing to a player without
 * a sanction. `all` also shows what is over, and `Level` is that
 * of the heading.
 */
export function OwnSanctions({
  all = false,
  Level = "h3",
}: {
  all?: boolean;
  Level?: "h2" | "h3";
}) {
  const { data, error, reload } = useLoaded<{ sanctions: OwnSanction[] }>(OWN_SANCTIONS);
  const shown = data?.sanctions.filter(
    (one) =>
      all ||
      (one.in_force &&
        (one.kind !== "warning" || Date.now() - Date.parse(one.starts_at) < WARNING_SHOWN)),
  );
  if (!shown) {
    return error === undefined ? null : (
      <p role="alert">
        {t("admin.theDecisionsOfTheModeratorsAbout")}{" "}
        <button type="button" className="button quiet" onClick={reload}>
          {t("admin.loadThemAgain")}
        </button>
      </p>
    );
  }
  if (shown.length === 0) {
    return null;
  }
  return (
    <section aria-labelledby="decisions">
      <Level id="decisions">{t("admin.decisionsOfTheModerators")}</Level>
      {shown.map((one) => (
        <Decision key={one.id} sanction={one} onChange={reload} />
      ))}
    </section>
  );
}

function Decision({
  sanction: one,
  onChange,
}: {
  sanction: OwnSanction;
  onChange: () => Promise<void>;
}) {
  const [sent, setSent] = useState(false);
  const appeal = one.appeal ?? (sent ? "open" : null);
  return (
    <article className="notice" aria-label={KINDS[one.kind] ?? one.kind}>
      <p>
        <strong>{KINDS[one.kind] ?? one.kind}</strong>{" "}
        <span className="hint">
          {formatFacts([t("admin.since2", { start: moment(one.starts_at) }), lasts(one)])}
        </span>
      </p>
      <p>{t("admin.reason", { reason: one.reason })}</p>
      {one.in_force ? <p>{EFFECTS[one.kind]}</p> : <p>{t("admin.thisIsOver")}</p>}
      {sent && <Outcome text={t("admin.yourAppealWasSent")} />}
      {appeal && <p>{APPEALS[appeal]}</p>}
      {one.in_force && !appeal && (
        <AppealForm
          sanction={one.id}
          onSent={() => {
            setSent(true);
            onChange();
          }}
        />
      )}
    </article>
  );
}

function AppealForm({ sanction, onSent }: { sanction: string; onSent: () => void }) {
  const id = useId();
  const { busy, problem, run } = useAction(REFUSALS);
  function send(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const text = new FormData(event.currentTarget).get("text");
    run(async () => {
      await request("POST", appealApi(sanction), { text });
      onSent();
    });
  }
  return (
    <details>
      <summary>{t("admin.appealAgainstThis")}</summary>
      <form className="stack" onSubmit={send}>
        <label htmlFor={`${id}-text`}>{t("admin.whyIsThisDecisionWrong")}</label>
        <textarea
          id={`${id}-text`}
          name="text"
          rows={5}
          aria-describedby={`${id}-hint ${id}-problem`}
        />
        <p id={`${id}-hint`} className="hint">
          {t("admin.youCanAppealOnceWithAt", { most: LONGEST })}
        </p>
        <p id={`${id}-problem`} role="alert">
          {problem}
        </p>
        <button type="submit" className="button" disabled={busy}>
          {t("admin.sendTheAppeal")}
        </button>
      </form>
    </details>
  );
}
