const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

/** A time short enough for a list row: "now", "5m", "3h", "2d", and after a week the date. */
export function shortRelativeTime(value: string, now: number, locale?: string): string {
  const time = new Date(value);
  const age = now - time.getTime();
  if (!Number.isFinite(age)) return "";
  // A clock that runs behind the server's puts a new post slightly in the future.
  if (age < MINUTE) return "now";
  if (age < HOUR) return `${Math.floor(age / MINUTE)}m`;
  if (age < DAY) return `${Math.floor(age / HOUR)}h`;
  if (age < 7 * DAY) return `${Math.floor(age / DAY)}d`;
  const sameYear = time.getFullYear() === new Date(now).getFullYear();
  return time.toLocaleDateString(locale, { month: "short", day: "numeric", ...(sameYear ? {} : { year: "numeric" }) });
}
