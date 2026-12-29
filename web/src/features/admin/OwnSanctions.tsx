import { type FormEvent, useId, useState } from "react";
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
  open: "You have appealed. Somebody else than the moderator who decided this will look at it.",
  granted: "Your appeal was granted.",
  rejected: "Your appeal was rejected. This is final.",
};

/**
 * Tells a player what moderators decided about them, and takes an appeal. It shows nothing to a player without
 * a sanction. `all` also shows what is over.
 */
export function OwnSanctions({ all = false }: { all?: boolean }) {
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
        The decisions of the moderators about your account could not be loaded.{" "}
        <button type="button" className="button quiet" onClick={reload}>
          Load them again
        </button>
      </p>
    );
  }
  if (shown.length === 0) {
    return null;
  }
  return (
    <section aria-labelledby="decisions">
      <h3 id="decisions">Decisions of the moderators</h3>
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
          {[`Since ${moment(one.starts_at)}`, lasts(one)].filter(Boolean).join(" · ")}
        </span>
      </p>
      <p>Reason: {one.reason}</p>
      {one.in_force ? <p>{EFFECTS[one.kind]}</p> : <p>This is over.</p>}
      {sent && <Outcome text="Your appeal was sent." />}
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
      <summary>Appeal against this</summary>
      <form className="stack" onSubmit={send}>
        <label htmlFor={`${id}-text`}>Why is this decision wrong?</label>
        <textarea
          id={`${id}-text`}
          name="text"
          rows={5}
          aria-describedby={`${id}-hint ${id}-problem`}
        />
        <p id={`${id}-hint`} className="hint">
          {`You can appeal once, with at most ${LONGEST} characters. The result will be shown here.`}
        </p>
        <p id={`${id}-problem`} role="alert">
          {problem}
        </p>
        <button type="submit" className="button" disabled={busy}>
          Send the appeal
        </button>
      </form>
    </details>
  );
}
