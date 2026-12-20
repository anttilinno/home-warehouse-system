import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useNavigate, useParams } from "react-router";
import { Trans, useLingui } from "@lingui/react/macro";
import { useQuery } from "@tanstack/react-query";
import {
  Window,
  BevelButton,
  RetroTabs,
  RetroEmptyState,
  RetroConfirmDialog,
  PixelIcon,
  retroToast,
  type RetroTab,
} from "@/components/retro";
import { Popover } from "@/components/retro/overlay";
import { useWorkspace } from "@/features/workspace/useWorkspace";
import { useCategoriesQuery } from "@/features/taxonomy/hooks/useCategoriesQuery";
import { HttpError } from "@/lib/api";
import { itemsApi } from "@/lib/api/items";
import { photosApi } from "@/lib/api/photos";
import type { Item } from "@/lib/types";
import type { Category } from "@/lib/api/category";
import { labelPrintPath } from "@/features/labels/labelPrintPath";
import { useItemMutations } from "./hooks/useItemMutations";
import { useFavoriteItems } from "./hooks/useFavoriteItems";
import { PhotoGallery } from "./components/PhotoGallery";
import { PhotoLightbox } from "./components/PhotoLightbox";
import { PhotoUpload } from "./components/PhotoUpload";
import {
  ActiveLoanPanel,
  LoanHistoryList,
  useItemLoans,
} from "./components/LoanPanels";
import { ItemLabels } from "./components/ItemLabels";
import { InventoryPanel } from "./components/InventoryPanel";
import { ItemAttachmentPanel } from "./components/ItemAttachmentPanel";
import { ItemChangesList } from "./components/ItemChangesList";
import { PinButton } from "./components/PinButton";
import { PaperlessLinkDialog } from "./components/PaperlessLinkDialog";
import { useItemMovements } from "./hooks/useItemMovements";
import { MovementsPanel } from "@/features/inventory/components/MovementsPanel";

// Phase 7 Plan 06 — item detail page (`/items/:id`, ITEM-02).
//
// A mint Window titled with the item name (UPPERCASED via the titlebar rule).
// Two-column at lg: left = DETAILS/PHOTOS/HISTORY tabs, right = a persistent side
// rail (active-loan panel + the live InventoryPanel, INV-08). Titlebar carries EDIT + an ↧
// overflow menu (ARCHIVE/RESTORE, DELETE…). Delete is archived-only with a
// type-to-confirm gate (pink). Loan partition + photo gallery/lightbox/upload are
// composed from Plans 01/04/06.

