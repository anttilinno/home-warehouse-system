import { msg } from "@lingui/core/macro";
import type { MessageDescriptor } from "@lingui/core";

// Display labels + routes for the entity/action enums the backend returns raw:
// activity_log uses UPPERCASE (ITEM, CREATE), pending_changes lowercase (item,
// create) — keys are uppercase, lookups normalize. Descriptors resolve with
// t(descriptor) at render; an unknown value falls back to itself.

const ENTITY_LABELS: Record<string, MessageDescriptor> = {
  ITEM: msg`Item`,
  INVENTORY: msg`Inventory`,
  LOCATION: msg`Location`,
  CONTAINER: msg`Container`,
  CATEGORY: msg`Category`,
  LABEL: msg`Label`,
  LOAN: msg`Loan`,
  BORROWER: msg`Borrower`,
  MAINTENANCE: msg`Maintenance`,
  WISHLIST: msg`Wishlist`,
};

const ACTION_LABELS: Record<string, MessageDescriptor> = {
  CREATE: msg`Created`,
  UPDATE: msg`Updated`,
  DELETE: msg`Deleted`,
  MOVE: msg`Moved`,
  LOAN: msg`Loaned`,
  RETURN: msg`Returned`,
  ARCHIVE: msg`Archived`,
  RESTORE: msg`Restored`,
};

type Translate = (d: MessageDescriptor) => string;

export function entityLabel(t: Translate, type: string): string {
  const d = ENTITY_LABELS[type.toUpperCase()];
  return d ? t(d) : type;
}

export function actionLabel(t: Translate, action: string): string {
  const d = ACTION_LABELS[action.toUpperCase()];
  return d ? t(d) : action;
}

// The page an entity lives on, or undefined when there is none to open.
export function entityHref(
  type: string,
  id?: string | null,
): string | undefined {
  switch (type.toUpperCase()) {
    case "ITEM":
      return id ? `/items/${id}` : undefined;
    case "BORROWER":
      return id ? `/borrowers/${id}` : undefined;
    case "INVENTORY":
      return "/inventory";
    case "LOAN":
      return "/loans";
    case "LOCATION":
      return "/taxonomy?tab=locations";
    case "CONTAINER":
      return "/taxonomy?tab=containers";
    case "CATEGORY":
      return "/taxonomy?tab=categories";
    case "LABEL":
      return "/taxonomy?tab=labels";
    case "WISHLIST":
      return "/wishlist";
    default:
      return undefined;
  }
}
