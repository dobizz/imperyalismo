import { type FormEvent, useEffect, useState } from "react";
import { t } from "../../i18n";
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
  ["invalid_settings", t("account.quietHoursNeedTwoDifferentTimes")],
  ["not_signed_in", t("account.youAreNoLongerSignedIn")],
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
      <h3>{t("account.alerts")}</h3>
      {failed && <p role="alert">{t("account.yourAlertsCouldNotBeLoaded")}</p>}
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
      setProblem(refusals.get(code) ?? t("account.yourAlertsCouldNotBeSaved"));
    }
    setSaving(false);
  }

  return (
    <form className="stack" onSubmit={save}>
      <p>{t("account.whatHappensWithinAMinuteComes")}</p>
      <Kinds
        legend={t("account.emailMeWhileIAmAway")}
        chosen={form.email}
        onChange={(email) => change({ email })}
      >
        {emailHint(email, sent.sends_email)}
      </Kinds>
      <Kinds
        legend={t("account.notifyMeInThisBrowser")}
        chosen={form.browser}
        onChange={chooseBrowser}
      >
        {browserHint(allowed, form.browser.length > 0)}
      </Kinds>
      <fieldset>
        <legend>{t("account.quietHours")}</legend>
        <label className="choice">
          <input
            type="checkbox"
            checked={form.quiet !== null}
            onChange={({ target }) => change({ quiet: target.checked ? NIGHT : null })}
          />
          {t("account.sendNothingAtNight")}
        </label>
        {form.quiet && <QuietHours form={form} quiet={form.quiet} change={change} />}
      </fieldset>
      <p role="alert">{problem}</p>
      <div className="row">
        <button type="submit" className="button" disabled={saving}>
          {t("account.saveAlerts")}
        </button>
        <span role="status">{saved && t("account.saved")}</span>
      </div>
    </form>
  );
}

function emailHint(address: string, sends: boolean) {
  if (!address) {
    return t("account.theGameKnowsNoEmailAddress");
  }
  return sends
    ? t("account.toAtMostEveryHalfHour", { address })
    : t("account.thisServerDoesNotSendEmails");
}

function browserHint(allowed: ReturnType<typeof permission>, wanted: boolean) {
  if (allowed === "unsupported") {
    return t("account.thisBrowserCannotShowNotifications");
  }
  if (allowed === "denied") {
    return t("account.thisBrowserBlocksNotificationsOfThe");
  }
  if (allowed === "default" && wanted) {
    return t("account.thisBrowserHasNotAllowedNotifications");
  }
  return t("account.whileAMatchIsOpenIn");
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
        {t("account.from")}
        <input
          type="time"
          required
          value={quiet.from}
          onChange={({ target }) => change({ quiet: { ...quiet, from: target.value } })}
        />
      </label>
      <label>
        {t("account.until")}
        <input
          type="time"
          required
          value={quiet.until}
          onChange={({ target }) => change({ quiet: { ...quiet, until: target.value } })}
        />
      </label>
      <label>
        {t("account.timeZone")}
        <select
          translate="no"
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
      <p className="hint">{t("account.whatHappensInBetweenComesAs")}</p>
    </div>
  );
}
