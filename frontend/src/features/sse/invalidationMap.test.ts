import { describe, expect, it } from "vitest";
import {
  INVALIDATION_MAP,
  KNOWN_EVENT_TYPES,
  prefixesFor,
} from "./invalidationMap";

// EventSource matches event names EXACTLY, and SSEProvider registers exactly one
// addEventListener per KNOWN_EVENT_TYPES entry. So a backend `type` missing from
// that list is never delivered to the browser at all — no error, no warning, the
// UI just never refreshes. A map row without a listener is equally dead. These
// tests pin both halves of the contract.

describe("KNOWN_EVENT_TYPES", () => {
  // Regression: these were published by the backend but had no listener, so the
  // events were silently dropped. maintenance.* / wishlist.* had been dropped
  // since those features landed; loan.deleted and inventory.moved arrived with
  // the approval-pipeline entity events and the MOVE activity mapping.
  it.each([
    "inventory.moved",
    "loan.deleted",
    "maintenance.created",
    "maintenance.updated",
    "maintenance.completed",
    "wishlist.created",
    "wishlist.updated",
    "import.progress",
    "photo.thumbnail_ready",
    "photo.thumbnail_failed",
  ])("listens for %s", (eventType) => {
    expect(KNOWN_EVENT_TYPES).toContain(eventType);
  });

  it("has no duplicate entries (a duplicate registers two listeners)", () => {
    expect(new Set(KNOWN_EVENT_TYPES).size).toBe(KNOWN_EVENT_TYPES.length);
  });
});

describe("INVALIDATION_MAP", () => {
  it.each([
    ["maintenance", ["maintenance"]],
    ["wishlist", ["wishlist"]],
  ])("invalidates %s queries", (entityType, expectedPrefix) => {
    expect(prefixesFor(entityType)).toEqual([expectedPrefix]);
  });

  it.each([
    ["label", [["labels"]]],
    ["company", [["companies"]]],
    ["repairlog", [["repairs"]]],
    ["repair_photo", [["repairs"]]],
    ["repairattachment", [["repairs"]]],
    ["item_photo", [["items"]]],
    ["attachment", [["items"]]],
    ["pendingchange", [["pending-changes"], ["my-changes"]]],
    ["import_job", [["import-jobs"]]],
  ])("invalidates %s → %j", (entityType, expected) => {
    expect(prefixesFor(entityType)).toEqual(expected);
  });

  // A row whose entity never appears in KNOWN_EVENT_TYPES can never fire: the
  // dispatcher only runs from a registered listener.
  // Event names whose prefix differs from their entity_type.
  const eventPrefix: Record<string, string> = { import_job: "import" };
  it("every mapped entity has at least one event listener", () => {
    const orphans = Object.keys(INVALIDATION_MAP).filter(
      (entity) =>
        !KNOWN_EVENT_TYPES.some((type) =>
          type.startsWith(`${eventPrefix[entity] ?? entity}.`),
        ),
    );
    expect(orphans).toEqual([]);
  });

  it("lowercases the uppercase ITEM outlier", () => {
    expect(prefixesFor("ITEM")).toEqual([["items"], ["inventory"]]);
  });

  it("is a forward-compatible no-op for unknown entity types", () => {
    expect(prefixesFor("nonesuch")).toEqual([]);
  });
});
