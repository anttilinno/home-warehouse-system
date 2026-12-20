import { useCallback, useMemo, useState } from "react";
import { useNavigate, useSearchParams } from "react-router";
import { Trans, useLingui } from "@lingui/react/macro";
import {
  Window,
  BevelButton,
  PixelIcon,
  ViewBar,
  type FilterDef,
  useListViews,
  retroToast,
} from "@/components/retro";
import { useShortcuts } from "@/components/shortcuts";
import { WorkspaceTitle } from "@/components/layout/WorkspaceTitle";
import { useWorkspace } from "@/features/workspace/useWorkspace";
import type { Condition, Inventory, InventoryStatus } from "@/lib/types";
import {
  CONDITIONS,
  CONDITION_LABEL,
  STATUSES,
  STATUS_LABEL,
} from "./inventoryEnums";
import { inventoryToCsvBlob, triggerCsvDownload } from "./inventoryCsv";
import { useInventoryQuery, INVENTORY_LIMIT } from "./hooks/useInventoryQuery";
import { useInventoryMutations } from "./hooks/useInventoryMutations";
import { usePickerOptions } from "./hooks/usePickerOptions";
import { useInventoryVisible } from "./hooks/useInventoryFilters";
import { InventoryResults } from "./components/InventoryResults";
import { InventoryScopeTabs } from "@/features/items/components/InventoryScopeTabs";
import { InventoryDrawers } from "./components/InventoryDrawers";
import { MoveDialog } from "./components/MoveDialog";

// Phase 7b Plan 02 — the /inventory list surface (INV-01 + INV-05 + INV-07).
// Mirrors ItemsListPage density + the URL-driven pager. Rows carry their item /
// location / container names (joined server-side) and the search box queries
// the server (?q), so both span the whole list. Status + condition facets are
// still CLIENT-side on the loaded page (useInventoryFilters). The
// loading/error/empty/table switch + per-row inline-edit cells live in
// InventoryResults; this page owns the filter wiring and drawers.

