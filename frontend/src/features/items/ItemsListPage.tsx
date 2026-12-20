import { useCallback, useMemo, useState } from "react";
import { useNavigate, useSearchParams } from "react-router";
import { Trans, useLingui } from "@lingui/react/macro";
import {
  Window,
  BevelButton,
  PixelIcon,
  useTableSelection,
  ViewBar,
  type FilterDef,
  type FilterOption,
  useListViews,
  retroToast,
} from "@/components/retro";
import { useShortcuts } from "@/components/shortcuts";
import { useWorkspace } from "@/features/workspace/useWorkspace";
import { useCategoriesQuery } from "@/features/taxonomy/hooks/useCategoriesQuery";
import type { TreeNode } from "@/features/taxonomy/lib/buildTree";
import type { Category } from "@/lib/api/category";
import { photosApi } from "@/lib/api/photos";
import type { Item } from "@/lib/types";
import { useItemsQuery } from "./hooks/useItemsQuery";
import { useItemMutations } from "./hooks/useItemMutations";
import { useFavoriteItems } from "./hooks/useFavoriteItems";
import { ItemsResults } from "./components/ItemsResults";
import { InventoryScopeTabs } from "./components/InventoryScopeTabs";
import { ItemsBulkBar } from "./components/ItemsBulkBar";
import { DeleteItemDialog } from "./components/DeleteItemDialog";
import { BulkDeleteItemsDialog } from "./components/BulkDeleteItemsDialog";
import { MoveCategoryDialog } from "./components/MoveCategoryDialog";

const SAVED_VIEWS_KEY = "items-list-views/v2";
const LEGACY_FILTERS_KEY = "items-list-filters/v1";

// Depth-first flatten of the category forest into indented filter options
// (root categories first, each child under its parent, indented by depth).
function flattenCategoryTree(nodes: TreeNode<Category>[]): FilterOption[] {
  const out: FilterOption[] = [];
  const walk = (list: TreeNode<Category>[]) => {
    for (const n of list) {
      out.push({ value: n.node.id, label: n.node.name, depth: n.depth });
      if (n.children.length > 0) walk(n.children);
    }
  };
  walk(nodes);
  return out;
}

