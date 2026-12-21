import { afterEach, describe, expect, it, vi } from "vitest";
import { after, dayKey, formatDateTime, formatDay, formatTick, formatTime, isPast, msUntil, resolveClock, setDatePrefs, systemClock } from "../app/utils/dates";

const at = "2026-12-21T15:07:00Z";
afterEach(() => {
  setDatePrefs({ clock: "system", locale: "en" });
  vi.useRealTimers();
});

describe("dates", () => {
  it("12- and 24-hour times", () => {
    expect(formatTime(at, { clock: "12h", timeZone: "UTC" })).toBe("3:07 PM");
    expect(formatTime(at, { clock: "24h", timeZone: "UTC" })).toBe("15:07");
  });
  it("the setting decides when no clock is passed; system follows the locale", () => {
    setDatePrefs({ clock: "12h" });
    expect(formatTime(at, { timeZone: "UTC" })).toBe("3:07 PM");
    setDatePrefs({ clock: "24h" });
    expect(formatDateTime(at, { timeZone: "UTC" })).toBe("Dec 21, 2026, 15:07");
    setDatePrefs({ clock: "system" });
    expect(resolveClock()).toBe(systemClock());
  });
  it("time zones: the same moment, another day", () => {
    expect(formatDay("2026-12-21T23:30:00Z", { timeZone: "UTC" })).toBe("Dec 21, 2026");
    expect(formatDay("2026-12-21T23:30:00Z", { timeZone: "Asia/Tokyo" })).toBe("Dec 22, 2026");
    expect(dayKey("2026-12-21T23:30:00Z", { timeZone: "America/New_York" })).toBe("2026-12-21");
    expect(formatTime("2026-12-21T23:30:00+03:00", { clock: "24h", timeZone: "UTC" })).toBe("20:30");
  });
  it("locales: unknown codes fall back to English", () => {
    expect(formatDay(at, { locale: "xx", timeZone: "UTC" })).toBe("Dec 21, 2026");
  });
  it("missing or invalid dates format as nothing", () => {
    for (const d of [null, undefined, "", "not a date", Number.NaN]) {
      expect(formatTime(d as never), String(d)).toBe("");
      expect(formatDateTime(d as never), String(d)).toBe("");
    }
  });
  it("arithmetic", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(at));
    expect(after(60_000).toISOString()).toBe("2026-12-21T15:08:00.000Z");
    expect(msUntil("2026-12-21T15:08:00Z")).toBe(60_000);
    expect(isPast("2026-12-21T15:06:00Z")).toBe(true);
  });

  it("formats an axis tick as precisely as its span needs", () => {
    const o = { clock: "24h" as const, timeZone: "UTC" };
    expect(formatTick(at, 3 * 60_000, o)).toBe("15:07:00");
    expect(formatTick(at, 3 * 3_600_000, o)).toBe("15:07");
    expect(formatTick(at, 9 * 86_400_000, o)).toMatch(/^[A-Z][a-z]{2} \d{1,2}$/);
    expect(formatTick(at, 60_000, { ...o, clock: "12h" })).toBe("3:07:00 PM");
  });
});
