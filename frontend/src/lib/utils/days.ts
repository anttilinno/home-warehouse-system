import type { MessageDescriptor } from "@lingui/core";
import { msg } from "@lingui/core/macro";

// Calendar-day deltas + their short chip labels, shared by the expiry and
// loan-due chips so a same-day date reads "today", never "in 0d".

const DAY_MS = 86_400_000;

/** Whole calendar days from today to `iso` (both at UTC midnight, so a
 *  same-day date is 0 whatever the clock). null for an unparseable date. */
export function daysFromToday(iso: string, now = new Date()): number | null {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return null;
  const target = Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate());
  const today = Date.UTC(
    now.getUTCFullYear(),
    now.getUTCMonth(),
    now.getUTCDate(),
  );
  return Math.round((target - today) / DAY_MS);
}

type Translate = (d: MessageDescriptor) => string;

/** "today" / "in 3d" — the expiry chip. */
export function inDaysLabel(t: Translate, delta: number): string {
  return delta === 0 ? t(msg`today`) : t(msg`in ${delta}d`);
}

/** "due today" / "due in 3d" — the loan due chip. */
export function dueInLabel(t: Translate, inDays: number): string {
  return inDays === 0 ? t(msg`due today`) : t(msg`due in ${inDays}d`);
}
