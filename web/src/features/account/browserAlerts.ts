/**
 * Notifications of the browser, for a match that is open in a tab that nobody looks at. They come from the views that
 * the tab gets anyway, so they tell nothing that the player could not see. With the tab closed there are none.
 */
import { useEffect } from "react";
import { t } from "../../i18n";
import { request } from "../../net/api";
import { SolvencyStage } from "../../net/gen/imperyalismo/v1/server_pb";
import type { MatchStore } from "../../net/matchStore";
import type { View } from "../../net/view";
import { type AlertKind, eventsOf } from "../military/alerts";
import { AWAY_TICKS } from "../report/away";
import { ALERT_CHOICES, ALERTS_API, type AlertChoice, type SentAlertSettings } from "./alertKinds";

/** How long the first event waits for others to share its notification, as in the emails. */
export const WINDOW = 60_000;

const CHOICES: Partial<Record<AlertKind, AlertChoice>> = {
  ...({ war: "war", notice: "war", call: "war", siege: "siege" } as const),
  ...({ proposal: "proposal", counter: "proposal", question: "proposal" } as const),
};
const NOTHING: ReadonlySet<never> = new Set();

const stageOf = ({ economy }: View) => economy?.finances?.stage ?? SolvencyStage.UNSPECIFIED;

/** What happened between two views that a player can choose to hear of. */
export function choicesOf(before: View, now: View): AlertChoice[] {
  const found = eventsOf(before, now, NOTHING, NOTHING).flatMap(({ kind }) => CHOICES[kind] ?? []);
  if (before.economy && stageOf(now) > Math.max(stageOf(before), SolvencyStage.IN_DEBT)) {
    found.push("insolvency");
  }
  return found;
}

/** Whether this browser can show notifications, and may: "default" means that nobody has asked the player yet. */
export function permission(): NotificationPermission | "unsupported" {
  return "Notification" in window ? Notification.permission : "unsupported";
}

/** Collects what happens in one match, and shows it as one notification. */
export class BrowserAlerts {
  readonly #match: string;
  readonly #waiting = new Map<AlertChoice, number>();
  #timer: number | undefined;
  /** Grows when what waits is thrown away, so that an answer that comes later shows nothing. */
  #round = 0;

  constructor(match: string) {
    this.#match = match;
  }

  see(before: View, now: View) {
    // After a long absence the report says what happened.
    if (!document.hidden || permission() !== "granted" || now.tick - before.tick >= AWAY_TICKS) {
      return;
    }
    const first = this.#waiting.size === 0;
    for (const choice of choicesOf(before, now)) {
      this.#waiting.set(choice, (this.#waiting.get(choice) ?? 0) + 1);
    }
    if (first && this.#waiting.size > 0) {
      this.#wait(WINDOW);
    }
  }

  /** The player looks, or leaves the match. */
  clear() {
    window.clearTimeout(this.#timer);
    this.#waiting.clear();
    this.#round++;
  }

  #wait(milliseconds: number) {
    this.#timer = window.setTimeout(() => this.#show(), milliseconds);
  }

  async #show() {
    const round = this.#round;
    // Only now, so that opting out in another tab counts at once. Without an answer nothing is shown.
    const settings = await request<SentAlertSettings>("GET", ALERTS_API).catch(() => undefined);
    if (round !== this.#round) {
      return;
    }
    const lines = ALERT_CHOICES.flatMap(({ key, words }) => {
      const count = this.#waiting.get(key);
      return count && settings?.browser.includes(key)
        ? t("account.waiting", { what: words, count })
        : [];
    });
    if (settings && lines.length > 0 && settings.quiet_seconds > 0) {
      this.#wait(settings.quiet_seconds * 1000);
      return;
    }
    this.clear();
    if (lines.length > 0) {
      notify(this.#match, lines.join("\n"));
    }
  }
}

function notify(match: string, body: string) {
  // The same match in two tabs shows one. A newer one replaces the older, and still makes itself heard.
  const options = { body, tag: match, renotify: true };
  try {
    const notification = new Notification(t("app.imperyalismo"), options);
    notification.onclick = () => {
      window.focus();
      notification.close();
    };
  } catch {
    // Browsers on phones have the class, but let no page use it.
  }
}

/** Tells the player of a match in a tab that is out of sight. */
export function useBrowserAlerts(store: MatchStore, match: string) {
  useEffect(() => {
    const alerts = new BrowserAlerts(match);
    let before = store.getState().view;
    const unsubscribe = store.subscribe(() => {
      const { view } = store.getState();
      if (view && before && view !== before) {
        alerts.see(before, view);
      }
      before = view ?? before;
    });
    const onVisibility = () => {
      if (!document.hidden) {
        alerts.clear();
      }
    };
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      unsubscribe();
      document.removeEventListener("visibilitychange", onVisibility);
      alerts.clear();
    };
  }, [store, match]);
}