export function InventoryListPage() {
  const { t } = useLingui();
  const navigate = useNavigate();
  const [, setSearchParams] = useSearchParams();
  const { currentWorkspaceId: wsId } = useWorkspace();

  const { updateQuantity, updateStatus, updateCondition, archive, restore } =
    useInventoryMutations();
  // RQ v5 returns a NEW mutation wrapper each render; the `.mutate` identity is
  // stable. Destructure the stable mutates so the shortcut memos never churn.
  const setQuantity = updateQuantity.mutate;
  const setStatus = updateStatus.mutate;
  const setCondition = updateCondition.mutate;
  const archiveEntry = archive.mutate;
  const restoreEntry = restore.mutate;

  // ── URL-backed filters + saved views (design 1c). Status/condition are enum
  // defs (client-side); search + committed terms go to the server as ?q.
  const filterDefs = useMemo<FilterDef[]>(
    () => [
      {
        key: "status",
        label: t`Status`,
        kind: "enum",
        multi: true,
        options: STATUSES.map((s) => ({ value: s, label: t(STATUS_LABEL[s]) })),
      },
      {
        key: "condition",
        label: t`Condition`,
        kind: "enum",
        multi: true,
        options: CONDITIONS.map((c) => ({
          value: c,
          label: t(CONDITION_LABEL[c]),
        })),
      },
    ],
    [t],
  );
  const { filters, fragments, viewBar } = useListViews(filterDefs, {
    storageKey: "inventory-list-views/v2",
    allViewName: t`All inventory`,
  });
  // Free-text search (live q + committed terms, AND) runs server-side.
  const { data, isLoading, isError, state } = useInventoryQuery(
    fragments.join(" "),
  );
  const entries = useMemo(() => data?.items ?? [], [data]);
  const totalPages = data?.total_pages ?? 1;
  const currentPage = data?.page ?? state.page;

  const statusFilter = (filters.values.status ?? []) as InventoryStatus[];
  const conditionFilter = (filters.values.condition ?? []) as Condition[];
  const { visible, onSort, sortGlyph, hasFilters } = useInventoryVisible(
    entries,
    { statusFilter, conditionFilter, fragments },
  );

  // ── Movements drawer + the MOVE target (Plan 04 wires MoveDialog here).
  const [movementsId, setMovementsId] = useState<string | null>(null);
  // Repairs drawer (Plan 10b-02).
  const [repairsId, setRepairsId] = useState<string | null>(null);
  // Maintenance drawer (Plan 10b-04).
  const [maintenanceId, setMaintenanceId] = useState<string | null>(null);
  const [moveTarget, setMoveTarget] = useState<Inventory | null>(null);
  const onMove = useCallback((entry: Inventory) => {
    setMoveTarget(entry);
  }, []);
  // Location/container options for the MoveDialog selects (shared with the form
  // pickers — same workspace-scoped reads, cached under their own prefixes).
  const { locations: locationOptions, containers: containerOptions } =
    usePickerOptions();

  // ── Route shortcuts (N → new, / → focus search).
  const goNew = useCallback(() => navigate("/inventory/new"), [navigate]);
  const focusSearch = useCallback(() => {
    document.querySelector<HTMLInputElement>("[data-search-input]")?.focus();
  }, []);
  const labelNew = t`New entry`;
  const labelSearch = t`Focus search`;
  const routeShortcuts = useMemo(
    () => [
      { key: "N", label: labelNew, action: goNew },
      { key: "/", label: labelSearch, action: focusSearch },
    ],
    [goNew, focusSearch, labelNew, labelSearch],
  );
  useShortcuts("inventory", routeShortcuts);

  // ── Client CSV export (parity §4 — built in-memory from the current filtered
  // rows; no /export/inventory endpoint exists, so this is client-side like
  // loans). Deps = the visible-rows variable only (tRef is a stable ref).
  const nothingToExport = t`Nothing to export.`;
  const exportCsv = useCallback(() => {
    if (visible.length === 0) {
      retroToast.error(nothingToExport);
      return;
    }
    triggerCsvDownload(inventoryToCsvBlob(visible), "inventory.csv");
  }, [visible, nothingToExport]);

  return (
    <div className="mx-auto min-w-0 max-w-[1280px]">
      <Window
        title={<WorkspaceTitle>{t`STOCK`}</WorkspaceTitle>}
        titlebarVariant="mint"
      >
        <InventoryScopeTabs />
        <ViewBar
          {...viewBar}
          itemCount={visible.length}
          countNoun={<Trans>entries</Trans>}
          searchPlaceholder={t`Search item name… ↵ to pin`}
          primaryAction={
            <span className="flex items-center gap-sp-2">
              <BevelButton
                onClick={exportCsv}
                disabled={visible.length === 0}
                aria-disabled={visible.length === 0 || undefined}
              >
                <PixelIcon name="download" size={16} />{" "}
                <Trans>EXPORT CSV</Trans>
              </BevelButton>
              <BevelButton variant="mint" onClick={goNew}>
                <PixelIcon name="plus" size={16} /> <Trans>ADD ENTRY</Trans>
              </BevelButton>
            </span>
          }
        />

        <InventoryResults
          isLoading={isLoading}
          isError={isError}
          visible={visible}
          hasFilters={hasFilters}
          onAdd={goNew}
          onClearAll={filters.clearAll}
          onSort={onSort}
          sortGlyph={sortGlyph}
          currentPage={currentPage}
          totalPages={totalPages}
          perPage={INVENTORY_LIMIT}
          onPageChange={(p) =>
            setSearchParams((prev) => {
              const next = new URLSearchParams(prev);
              next.set("page", String(p));
              return next;
            })
          }
          rowActions={{
            onNavigateItem: (itemId) => navigate(`/items/${itemId}`),
            onNavigateEdit: (id) => navigate(`/inventory/${id}/edit`),
            onMove,
            onArchive: archiveEntry,
            onRestore: restoreEntry,
            onSetQuantity: (id, quantity) =>
              setQuantity({ wsId: wsId as string, id, quantity }),
            onSetStatus: (id, status) => setStatus({ id, status }),
            onSetCondition: (e, condition) =>
              setCondition({
                id: e.id,
                condition,
                location_id: e.location_id,
                quantity: e.quantity,
              }),
            onMovements: setMovementsId,
            onRepairs: setRepairsId,
            onMaintenance: setMaintenanceId,
          }}
        />
      </Window>

      <InventoryDrawers
        entries={entries}
        movementsId={movementsId}
        repairsId={repairsId}
        maintenanceId={maintenanceId}
        onCloseMovements={() => setMovementsId(null)}
        onCloseRepairs={() => setRepairsId(null)}
        onCloseMaintenance={() => setMaintenanceId(null)}
      />

      {/* MoveDialog seeds its target state from the entry on mount, so mount it
          per-target (keyed) only while a move is active. */}
      {moveTarget && (
        <MoveDialog
          key={moveTarget.id}
          open
          entry={moveTarget}
          locationOptions={locationOptions}
          containerOptions={containerOptions}
          onClose={() => setMoveTarget(null)}
        />
      )}
    </div>
  );
}
