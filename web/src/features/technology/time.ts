/** The server runs 5 ticks a second, and an economy tick is a minute. */
export const TICKS_PER_MINUTE = 300;

const TICKS_PER_SECOND = TICKS_PER_MINUTE / 60;

/** Writes how long some ticks take, with seconds only below an hour: "3 min 20 s". */
export function formatTicks(ticks: number): string {
  const seconds = Math.max(0, Math.ceil(ticks / TICKS_PER_SECOND));
  if (seconds >= 3600) {
    return formatMinutes(Math.ceil(seconds / 60));
  }
  const rest = seconds % 60;
  return seconds < 60 ? `${rest} s` : `${Math.floor(seconds / 60)} min${rest ? ` ${rest} s` : ""}`;
}

/** Writes a length of time in minutes: "2 h 5 min". */
export function formatMinutes(minutes: number): string {
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  if (hours === 0) {
    return `${rest} min`;
  }
  return rest === 0 ? `${hours} h` : `${hours} h ${rest} min`;
}