export function ItemDetailPage() {
  const { t } = useLingui();
  const navigate = useNavigate();
  const { currentWorkspaceId: wsId } = useWorkspace();
  const { id } = useParams();
  const { rows: categoryRows } = useCategoriesQuery();

  const itemQuery = useQuery({
    queryKey: ["items", wsId as string, "detail", id],
    queryFn: () => itemsApi.get(wsId as string, id as string),
    enabled: Boolean(wsId) && Boolean(id),
  });

  const photosQuery = useQuery({
    queryKey: ["items", wsId as string, "photos", id],
    queryFn: () => photosApi.list(wsId as string, id as string),
    enabled: Boolean(wsId) && Boolean(id),
  });

  const loansQuery = useItemLoans(wsId as string, id as string);

  // Per-item movements (INV-07 item scope) — aggregated across the item's
  // inventory entries; feeds the HISTORY tab's MOVEMENTS section.
  const itemMovements = useItemMovements(wsId as string, id as string);

  const { archive, restore, del } = useItemMutations();
  // RQ v5 returns a fresh mutation object per render but the .mutate identity is
  // stable — destructure the stable fns (render-loop guard).
  const archiveItem = archive.mutate;
  const restoreItem = restore.mutate;
  const deleteItem = del.mutate;
  const favorites = useFavoriteItems();

  const item = itemQuery.data;
  const photos = useMemo(() => photosQuery.data ?? [], [photosQuery.data]);
  const activeLoans = useMemo(
    () => loansQuery.data?.active ?? [],
    [loansQuery.data],
  );
  const historyLoans = useMemo(
    () => loansQuery.data?.history ?? [],
    [loansQuery.data],
  );

  // A 404 means the item was deleted/never existed → the not-found state, NOT a
  // load error. Every other failure (network/500/etc.) → the error state + a
  // persistent toast (UI-SPEC §2 — retroToast.error never auto-dismisses).
  const notFound =
    itemQuery.isError &&
    itemQuery.error instanceof HttpError &&
    itemQuery.error.status === 404;
  const loadError = itemQuery.isError && !notFound;

  // Resolve the message with the `t` macro directly (a ref-indirected
  // `tRef.current`…`` is not a valid macro call → empty string). The string is
  // stable within a locale, so the effect deps stay stable too.
  const loadErrorMsg = t`Couldn't load this item.`;
  useEffect(() => {
    if (loadError) {
      retroToast.error(loadErrorMsg);
    }
  }, [loadError, loadErrorMsg]);

  const [tab, setTab] = useState("details");
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null);
  const [uploadOpen, setUploadOpen] = useState(false);
  const [menuOpen, setMenuOpen] = useState(false);
  const [paperlessLinkOpen, setPaperlessLinkOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [confirmName, setConfirmName] = useState("");
  const menuRef = useRef<HTMLButtonElement>(null);

  // ── Not-found / error full-window states (before any tab chrome).
  if (loadError) {
    return (
      <div className="mx-auto max-w-[1280px]">
        <Window title={t`ITEM`} titlebarVariant="mint">
          <RetroEmptyState
            eyebrow={<Trans>Inventory</Trans>}
            heading={<Trans>COULDN'T LOAD ITEM</Trans>}
            body={<Trans>Something went wrong. Try again.</Trans>}
            action={{
              label: <Trans>RETRY</Trans>,
              onClick: () => itemQuery.refetch(),
            }}
          />
        </Window>
      </div>
    );
  }

  if (notFound || (!itemQuery.isLoading && !item)) {
    return (
      <div className="mx-auto max-w-[1280px]">
        <Window title={t`ITEM`} titlebarVariant="mint">
          <RetroEmptyState
            eyebrow={<Trans>Inventory</Trans>}
            heading={<Trans>ITEM NOT FOUND</Trans>}
            body={
              <Trans>
                This item may have been deleted. Return to the items list.
              </Trans>
            }
            action={{
              label: <Trans>← BACK TO ITEMS</Trans>,
              onClick: () => navigate("/items"),
            }}
          />
        </Window>
      </div>
    );
  }

  if (itemQuery.isLoading || !item) {
    return (
      <div className="mx-auto max-w-[1280px]">
        <Window title={t`ITEM`} titlebarVariant="mint">
          <p className="p-sp-4 font-mono text-13 text-fg-muted">
            <Trans>Loading…</Trans>
          </p>
        </Window>
      </div>
    );
  }

  const archived = item.is_archived ?? false;

  function copyBarcode() {
    if (!item?.barcode) return;
    navigator.clipboard
      ?.writeText(item.barcode)
      .then(() => retroToast.success(t`Barcode copied.`))
      .catch(() => retroToast.error(t`Couldn't copy the barcode.`));
  }

  const tabs: RetroTab[] = [
    {
      id: "details",
      label: <Trans>DETAILS</Trans>,
      content: (
        <DetailsTab
          item={item}
          wsId={wsId as string}
          categories={categoryRows}
          onCopyBarcode={copyBarcode}
        />
      ),
    },
    {
      id: "photos",
      label: <Trans>PHOTOS</Trans>,
      content: (
        <div className="flex flex-col gap-sp-3">
          <div className="flex items-center gap-sp-2">
            <BevelButton variant="mint" onClick={() => setUploadOpen(true)}>
              <PixelIcon name="plus" size={16} /> <Trans>ADD PHOTOS</Trans>
            </BevelButton>
          </div>
          <PhotoGallery
            wsId={wsId as string}
            itemId={item.id}
            photos={photos}
            onOpenLightbox={(index) => setLightboxIndex(index)}
          />
        </div>
      ),
    },
    {
      id: "history",
      label: <Trans>HISTORY</Trans>,
      content: (
        <div className="flex flex-col gap-sp-4">
          <ItemChangesList wsId={wsId as string} itemId={item.id} />
          <div className="border-t-2 border-border-ink pt-sp-3">
            <LoanHistoryList history={historyLoans} />
          </div>
          <div className="flex flex-col gap-sp-2 border-t-2 border-border-ink pt-sp-3">
            <MovementsPanel
              movements={itemMovements.movements}
              isLoading={itemMovements.isLoading}
            />
          </div>
        </div>
      ),
    },
    {
      id: "files",
      label: <Trans>FILES</Trans>,
      content: <ItemAttachmentPanel wsId={wsId as string} itemId={item.id} />,
    },
  ];

  return (
    <div className="mx-auto max-w-[1280px]">
      <Window
        title={item.name}
        titlebarVariant="mint"
        actions={
          <span className="flex items-center gap-sp-1">
            <PinButton
              pinned={favorites.isPinned(item.id)}
              onToggle={() => favorites.toggle(item.id)}
            />
            <BevelButton
              className="!px-[8px] !py-[2px] !text-11"
              onClick={() => navigate(`/items/${item.id}/edit`)}
            >
              <Trans>EDIT</Trans>
            </BevelButton>
            <BevelButton
              ref={menuRef}
              aria-haspopup="menu"
              aria-expanded={menuOpen}
              aria-label={t`More actions`}
              title={t`More actions`}
              className="!px-[8px] !py-[2px] !text-11"
              onClick={() => setMenuOpen((o) => !o)}
            >
              <span aria-hidden="true">⋯</span>
            </BevelButton>
            <Popover
              open={menuOpen}
              onClose={() => setMenuOpen(false)}
              anchorRef={menuRef}
              role="menu"
              minWidth={180}
            >
              <div className="flex flex-col gap-sp-1 px-sp-1 py-sp-1">
                {archived ? (
                  <BevelButton
                    variant="mint"
                    onClick={() => {
                      setMenuOpen(false);
                      restoreItem(item.id);
                    }}
                  >
                    <Trans>RESTORE</Trans>
                  </BevelButton>
                ) : (
                  <BevelButton
                    onClick={() => {
                      setMenuOpen(false);
                      archiveItem(item.id);
                    }}
                  >
                    <Trans>ARCHIVE</Trans>
                  </BevelButton>
                )}
                <BevelButton
                  onClick={() => {
                    setMenuOpen(false);
                    setPaperlessLinkOpen(true);
                  }}
                >
                  <Trans>Link Paperless document</Trans>
                </BevelButton>
                <BevelButton
                  onClick={() => navigate(labelPrintPath("item", [item.id]))}
                >
                  <Trans>PRINT LABEL</Trans>
                </BevelButton>
                <BevelButton
                  variant="danger"
                  disabled={!archived}
                  aria-disabled={!archived || undefined}
                  onClick={() => {
                    if (!archived) return;
                    setMenuOpen(false);
                    setConfirmName("");
                    setDeleteOpen(true);
                  }}
                >
                  <Trans>DELETE…</Trans>
                </BevelButton>
              </div>
            </Popover>
          </span>
        }
      >
        <div className="grid grid-cols-1 gap-sp-4 lg:grid-cols-[minmax(0,1fr)_320px]">
          {/* Left column — tabs */}
          <div className="min-w-0">
            <RetroTabs tabs={tabs} value={tab} onChange={setTab} />
          </div>

          {/* Right column — persistent side rail */}
          <aside className="flex flex-col gap-sp-5">
            <ActiveLoanPanel active={activeLoans} itemId={item.id} />
            <InventoryPanel wsId={wsId as string} itemId={item.id} />
          </aside>
        </div>
      </Window>

      {/* Photo lightbox (chromeless dark overlay). */}
      <PhotoLightbox
        photos={photos}
        index={lightboxIndex}
        onClose={() => setLightboxIndex(null)}
      />

      {/* Photo upload dialog. */}
      <PhotoUpload
        wsId={wsId as string}
        itemId={item.id}
        open={uploadOpen}
        onClose={() => setUploadOpen(false)}
      />

      {/* Paperless link dialog (PPL-03) — opened from the overflow menu; links a
          found Paperless document to this item (creates an attachment), surfacing
          it in the FILES tab. */}
      <PaperlessLinkDialog
        wsId={wsId as string}
        itemId={item.id}
        open={paperlessLinkOpen}
        onClose={() => setPaperlessLinkOpen(false)}
      />

      {/* Type-to-confirm delete (archived-only, ITEM-06). */}
      <RetroConfirmDialog
        open={deleteOpen}
        title={<Trans>DELETE ITEM?</Trans>}
        confirmLabel={<Trans>DELETE</Trans>}
        confirmDisabled={confirmName !== item.name}
        onConfirm={() => {
          deleteItem(
            { id: item.id, isArchived: archived },
            { onSuccess: () => navigate("/items") },
          );
          setDeleteOpen(false);
          setConfirmName("");
        }}
        onCancel={() => {
          setDeleteOpen(false);
          setConfirmName("");
        }}
        onClose={() => {
          setDeleteOpen(false);
          setConfirmName("");
        }}
      >
        <div className="flex flex-col gap-sp-2">
          <Trans>Type the item name to confirm. This can't be undone.</Trans>
          <input
            type="text"
            aria-label={t`Confirm item name`}
            value={confirmName}
            onChange={(e) => setConfirmName(e.target.value)}
            className="border-2 border-border-ink bg-bg-panel bevel-sunken px-[10px] py-[7px] text-14"
          />
        </div>
      </RetroConfirmDialog>
    </div>
  );
}

// ── DETAILS tab: a definition-grid of fields + the labels row.
function DetailsTab({
  item,
  wsId,
  categories,
  onCopyBarcode,
}: Readonly<{
  item: Item;
  wsId: string;
  categories: Category[];
  onCopyBarcode: () => void;
}>) {
  return (
    <div className="flex flex-col gap-sp-4">
      <dl className="grid grid-cols-[minmax(0,140px)_minmax(0,1fr)] gap-x-sp-4 gap-y-sp-3">
        <Field label={<Trans>Name</Trans>}>{item.name}</Field>
        <Field label={<Trans>Category</Trans>}>
          {categories.find((c) => c.id === item.category_id)?.name ?? (
            <Muted>—</Muted>
          )}
        </Field>
        <Field label={<Trans>Min stock</Trans>} mono>
          {item.min_stock_level}
        </Field>
        <Field label={<Trans>Barcode</Trans>} mono>
          {item.barcode ? (
            <span className="flex items-center gap-sp-2">
              <span>{item.barcode}</span>
              <BevelButton
                className="!px-[8px] !py-[2px] !text-11"
                onClick={onCopyBarcode}
              >
                <Trans>COPY</Trans>
              </BevelButton>
            </span>
          ) : (
            <Muted>—</Muted>
          )}
        </Field>
        <Field label={<Trans>Description</Trans>} full>
          {item.description ? (
            <span className="whitespace-pre-wrap">{item.description}</span>
          ) : (
            <Muted>—</Muted>
          )}
        </Field>
        <Field label={<Trans>Created</Trans>} mono muted>
          {item.created_at}
        </Field>
        <Field label={<Trans>Updated</Trans>} mono muted>
          {item.updated_at}
        </Field>
      </dl>

      {/* Labels row. */}
      <div className="flex flex-col gap-sp-2 border-t-2 border-border-ink pt-sp-3">
        <p className="text-10 font-bold uppercase tracking-14 text-fg-muted">
          <Trans>Labels</Trans>
        </p>
        <ItemLabels wsId={wsId} itemId={item.id} />
      </div>
    </div>
  );
}

function Field({
  label,
  children,
  mono,
  muted,
  full,
}: Readonly<{
  label: ReactNode;
  children: ReactNode;
  mono?: boolean;
  muted?: boolean;
  full?: boolean;
}>) {
  return (
    <>
      <dt className="text-12 font-bold uppercase tracking-8 text-fg-muted">
        {label}
      </dt>
      <dd
        className={`${full ? "col-span-1" : ""} min-w-0 break-words text-14 ${
          mono ? "font-mono tabular-nums" : ""
        } ${muted ? "text-fg-muted" : "text-fg-ink"}`}
      >
        {children}
      </dd>
    </>
  );
}

function Muted({ children }: Readonly<{ children: ReactNode }>) {
  return <span className="text-fg-muted">{children}</span>;
}
