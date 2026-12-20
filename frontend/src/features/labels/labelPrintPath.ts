// Where the "Print label(s)" entry points send the user. Kept apart from the
// print page so importing it never pulls the QR encoder into the caller's chunk.

export type LabelEntityType = "location" | "container" | "item";

export function labelPrintPath(type: LabelEntityType, ids: string[]): string {
  return `/labels/print?type=${type}&ids=${ids.map(encodeURIComponent).join(",")}`;
}
