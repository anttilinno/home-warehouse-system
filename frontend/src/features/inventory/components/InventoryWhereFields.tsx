import { useMemo } from "react";
import {
  type Control,
  Controller,
  type FieldErrors,
  useWatch,
} from "react-hook-form";
import { Trans, useLingui } from "@lingui/react/macro";
import { useQuery } from "@tanstack/react-query";
import type { RetroComboboxOption } from "@/components/retro";
import { SearchPicker } from "@/features/taxonomy/components/SearchPicker";
import { useWorkspace } from "@/features/workspace/useWorkspace";
import { itemsApi } from "@/lib/api/items";
import type { InventoryFormInput } from "../schema";
import {
  itemLabel,
  type PickerOption,
  type usePickerOptions,
} from "../hooks/usePickerOptions";

type Pickers = ReturnType<typeof usePickerOptions>;

const toOptions = (opts: PickerOption[]): RetroComboboxOption[] =>
  opts.map((o) => ({ value: o.id, label: o.label }));

// Phase 7b refactor — the inventory form's "What & where" group: the Item /
// Location / Container pickers plus the empty-source disabled hints. Each is a
// type-ahead SearchPicker: the first-100 usePickerOptions rows are the baseline
// shown before typing, and typing queries the domain's /search endpoint, so
// rows past the first 100 are reachable (K2 — the native selects capped them).
// The item picker locks to a ?item= deep link on create; empty sources disable
// with an add-one-first hint.
export function InventoryWhereFields({
  control,
  errors,
  pickers,
  isEdit,
  prefillItem,
}: Readonly<{
  control: Control<InventoryFormInput>;
  errors: FieldErrors<InventoryFormInput>;
  pickers: Pickers;
  isEdit: boolean;
  prefillItem: string;
}>) {
  const { t } = useLingui();
  const { currentWorkspaceId: wsId } = useWorkspace();
  const itemsEmpty = !pickers.isLoading && pickers.items.length === 0;
  const locationsEmpty = !pickers.isLoading && pickers.locations.length === 0;
  const itemLocked = !isEdit && prefillItem.length > 0;

  // The selected item may sit past the first-100 baseline (edit mode, ?item=
  // deep link) — fetch it so the combobox can still show its label.
  const itemId = useWatch({ control, name: "item_id" });
  const missing =
    !!itemId &&
    !pickers.isLoading &&
    !pickers.items.some((o) => o.id === itemId);
  const selectedItem = useQuery({
    queryKey: ["items", wsId as string, "detail", itemId],
    queryFn: () => itemsApi.get(wsId as string, itemId),
    enabled: !!wsId && missing,
  });
  const itemOptions = useMemo(() => {
    const base = toOptions(pickers.items);
    const sel = selectedItem.data;
    return sel ? [...base, { value: sel.id, label: itemLabel(sel) }] : base;
  }, [pickers.items, selectedItem.data]);
  const locationOptions = useMemo(
    () => toOptions(pickers.locations),
    [pickers.locations],
  );
  // "— No container" is offered only once a container is picked (to clear it):
  // as the "" option it would otherwise BE the empty field's input text, and
  // typing would append to it. Empty shows the same words as a placeholder.
  const noContainer = t`— No container`;
  const containerOptions = useMemo(
    () => toOptions(pickers.containers),
    [pickers.containers],
  );
  const containerOptionsWithNone = useMemo(
    () => [{ value: "", label: noContainer }, ...containerOptions],
    [containerOptions, noContainer],
  );

  return (
    <div className="flex flex-col gap-sp-3">
      <Controller
        control={control}
        name="item_id"
        render={({ field }) => (
          <SearchPicker
            label={<Trans>Item</Trans>}
            domain="items"
            value={field.value}
            onChange={field.onChange}
            fallbackOptions={itemOptions}
            error={errors.item_id?.message}
            disabled={itemsEmpty || itemLocked}
            placeholder={t`Type an item name…`}
          />
        )}
      />
      {itemsEmpty && (
        <p className="text-12 text-fg-muted">
          <Trans>No items yet — add one first.</Trans>
        </p>
      )}

      <Controller
        control={control}
        name="location_id"
        render={({ field }) => (
          <SearchPicker
            label={<Trans>Location</Trans>}
            domain="locations"
            value={field.value}
            onChange={field.onChange}
            fallbackOptions={locationOptions}
            error={errors.location_id?.message}
            disabled={locationsEmpty}
            placeholder={t`Type a location…`}
          />
        )}
      />
      {locationsEmpty && (
        <p className="text-12 text-fg-muted">
          <Trans>No locations yet — add one first.</Trans>
        </p>
      )}

      <Controller
        control={control}
        name="container_id"
        render={({ field }) => (
          <SearchPicker
            label={<Trans>Container</Trans>}
            domain="containers"
            value={field.value ?? ""}
            onChange={field.onChange}
            fallbackOptions={
              field.value ? containerOptionsWithNone : containerOptions
            }
            error={errors.container_id?.message}
            placeholder={noContainer}
          />
        )}
      />
    </div>
  );
}
