import { type FormEvent, useEffect, useState } from "react";
import { ApiError, request } from "../../net/api";
import {
  ALERT_CHOICES,
  ALERTS_API,
  type AlertChoice,
  type AlertSettings,
  type SentAlertSettings,
} from "./alertKinds";
import { permission } from "./browserAlerts";

const refusals = new Map([
  [
    "invalid_settings",
    "Quiet hours need two different times and a time zone that the server knows.",
  ],
  ["not_signed_in", "You are no longer signed in. Reload the page."],
]);

const NIGHT = { from: "22:00", until: "07:00" };

/** What the player wants to hear of while away, and when. */
export function AlertsForm({ email }: { email: string }) {
  const [settings, setSettings] = useState<SentAlertSettings>();
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    request<SentAlertSettings>("GET", ALERTS_API, undefined, controller.signal)
      .then(setSettings)
      .catch(() => {
        if (!controller.signal.aborted) {
          setFailed(true);
        }
      });
    return () => controller.abort();
  }, []);
  return (
    <>
      <h3>Alerts</h3>
      {failed && <p role="alert">Your alerts could not be loaded. Reload the page.</p>}
      {settings && <Choices sent={settings} email={email} />}
    </>
  );
}

const ownZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";

function Choices({ sent, email }: { sent: SentAlertSettings; email: string }) {
  const [form, setForm] = useState<AlertSettings>({
    ...{ email: sent.email, browser: sent.browser, quiet: sent.quiet },
    time_zone: sent.time_zone || ownZone(),
  });
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState("");
  const [saved, setSaved] = useState(false);
  // It is not in the state of React, so it is read again whenever something changes.
  const [, setAsked] = useState(0);
  const allowed = permission();

  function change(changes: Partial<AlertSettings>) {
    setForm((old) => ({ ...old, ...changes }));
    setSaved(false);
  }

  function chooseBrowser(browser: readonly AlertChoice[]) {
    // Browsers ask the player only after a click, and ours is the one that turns something on.
    if (browser.length > form.browser.length && permission() === "default") {
      Notification.requestPermission().finally(() => setAsked((times) => times + 1));
    }
    change({ browser });
  }

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSaving(true);
    setProblem("");
    setSaved(false);
    try {
      await request("PUT", ALERTS_API, form);
      setSaved(true);
    } catch (error) {
      const code = error instanceof ApiError ? error.code : "";
      setProblem(refusals.get(code) ?? "Your alerts could not be saved. Please try again.");
    }
    setSaving(false);
  }

  return (
    <form className="stack" onSubmit={save}>
      <p>
        What happens within a minute comes as one message. It says how often something happened, and
        no names.
      </p>
      <Kinds
        legend="Email me while I am away"
        chosen={form.email}
        onChange={(email) => change({ email })}
      >
        {emailHint(email, sent.sends_email)}
      </Kinds>
      <Kinds legend="Notify me in this browser" chosen={form.browser} onChange={chooseBrowser}>
        {browserHint(allowed, form.browser.length > 0)}
      </Kinds>
      <fieldset>
        <legend>Quiet hours</legend>
        <label className="choice">
          <input
            type="checkbox"
            checked={form.quiet !== null}
            onChange={({ target }) => change({ quiet: target.checked ? NIGHT : null })}
          />
          Send nothing at night
        </label>
        {form.quiet && <QuietHours form={form} quiet={form.quiet} change={change} />}
      </fieldset>
      <p role="alert">{problem}</p>
      <div className="row">
        <button type="submit" className="button" disabled={saving}>
          Save alerts
        </button>
        <span role="status">{saved && "Saved."}</span>
      </div>
    </form>
  );
}

function emailHint(address: string, sends: boolean) {
  if (!address) {
    return "The game knows no email address of yours, so it cannot send you any.";
  }
  return sends
    ? `To ${address}, at most every half hour and 10 a day.`
    : "This server does not send emails yet. Your choice is kept.";
}

function browserHint(allowed: ReturnType<typeof permission>, wanted: boolean) {
  if (allowed === "unsupported") {
    return "This browser cannot show notifications.";
  }
  if (allowed === "denied") {
    return "This browser blocks notifications of the game. Allow them in its settings for this page.";
  }
  if (allowed === "default" && wanted) {
    return "This browser has not allowed notifications yet, so it shows none.";
  }
  return "While a match is open in a tab that you do not look at.";
}

function Kinds({
  legend,
  chosen,
  onChange,
  children,
}: {
  legend: string;
  chosen: readonly AlertChoice[];
  onChange: (chosen: readonly AlertChoice[]) => void;
  children: string;
}) {
  return (
    <fieldset>
      <legend>{legend}</legend>
      <p className="hint">{children}</p>
      {ALERT_CHOICES.map(({ key, words }) => (
        <label key={key} className="choice">
          <input
            type="checkbox"
            checked={chosen.includes(key)}
            onChange={({ target }) =>
              onChange(target.checked ? [...chosen, key] : chosen.filter((other) => other !== key))
            }
          />
          {words}
        </label>
      ))}
    </fieldset>
  );
}

function QuietHours({
  form,
  quiet,
  change,
}: {
  form: AlertSettings;
  quiet: NonNullable<AlertSettings["quiet"]>;
  change: (changes: Partial<AlertSettings>) => void;
}) {
  const zones = [
    ...new Set([form.time_zone, ownZone(), "UTC", ...Intl.supportedValuesOf("timeZone")]),
  ].sort();
  return (
    <div className="stack">
      <label>
        From
        <input
          type="time"
          required
          value={quiet.from}
          onChange={({ target }) => change({ quiet: { ...quiet, from: target.value } })}
        />
      </label>
      <label>
        Until
        <input
          type="time"
          required
          value={quiet.until}
          onChange={({ target }) => change({ quiet: { ...quiet, until: target.value } })}
        />
      </label>
      <label>
        Time zone
        <select
          value={form.time_zone}
          onChange={({ target }) => change({ time_zone: target.value })}
        >
          {zones.map((zone) => (
            <option key={zone} value={zone}>
              {zone.replaceAll("_", " ")}
            </option>
          ))}
        </select>
      </label>
      <p className="hint">What happens in between comes as one message afterwards.</p>
    </div>
  );
}
