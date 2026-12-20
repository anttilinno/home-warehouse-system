import { i18n } from "@lingui/core";
import { describe, expect, it } from "vitest";
import { daysFromToday, dueInLabel, inDaysLabel } from "./days";

const t = i18n._.bind(i18n);
const NOW = new Date("2026-12-20T21:30:00Z");

describe("daysFromToday", () => {
  it("counts calendar days, so a later-today time is 0", () => {
    expect(daysFromToday("2026-12-20", NOW)).toBe(0);
    expect(daysFromToday("2026-12-20T23:59:00Z", NOW)).toBe(0);
    expect(daysFromToday("2026-12-21T00:00:00Z", NOW)).toBe(1);
    expect(daysFromToday("2026-12-17", NOW)).toBe(-3);
  });
  it("returns null for an unparseable date", () => {
    expect(daysFromToday("nope", NOW)).toBeNull();
  });
});

describe("day labels", () => {
  it("reads today instead of 0d", () => {
    expect(inDaysLabel(t, 0)).toBe("today");
    expect(inDaysLabel(t, 3)).toBe("in 3d");
    expect(dueInLabel(t, 0)).toBe("due today");
    expect(dueInLabel(t, 2)).toBe("due in 2d");
  });
});
