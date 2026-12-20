import { Trans, useLingui } from "@lingui/react/macro";
import {
  BevelButton,
  PixelIcon,
  RetroBadge,
  RetroCheckbox,
} from "@/components/retro";
import type { Item } from "@/lib/types";

export interface ItemRowActions {
  onNavigate: (id: string) => void;
  onNavigateEdit: (id: string) => void;
  onArchive: (id: string) => void;
  onRestore: (id: string) => void;
  onRequestDelete: (item: Item) => void;
  onToggleSelect: (id: string) => void;
  isPinned: (id: string) => boolean;
  onTogglePin: (id: string) => void;
}

// Phase 7 refactor — one items list row. Extracted verbatim from ItemsListPage
// to lift the per-row branching (selection checkbox, photo thumbnail fallback,
// archived status pill, archived-vs-live action split) out of the page render,
// where it dominated the cyclomatic count. The mouse-only `stopPropagation`
// guards on the checkbox and action cells are preserved.
export function ItemRow({
  item,
  selected,
  categoryName,
  onNavigate,
  onNavigateEdit,
  onArchive,
  onRestore,
  onRequestDelete,
  onToggleSelect,
  isPinned,
  onTogglePin,
}: Readonly<
  { item: Item; selected: boolean; categoryName?: string } & ItemRowActions
>) {
  const { t } = useLingui();
  const archived = item.is_archived ?? false;
  const pinned = isPinned(item.id);

  return (
    <tr
      aria-selected={selected}
      onClick={() => onNavigate(item.id)}
      className={`cursor-pointer ${archived ? "text-fg-muted" : ""}`}
    >
      {/* biome-ignore lint/a11y/useKeyWithClickEvents: mouse-only guard to stop the row navigate; keyboard users focus the nested checkbox directly */}
      <td onClick={(e) => e.stopPropagation()}>
        <RetroCheckbox
          label=""
          aria-label={item.name}
          checked={selected}
          onChange={() => onToggleSelect(item.id)}
        />
      </td>
      <td>
        {item.primary_photo_thumbnail_url ? (
          <img
            src={item.primary_photo_thumbnail_url}
            alt=""
            className={`h-[26px] w-[26px] border border-border-ink object-cover ${archived ? "opacity-60" : ""}`}
          />
        ) : (
          <span
            aria-hidden="true"
            className="flex h-[26px] w-[26px] items-center justify-center border border-border-ink bg-bg-panel-2 text-fg-faint"
          >
            <PixelIcon name="image" size={16} />
          </span>
        )}
      </td>
      <td className="font-semibold">
        {/* Pin toggle (F1): its own control, so it stops the row navigate. A
            constant label + aria-pressed (not "Pin <name>") keeps the row's
            name-labelled checkbox the only control matching the item name. */}
        <button
          type="button"
          aria-label={t`Pin`}
          aria-pressed={pinned}
          title={pinned ? t`Unpin` : t`Pin`}
          onClick={(e) => {
            e.stopPropagation();
            onTogglePin(item.id);
          }}
          className={`mr-sp-1 cursor-pointer focus-visible:outline focus-visible:outline-2 focus-visible:outline-border-ink ${pinned ? "text-fg-ink" : "text-fg-faint"}`}
        >
          <span aria-hidden="true">{pinned ? "★" : "☆"}</span>
        </button>
        <span>{item.name}</span>
      </td>
      {/* SKU stands in for the second sort header column. */}
      <td className="mono">{item.sku}</td>
      <td className={categoryName ? "" : "text-fg-muted"}>
        {categoryName ?? "—"}
      </td>
      <td>
        {archived && (
          <RetroBadge variant="neutral">
            <Trans>ARCHIVED</Trans>
          </RetroBadge>
        )}
      </td>
      {/* biome-ignore lint/a11y/useKeyWithClickEvents: mouse-only guard to stop the row navigate; keyboard users focus the nested action buttons directly */}
      <td
        className="actions text-right max-md:hidden"
        onClick={(e) => e.stopPropagation()}
      >
        {archived ? (
          <span className="inline-flex gap-sp-1">
            <BevelButton variant="mint" onClick={() => onRestore(item.id)}>
              <Trans>RESTORE</Trans>
            </BevelButton>
            <BevelButton variant="danger" onClick={() => onRequestDelete(item)}>
              <Trans>DELETE…</Trans>
            </BevelButton>
          </span>
        ) : (
          <span className="inline-flex gap-sp-1">
            <BevelButton onClick={() => onNavigateEdit(item.id)}>
              <Trans>EDIT</Trans>
            </BevelButton>
            <BevelButton onClick={() => onArchive(item.id)}>
              <Trans>ARCHIVE</Trans>
            </BevelButton>
          </span>
        )}
      </td>
    </tr>
  );
}