export function ItemsListPage() {
  const { t } = useLingui();
  const navigate = useNavigate();
  const { currentWorkspaceId: wsId, workspaces } = useWorkspace();
  const [, setSearchParams] = useSearchParams();

  const { data, isLoading, isError, state } = useItemsQuery();
  const { archive, restore, del, setCategory } = useItemMutations();
  // RQ v5 returns a NEW mutation object each render, but the `.mutate` function
  // identity is stable. Depend on the stable mutate fns (NOT the wrapper
  // objects) so the shortcut-binding memos below don't churn the registry into
  // an infinite re-register loop (#Pitfall 3).
  const archiveItem = archive.mutate;
  const restoreItem = restore.mutate;
  const deleteItem = del.mutate;
  const setItemsCategory = setCategory.mutate;
  const favorites = useFavoriteItems();

  const items = useMemo(() => data?.items ?? [], [data]);
  const totalPages = data?.total_pages ?? 1;
  const currentPage = data?.page ?? state.page;

  const workspaceName =
    workspaces?.find((w) => w.id === wsId)?.name ?? t`Workspace`;

  // ── Filter definitions (the generic filter system). Category is a single-select
  // enum built from the workspace category tree (indented); insured + needs-review
  // are booleans. useUrlFilterState turns these into URL-backed state + chips.
  const { rows: categoryRows, tree: categoryTree } = useCategoriesQuery();
  const categoryNameById = useMemo(
    () => new Map(categoryRows.map((c) => [c.id, c.name])),
    [categoryRows],
  );
  const categoryOptions = useMemo(
    () => flattenCategoryTree(categoryTree),
    [categoryTree],
  );
  // The move dialog offers live categories only (as the item form does).
  const moveOptions = useMemo(() => {
    const archived = new Set(
      categoryRows.filter((c) => c.is_archived).map((c) => c.id),
    );
    return categoryOptions.filter((o) => !archived.has(o.value));
  }, [categoryRows, categoryOptions]);
  const filterDefs = useMemo<FilterDef[]>(
    () => [
      {
        key: "category",
        label: t`Category`,
        kind: "enum",
        options: categoryOptions,
      },
      { key: "insured", label: t`Insured`, kind: "boolean" },
      { key: "needs_review", label: t`Needs review`, kind: "boolean" },
    ],
    [categoryOptions, t],
  );
  // ── URL-backed filters + saved views (design 1c), bundled by useListViews.
  const { filters, viewBar } = useListViews(filterDefs, {
    storageKey: SAVED_VIEWS_KEY,
    legacyKey: LEGACY_FILTERS_KEY,
    yesLabel: t`Yes`,
    allViewName: t`All items`,
  });

  // ── URL param writer (Pattern 1): mutate one key, reset page on filter change.
  const setParam = useCallback(
    (key: string, value: string | null) => {
      setSearchParams(
        (prev) => {
          const next = new URLSearchParams(prev);
          if (value) next.set(key, value);
          else next.delete(key);
          // Any filter/sort change returns to page 1 (stale-page guard).
          if (key !== "page") next.set("page", "1");
          return next;
        },
        { replace: key === "q" },
      );
    },
    [setSearchParams],
  );

  // ── Selection (drives the desktop Bottombar chips + the mobile BulkActionBar).
  const selection = useTableSelection(items);
  const selected = selection.selected;
  const selectedCount = selected.size;
  const clearSelection = selection.clear;

  // Delete is archived-only: the whole selection must be archived (ITEM-06 /
  // T-07-07). A mixed/live selection disables DELETE with a hint toast.
  const selectedItems = useMemo(
    () => items.filter((i) => selected.has(i.id)),
    [items, selected],
  );
  const allSelectedArchived =
    selectedCount > 0 && selectedItems.every((i) => i.is_archived);

  // ── Bulk actions register into the shortcuts SSOT while a selection exists
  // (Phase 3 Bottombar reads the same SSOT → desktop key-cap chips; no second
  // desktop bar). Memoize on stable deps only (Pitfall 3).
  const bulkArchive = useCallback(() => {
    selectedItems.forEach((i) => {
      if (i.is_archived) restoreItem(i.id);
      else archiveItem(i.id);
    });
    clearSelection();
  }, [selectedItems, archiveItem, restoreItem, clearSelection]);

  const onlyArchivedMsg = t`Only archived items can be deleted.`;
  // X / FAB / mobile bulk bar → OPEN the count-to-confirm dialog (A1). The
  // archived-only guard still gates it up front so a mixed selection never
  // reaches the dialog. Actual deletion happens in confirmBulkDelete.
  const bulkDelete = useCallback(() => {
    if (!allSelectedArchived) {
      retroToast.error(onlyArchivedMsg);
      return;
    }
    setBulkConfirm("");
    setBulkDeleteOpen(true);
  }, [allSelectedArchived, onlyArchivedMsg]);

  const confirmBulkDelete = useCallback(() => {
    selectedItems.forEach((i) => {
      deleteItem({ id: i.id, isArchived: i.is_archived ?? false });
    });
    clearSelection();
  }, [selectedItems, deleteItem, clearSelection]);

  // Labels via the `t` macro directly; memo keys on the resolved strings
  // (stable within a locale, re-run on language switch) so the register effect
  // never loops.
  const [moveOpen, setMoveOpen] = useState(false);
  const openMove = useCallback(() => setMoveOpen(true), []);
  const confirmMove = useCallback(
    (categoryId: string) => {
      setItemsCategory({ ids: selectedItems.map((i) => i.id), categoryId });
      clearSelection();
    },
    [selectedItems, setItemsCategory, clearSelection],
  );

  const archiveLabel = t`Archive ${selectedCount} selected`;
  const moveLabel = t`Move ${selectedCount} to category`;
  const deleteLabel = t`Delete ${selectedCount} selected`;
  const bulkActions = useMemo(
    () =>
      selectedCount > 0
        ? [
            { key: "A", label: archiveLabel, action: bulkArchive },
            { key: "C", label: moveLabel, action: openMove },
            { key: "X", label: deleteLabel, action: bulkDelete, danger: true },
          ]
        : [],
    [
      selectedCount,
      bulkArchive,
      openMove,
      bulkDelete,
      archiveLabel,
      moveLabel,
      deleteLabel,
    ],
  );
  useShortcuts("bulk-actions", bulkActions);

  // ── Route shortcuts (ITEM-10): N → new, / → focus search. Archived visibility
  // is now the global `show_archived` user preference (Settings → Data &
  // Storage), so there is no per-page F → toggle-archived shortcut.
  const goNew = useCallback(() => navigate("/items/new"), [navigate]);
  const focusSearch = useCallback(() => {
    document.querySelector<HTMLInputElement>("[data-search-input]")?.focus();
  }, []);

  const labelNew = t`New item`;
  const labelSearch = t`Focus search`;
  const routeShortcuts = useMemo(
    () => [
      { key: "N", label: labelNew, action: goNew },
      { key: "/", label: labelSearch, action: focusSearch },
    ],
    [goNew, focusSearch, labelNew, labelSearch],
  );
  useShortcuts("items", routeShortcuts);

  // ── CSV export (blob download via the photosApi helper).
  const onExport = useCallback(() => {
    if (!wsId) return;
    photosApi
      .exportCsv(wsId)
      .catch(() => retroToast.error(t`Couldn't export the item list.`));
  }, [wsId, t]);

  // ── Type-to-confirm single delete (archived rows only).
  const [pendingDelete, setPendingDelete] = useState<Item | null>(null);
  const [confirmName, setConfirmName] = useState("");
  const [bulkDeleteOpen, setBulkDeleteOpen] = useState(false);
  const [bulkConfirm, setBulkConfirm] = useState("");

  // ── Sort header toggling.
  function onSort(sortKey: string) {
    if (state.sort === sortKey) {
      setParam("sort_dir", state.sortDir === "asc" ? "desc" : "asc");
    } else {
      setParam("sort", sortKey);
    }
  }
  function sortGlyph(sortKey: string) {
    if (state.sort !== sortKey) return "";
    return state.sortDir === "asc" ? " ↑" : " ↓";
  }

  // Search term is not chipped (it lives in the box), but it counts toward the
  // "anything active?" test that drives the empty-state + CLEAR ALL affordance.
  const hasFilters = !!state.q || filters.hasActive;

  const toggleAll = () => {
    const allSelected = selectedCount === items.length && items.length > 0;
    if (allSelected) {
      clearSelection();
    } else {
      items.forEach((r) => {
        selection.onRowClick(r.id, {
          metaKey: true,
          ctrlKey: false,
          shiftKey: false,
        });
      });
    }
  };

  return (
    <div className="mx-auto min-w-0 max-w-[1280px]">
      <Window
        title={t`ITEMS — ${workspaceName}`}
        titlebarVariant="mint"
        bodyClassName=""
        actions={
          <BevelButton variant="neutral" onClick={onExport}>
            <PixelIcon name="download" size={16} /> <Trans>EXPORT</Trans>
          </BevelButton>
        }
      >
        {/* The body is flush (bodyClassName=""), so the strip brings its own
            padding to sit where the padded Stock/Expiring bodies put it. */}
        <div className="px-sp-4 pt-sp-4">
          <InventoryScopeTabs />
        </div>
        <ViewBar
          {...viewBar}
          itemCount={data?.total ?? 0}
          searchPlaceholder={t`Search name, brand, model… ↵ to pin`}
          primaryAction={
            <BevelButton variant="mint" onClick={goNew}>
              <PixelIcon name="plus" size={16} /> <Trans>ADD ITEM</Trans>
            </BevelButton>
          }
        />

        {/* Mobile-only bulk surface (desktop uses the Bottombar SSOT chips). */}
        <ItemsBulkBar
          selectedCount={selectedCount}
          allSelectedArchived={allSelectedArchived}
          onClear={clearSelection}
          onArchive={bulkArchive}
          onMove={openMove}
          onDelete={bulkDelete}
        />

        <ItemsResults
          isLoading={isLoading}
          isError={isError}
          items={items}
          selectedCount={selectedCount}
          isSelected={(id) => selected.has(id)}
          onToggleAll={toggleAll}
          onSort={onSort}
          sortGlyph={sortGlyph}
          hasFilters={hasFilters}
          onAdd={goNew}
          onClearAll={filters.clearAll}
          categoryNameById={categoryNameById}
          currentPage={currentPage}
          totalPages={totalPages}
          perPage={25}
          onPageChange={(p) => setParam("page", String(p))}
          rowActions={{
            onNavigate: (id) => navigate(`/items/${id}`),
            onNavigateEdit: (id) => navigate(`/items/${id}/edit`),
            onArchive: archiveItem,
            onRestore: restoreItem,
            onRequestDelete: (item) => {
              setPendingDelete(item);
              setConfirmName("");
            },
            onToggleSelect: (id) =>
              selection.onRowClick(id, {
                metaKey: true,
                ctrlKey: false,
                shiftKey: false,
              }),
            isPinned: favorites.isPinned,
            onTogglePin: favorites.toggle,
          }}
        />
      </Window>

      {/* Type-to-confirm single delete (ITEM-06). */}
      <DeleteItemDialog
        item={pendingDelete}
        confirmName={confirmName}
        onConfirmNameChange={setConfirmName}
        onConfirm={(item) =>
          deleteItem({ id: item.id, isArchived: item.is_archived ?? false })
        }
        onClose={() => {
          setPendingDelete(null);
          setConfirmName("");
        }}
      />

      {/* Bulk move-to-category (F8). */}
      <MoveCategoryDialog
        open={moveOpen}
        count={selectedCount}
        options={moveOptions}
        onConfirm={confirmMove}
        onClose={() => setMoveOpen(false)}
      />

      {/* Count-to-confirm bulk delete (A1) — no more silent delete loop. */}
      <BulkDeleteItemsDialog
        open={bulkDeleteOpen}
        count={selectedCount}
        confirmValue={bulkConfirm}
        onConfirmValueChange={setBulkConfirm}
        onConfirm={confirmBulkDelete}
        onClose={() => {
          setBulkDeleteOpen(false);
          setBulkConfirm("");
        }}
      />
    </div>
  );
}
