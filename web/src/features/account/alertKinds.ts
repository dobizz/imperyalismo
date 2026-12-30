/** The alerts that a player can choose. The server decides which there are, see server/internal/notify. */
import { t } from "../../i18n";
export type AlertChoice = "war" | "siege" | "insolvency" | "proposal";

/** The words are those of the emails. */
export const ALERT_CHOICES: readonly { readonly key: AlertChoice; readonly words: string }[] = [
  { key: "war", words: t("account.warsNoticesOfWarAndCalls") },
  { key: "siege", words: t("account.siegesOfYourTowns") },
  { key: "insolvency", words: t("account.insolvencyAndBankruptcy") },
  { key: "proposal", words: t("account.proposalsAndQuestionsThatWaitFor") },
];

export const ALERTS_API = "/api/account/alerts";

/** What the player can change. */
export interface AlertSettings {
  readonly email: readonly AlertChoice[];
  readonly browser: readonly AlertChoice[];
  /** Times of the day such as "22:00", by the clock of the time zone. */
  readonly quiet: { readonly from: string; readonly until: string } | null;
  /** Empty until the player has chosen something. */
  readonly time_zone: string;
}

export interface SentAlertSettings extends AlertSettings {
  /** How long the quiet hours still last, or 0 outside them. */
  readonly quiet_seconds: number;
  /** Whether this server has a mail server. */
  readonly sends_email: boolean;
}
