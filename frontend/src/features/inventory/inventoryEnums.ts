import { msg } from "@lingui/core/macro";
import type { MessageDescriptor } from "@lingui/core";
import type { StatusPillVariant } from "@/components/retro/feedback/StatusPill";
import type { Condition, InventoryStatus } from "@/lib/types";

// Phase 7b Plan 01 Task 1 — Condition/InventoryStatus → StatusPill variant +
// Title-Case display-label maps, plus ordered arrays for form select options.
//
// Mapping is the UI-SPEC §"Status + condition → StatusPill variant mapping" (R6)
// VERBATIM: pastel fills carry ink text (the four shipped variants — no new
// tokens). Display copy is Title Case per the Copywriting display rows; the
// Title-Case word inside the pill is the non-color signal (AA / color-blind).
//
// The Record key types are the full enum unions, so omitting any member is a
// COMPILE error (no undefined lookups at runtime).

export const CONDITION_VARIANT: Record<Condition, StatusPillVariant> = {
  NEW: "ok",
  EXCELLENT: "ok",
  GOOD: "info",
  FAIR: "warn",
  POOR: "warn",
  DAMAGED: "danger",
  FOR_REPAIR: "danger",
};

export const STATUS_VARIANT: Record<InventoryStatus, StatusPillVariant> = {
  AVAILABLE: "ok",
  IN_USE: "info",
  RESERVED: "info",
  ON_LOAN: "info",
  IN_TRANSIT: "warn",
  DISPOSED: "danger",
  MISSING: "danger",
};

// Labels are lingui descriptors — render with t(LABEL[x]) (useLingui) or
// i18n._(LABEL[x]); they are translated at render, not at import.
export const CONDITION_LABEL: Record<Condition, MessageDescriptor> = {
  NEW: msg({ message: "New", context: "condition" }),
  EXCELLENT: msg`Excellent`,
  GOOD: msg`Good`,
  FAIR: msg`Fair`,
  POOR: msg`Poor`,
  DAMAGED: msg`Damaged`,
  FOR_REPAIR: msg`For repair`,
};

export const STATUS_LABEL: Record<InventoryStatus, MessageDescriptor> = {
  AVAILABLE: msg`Available`,
  IN_USE: msg`In use`,
  RESERVED: msg`Reserved`,
  ON_LOAN: msg`On loan`,
  IN_TRANSIT: msg`In transit`,
  DISPOSED: msg`Disposed`,
  MISSING: msg`Missing`,
};

// Ordered arrays for <select> options — order matches entity.go (07b-RESEARCH).
export const CONDITIONS: Condition[] = [
  "NEW",
  "EXCELLENT",
  "GOOD",
  "FAIR",
  "POOR",
  "DAMAGED",
  "FOR_REPAIR",
];

export const STATUSES: InventoryStatus[] = [
  "AVAILABLE",
  "IN_USE",
  "RESERVED",
  "ON_LOAN",
  "IN_TRANSIT",
  "DISPOSED",
  "MISSING",
];
