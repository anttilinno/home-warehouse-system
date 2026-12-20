import { useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { locationApi } from "@/lib/api/location";
import { containerApi } from "@/lib/api/container";
import { itemsApi } from "@/lib/api/items";
import { inventoryApi } from "@/lib/api/inventory";
import { borrowersApi } from "@/lib/api/borrowers";
import type { Inventory } from "@/lib/types";
import { i18n } from "@lingui/core";
import { CONDITION_LABEL } from "@/features/inventory/inventoryEnums";
import { useWorkspace } from "@/features/workspace/useWorkspace";
import type { RetroComboboxOption } from "@/components/retro";

// Phase 10 Plan 03 — debounced /search query hook backing SearchPicker.
// Domain-generic over items|locations|containers (+ inventory entries and
// borrowers for the loan form); calls itemsApi.search /
// locationApi.search / containerApi.search (each api unwraps its envelope to
// rows, Pitfall 2; limit clamped ≤100, Pitfall 3) and maps the rows to
// RetroComboboxOption[] { value:id, label:name (— sku for items) }.
//
// The query key is PREFIXED by domain (Lock #4): [domain, wsId, "search", q] —
// so a domain mutation/SSE invalidate of ["locations", wsId] / ["containers",
// wsId] also covers the search cache. The typed query is debounced ~250ms so
// keystrokes don't fan out a request each.
//
// An empty query is a no-fetch state (the hook still resolves to [] until the
// debounced query has length>0) — the picker shows whatever the last results
// were; the consumer drives a sensible initial fetch by seeding the query.

const DEBOUNCE_MS = 250;

export type SearchDomain =
  "items" | "locations" | "containers" | "inventory" | "borrowers";

interface NamedRow {
  id: string;
  name: string;
  sku?: string;
}

const SEARCH: Record<
  SearchDomain,
  (ws: string, q: string) => Promise<NamedRow[]>
> = {
  items: itemsApi.search,
  locations: locationApi.search,
  containers: containerApi.search,
  // Inventory entries (the loan picker) search GET /inventory?q — substring
  // match over item name/SKU/location, rows carry the joined names.
  inventory: (ws, q) =>
    inventoryApi
      .list(ws, { q, limit: 50 })
      .then((r) =>
        r.items.map((e) => ({ id: e.id, name: inventoryEntryLabel(e) })),
      ),
  borrowers: borrowersApi.search,
};

/** An inventory entry as a picker label: item, where it is, how many, what
 *  shape — so two entries of the same item stay distinguishable. */
export function inventoryEntryLabel(e: Inventory): string {
  const where = e.location_name ? ` — ${e.location_name}` : "";
  const condition = i18n._(CONDITION_LABEL[e.condition]);
  return `${e.item_name ?? e.item_id}${where} · qty ${e.quantity} · ${condition}`;
}

export interface UseTaxonomySearchResult {
  options: RetroComboboxOption[];
  isLoading: boolean;
}

export function useTaxonomySearch(
  domain: SearchDomain,
  query: string,
): UseTaxonomySearchResult {
  const { currentWorkspaceId: wsId } = useWorkspace();

  // Debounce the typed query so each keystroke doesn't fire a /search request.
  const [debounced, setDebounced] = useState(query);
  useEffect(() => {
    const id = setTimeout(() => setDebounced(query), DEBOUNCE_MS);
    return () => clearTimeout(id);
  }, [query]);

  const trimmed = debounced.trim();

  const result = useQuery({
    // PREFIXED by domain (Lock #4) so domain invalidation covers the search cache.
    queryKey: [domain, wsId, "search", trimmed],
    queryFn: () => SEARCH[domain](wsId as string, trimmed),
    enabled: !!wsId && trimmed.length > 0,
    retry: false,
  });

  const options = useMemo<RetroComboboxOption[]>(
    () =>
      (result.data ?? []).map((r) => ({
        value: r.id,
        label: r.sku ? `${r.name} — ${r.sku}` : r.name,
      })),
    [result.data],
  );

  return { options, isLoading: result.isLoading && trimmed.length > 0 };
}
