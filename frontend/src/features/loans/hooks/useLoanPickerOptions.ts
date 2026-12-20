import { useQuery } from "@tanstack/react-query";
import { inventoryApi } from "@/lib/api/inventory";
import { itemsApi } from "@/lib/api/items";
import { borrowersApi } from "@/lib/api/borrowers";
import { useWorkspace } from "@/features/workspace/useWorkspace";
import { inventoryEntryLabel } from "@/features/taxonomy/hooks/useTaxonomySearch";

// Baseline options for the /loans/new pickers (LOAN-02). The pickers are
// type-ahead SearchPickers (domains "inventory" + "borrowers"): these rows are
// what shows before the user types and what resolves the selected label;
// typing searches the whole workspace, so nothing past the first page is out of
// reach. Lists are clamped to the backend's limit cap of 100 (422 above).
//
// The inventory picker VALUE is the inventory ENTRY id (override 1 / Pitfall 1 —
// a loan posts inventory_id, never item_id). With ?itemId= the baseline is that
// item's own entries (by-item, uncapped) and the form offers only those.

export interface LoanPickerOption {
  id: string; // inventory entry id (the wire value) / borrower id
  label: string;
}

const LIMIT = 100;

export interface LoanPickerOptions {
  inventoryOptions: LoanPickerOption[];
  borrowerOptions: LoanPickerOption[];
  isLoading: boolean;
}

export function useLoanPickerOptions(itemIdFilter?: string): LoanPickerOptions {
  const { currentWorkspaceId: wsId } = useWorkspace();
  const ws = wsId as string;
  const enabled = Boolean(wsId);
  const fromItem = Boolean(itemIdFilter);

  // Newest entries (server-joined names) — the baseline without ?itemId.
  const inventoryQuery = useQuery({
    queryKey: ["inventory", ws, { limit: LIMIT }],
    queryFn: () => inventoryApi.list(ws, { limit: LIMIT }).then((r) => r.items),
    enabled: enabled && !fromItem,
  });
  // ?itemId: that item's entries (same key as the item page's inventory panel)
  // plus the item itself for the label — by-item rows carry no joined names.
  const byItemQuery = useQuery({
    queryKey: ["inventory", ws, "by-item", itemIdFilter],
    queryFn: () => inventoryApi.byItem(ws, itemIdFilter as string),
    enabled: enabled && fromItem,
  });
  const itemQuery = useQuery({
    queryKey: ["items", ws, "detail", itemIdFilter],
    queryFn: () => itemsApi.get(ws, itemIdFilter as string),
    enabled: enabled && fromItem,
  });

  const borrowersQuery = useQuery({
    queryKey: ["borrowers", ws, { limit: LIMIT }],
    queryFn: () => borrowersApi.list(ws, 1, LIMIT).then((r) => r.items),
    enabled,
  });

  const entries = fromItem
    ? (byItemQuery.data ?? [])
        .filter((e) => !e.is_archived)
        .map((e) => ({ ...e, item_name: itemQuery.data?.name }))
    : (inventoryQuery.data ?? []);

  return {
    inventoryOptions: entries.map((e) => ({
      id: e.id,
      label: inventoryEntryLabel(e),
    })),
    borrowerOptions: (borrowersQuery.data ?? []).map((b) => ({
      id: b.id,
      label: b.name,
    })),
    isLoading: fromItem
      ? byItemQuery.isLoading || itemQuery.isLoading || borrowersQuery.isLoading
      : inventoryQuery.isLoading || borrowersQuery.isLoading,
  };
}
