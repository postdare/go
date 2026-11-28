import { afterAll, beforeAll, describe, expect, it } from "vitest";

import { formatDate, formatTimeAgo, shortCommit } from "./utils";

/** The timezone every assertion in this file is made in.
 *
 *  `formatDate` renders a moment in the *local* timezone, so the same input
 *  reads as two different strings on a developer's laptop and on a CI
 *  machine. Node re-reads `process.env.TZ` every time it builds a Date, so
 *  setting it here is enough -- and it is set before the first assertion
 *  runs, which is what makes the output deterministic. */
const ORIGINAL_TZ = process.env.TZ;

beforeAll(() => {
  process.env.TZ = "UTC";
});

afterAll(() => {
  if (ORIGINAL_TZ === undefined) delete process.env.TZ;
  else process.env.TZ = ORIGINAL_TZ;
});

/** The two-digit day a moment falls on, read in UTC.
 *
 *  The assertions below cannot spell out the whole formatted string: the
 *  format's *words* ("Sep", "AM") come from the process locale, and the
 *  locale is fixed when the process starts, not when the code runs. A test
 *  that hard-codes "Sep 12, 03:04 AM" passes on an English machine and
 *  fails on a German one -- the classic flaky time test.
 *
 *  So the assertions check the parts that are the same everywhere: the
 *  numbers. The day, the hour and the minute are the same digits under any
 *  locale, because a locale changes how a month is *named*, not which day of
 *  the month it was. The hour needs care: `hour: "2-digit"` is 12-hour in
 *  some locales and 24-hour in others, so the helper returns both readings
 *  and the assertion accepts either. */
function readingsOf(iso: string) {
  const at = new Date(iso);
  const hours24 = at.getUTCHours();
  const hours12 = hours24 % 12 === 0 ? 12 : hours24 % 12;
  const minutes = at.getUTCMinutes();
  const day = String(at.getUTCDate()).padStart(2, "0");
  const hour24 = String(hours24).padStart(2, "0");
  const hour12 = String(hours12).padStart(2, "0");
  const minute = String(minutes).padStart(2, "0");
  return { day, hour24, hour12, minute };
}

describe("formatDate", () => {
  it("renders a moment with its day, hour and minute", () => {
    const formatted = formatDate("2024-09-12T03:04:00Z");
    const { day, hour24, hour12, minute } = readingsOf("2024-09-12T03:04:00Z");

    expect(formatted).toContain(day);
    expect(formatted).toContain(minute);
    expect(formatted.includes(hour24) || formatted.includes(hour12)).toBe(true);
  });

  it("is pinned to UTC, so the same instant reads the same everywhere", () => {
    // The pin itself is asserted, not assumed. If this fails, the machine
    // is not on UTC and every other assertion in this file is meaningless.
    expect(Intl.DateTimeFormat().resolvedOptions().timeZone).toBe("UTC");
  });

  it("reads the moment in UTC, not in the machine's timezone", () => {
    // A late hour, so the day it falls on depends on the timezone: at
    // 23:30 UTC it is still the 12th, but in a timezone ahead of UTC
    // (Asia/Shanghai is +8) it is already the 13th. Reading the 12th is
    // therefore evidence that the moment was read in UTC.
    const formatted = formatDate("2024-09-12T23:30:00Z");

    expect(formatted).toContain("12");
    expect(formatted).not.toContain("13");
  });

  it("keeps the minutes of an instant that is not on the hour", () => {
    // A format that drops the minutes would still pass the assertions
    // above on some days. This one pins them.
    const formatted = formatDate("2024-09-12T03:47:00Z");

    expect(formatted).toContain("47");
  });

  it("answers an empty value with a dash rather than a date", () => {
    expect(formatDate("")).toBe("—");
    expect(formatDate(null)).toBe("—");
    expect(formatDate(undefined)).toBe("—");
  });

  it("shows a value it cannot parse as it was given", () => {
    // Returning the input keeps a bad timestamp visible instead of
    // pretending it was a moment in time.
    expect(formatDate("not a date")).toBe("not a date");
    expect(formatDate("2024-13-45")).toBe("2024-13-45");
  });

  it("does not throw on an empty value", () => {
    expect(() => formatDate(null)).not.toThrow();
  });
});

describe("shortCommit", () => {
  it("keeps the first eight characters of a commit hash", () => {
    expect(shortCommit("abcdef1234567890")).toBe("abcdef12");
  });

  it("leaves a hash that is already short alone", () => {
    expect(shortCommit("abc123")).toBe("abc123");
  });

  it("keeps exactly eight characters of a long hash", () => {
    const hash = "0123456789abcdef0123456789abcdef01234567";
    const shortened = shortCommit(hash);

    expect(shortened).toHaveLength(8);
    expect(shortened).toBe(hash.slice(0, 8));
  });

  it("answers an empty value with a dash", () => {
    expect(shortCommit("")).toBe("—");
    expect(shortCommit(undefined)).toBe("—");
  });

  it("does not trim or otherwise change the hash it keeps", () => {
    // It cuts the string, it does not tidy it: the first eight characters
    // are kept as they are, spaces included.
    expect(shortCommit("  abcdef1234567890")).toBe("  abcdef");
    expect(shortCommit("abcdef1234567890")).toBe("abcdef12");
  });
});

describe("formatTimeAgo", () => {
  it("says just now for a moment within the last minute", () => {
    const recent = new Date(Date.now() - 5_000).toISOString();
    expect(formatTimeAgo(recent)).toBe("just now");
  });

  it("answers an empty value with a dash", () => {
    expect(formatTimeAgo("")).toBe("—");
    expect(formatTimeAgo(null)).toBe("—");
  });

  it("shows a value it cannot parse as it was given", () => {
    expect(formatTimeAgo("not a date")).toBe("not a date");
  });

  it("falls back to an absolute date once the moment is old enough", () => {
    // Older than a year: the distance stops being the useful part.
    const old = new Date(Date.now() - 400 * 24 * 60 * 60 * 1000).toISOString();
    const formatted = formatTimeAgo(old);

    expect(formatted).not.toBe("just now");
    expect(formatted).toContain(String(new Date(old).getUTCDate()));
  });
});
