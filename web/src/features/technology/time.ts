/** The server runs 5 ticks a second, and an economy tick is a minute. */
import { t } from "../../i18n";
export const TICKS_PER_MINUTE = 300;

/** A year of the game, without marks between its digits: "1501" or "44 BC". */
export const yearText = (year: number): string =>
  year < 0 ? t("technology.yearBC", { year: String(-year) }) : String(year);

const TICKS_PER_SECOND = TICKS_PER_MINUTE / 60;

/** Writes how long some ticks take, with seconds only below an hour: "3 min 20 s". */
export function formatTicks(ticks: number): string {
  const seconds = Math.max(0, Math.ceil(ticks / TICKS_PER_SECOND));
  if (seconds >= 3600) {
    return formatMinutes(Math.ceil(seconds / 60));
  }
  const rest = seconds % 60;
  const minutes = Math.floor(seconds / 60);
  if (minutes === 0) {
    return t("technology.seconds", { seconds });
  }
  return rest === 0
    ? t("technology.minutes", { minutes })
    : t("technology.minutesAndSeconds", { minutes, seconds: rest });
}

/** Writes a length of time in minutes: "2 h 5 min". */
export function formatMinutes(minutes: number): string {
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  if (hours === 0) {
    return t("technology.minutes", { minutes: rest });
  }
  return rest === 0
    ? t("technology.hours", { hours })
    : t("technology.hoursAndMinutes", { hours, minutes: rest });
}
