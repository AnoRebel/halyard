// Every date or time the apps show goes through here (date-fns): in the
// device's time zone unless one is given, with the 12- or 24-hour clock from
// Settings → Appearance ("system" follows the system's locale). A missing or
// invalid date (it may come from the other device) formats as "".
import { addMilliseconds, differenceInMilliseconds, format, formatDuration, intervalToDuration, isPast, isValid } from "date-fns";
import { tz } from "@date-fns/tz";
import { enUS, type Locale } from "date-fns/locale";
import * as v from "valibot";
import { useCheckedStorage } from "./stored";

export type Clock = "12h" | "24h";
export const CLOCKS = ["system", "12h", "24h"] as const;
export type ClockSetting = (typeof CLOCKS)[number];
type When = Date | string | number;
interface Opts {
  clock?: Clock;
  locale?: string; // the app's locale code
  timeZone?: string; // IANA name; the device's when unset
}

const LOCALES: Record<string, Locale> = { en: enUS }; // the app's locales (nuxt-i18n-micro)
/** Settings → Appearance → Time format, kept on this device; times shown in computed values follow it. */
export const clockSetting = useCheckedStorage("halyard.clock", v.picklist(CLOCKS), "system");
const prefs = { locale: "en" };

export function setDatePrefs(p: { clock?: ClockSetting; locale?: string }) {
  if (p.clock) clockSetting.value = p.clock;
  if (p.locale) prefs.locale = p.locale;
}

/** The clock the system uses (its locale's hour cycle). */
export function systemClock(): Clock {
  const hc = new Intl.DateTimeFormat(undefined, { hour: "numeric" }).resolvedOptions().hourCycle;
  return hc === "h11" || hc === "h12" ? "12h" : "24h";
}
export const resolveClock = (c: ClockSetting = clockSetting.value): Clock => (c === "system" ? systemClock() : c);

const ctx = (o: Opts) => ({ locale: LOCALES[o.locale ?? prefs.locale] ?? enUS, ...(o.timeZone ? { in: tz(o.timeZone) } : {}) });
const time = (o: Opts) => ((o.clock ?? resolveClock()) === "12h" ? "h:mm a" : "HH:mm");
const fmt = (d: When | null | undefined, pattern: string, o: Opts) => (d != null && d !== "" && isValid(new Date(d)) ? format(d, pattern, ctx(o)) : "");

export const formatTime = (d: When | null | undefined, o: Opts = {}) => fmt(d, time(o), o);
export const formatDateTime = (d: When | null | undefined, o: Opts = {}) => fmt(d, `PP, ${time(o)}`, o);
export const formatDay = (d: When | null | undefined, o: Opts = {}) => fmt(d, "PP", o);
/** A time axis tick, as precise as the axis needs: seconds across a few minutes, the time across a day, the date beyond. */
export function formatTick(d: When, spanMs: number, o: Opts = {}): string {
  const t = time(o);
  if (spanMs < 10 * 60_000) return fmt(d, t.replace("mm", "mm:ss"), o);
  return fmt(d, spanMs < 86_400_000 ? t : "MMM d", o);
}
/** The calendar day (yyyy-MM-dd) a moment falls on, for grouping by day. */
export const dayKey = (d: When, o: Opts = {}) => fmt(d, "yyyy-MM-dd", o);
/** A dayKey as a short label ("Dec 21"), read as that local day (not UTC midnight, which can be the day before). */
export const formatDayKey = (key: string, o: Opts = {}) => fmt(localDay(key), "MMM d", o);
/** A dayKey (a changelog's release date) in full ("Dec 21, 2026"), read as that local day. */
export const formatDayKeyLong = (key: string, o: Opts = {}) => fmt(localDay(key), "PP", o);
function localDay(key: string): Date | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(key);
  return m ? new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]), 12) : null;
}

/** The date and time to the second, to tell two moments of one transfer apart. */
export const formatMoment = (d: When | null | undefined, o: Opts = {}) => fmt(d, `PP, ${time(o).replace("mm", "mm:ss")}`, o);
/** How long it was from start to end, in its two largest units ("1 minute 5 seconds"); "" for less than a second. */
export function formatTaken(start: When, end: When, o: Opts = {}): string {
  const s = Math.max(0, Math.round(differenceInMilliseconds(end, start) / 1000)) * 1000;
  const d = intervalToDuration({ start: 0, end: s });
  const units = (["years", "months", "days", "hours", "minutes", "seconds"] as const).filter((u) => d[u]);
  return formatDuration(d, { format: units.slice(0, 2), locale: ctx(o).locale });
}

/** The moment ms from now (or from `from`). */
export const after = (ms: number, from: When = new Date()) => addMilliseconds(from, ms);
/** Milliseconds until d; negative once it has passed. */
export const msUntil = (d: When) => differenceInMilliseconds(d, new Date());
export { isPast };
