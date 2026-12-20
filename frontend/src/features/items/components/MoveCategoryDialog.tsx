import { useState } from "react";
import { Plural, Trans, useLingui } from "@lingui/react/macro";
import {
  RetroConfirmDialog,
  RetroSelect,
  type FilterOption,
} from "@/components/retro";

// F8 — bulk "move to category" for the items selection. Options are the same
// indented category tree the list's Category filter uses. Set-only: the item
// PATCH treats an omitted category_id as unchanged, so "no category" is not
// offered here (clear it per item in the edit form).
export function MoveCategoryDialog({
  open,
  count,
  options,
  onConfirm,
  onClose,
}: Readonly<{
  open: boolean;
  count: number;
  options: FilterOption[];
  onConfirm: (categoryId: string) => void;
  onClose: () => void;
}>) {
  const { t } = useLingui();
  const [categoryId, setCategoryId] = useState("");
  const close = () => {
    setCategoryId("");
    onClose();
  };

  return (
    <RetroConfirmDialog
      open={open}
      title={<Plural value={count} one="MOVE # ITEM" other="MOVE # ITEMS" />}
      titlebarVariant="butter"
      confirmVariant="mint"
      confirmLabel={<Trans>MOVE</Trans>}
      confirmDisabled={!categoryId}
      onConfirm={() => {
        onConfirm(categoryId);
        close();
      }}
      onCancel={close}
      onClose={close}
    >
      <RetroSelect
        label={<Trans>Category</Trans>}
        value={categoryId}
        onChange={(e) => setCategoryId(e.target.value)}
      >
        <option value="">{t`Choose a category…`}</option>
        {options.map((o) => (
          <option key={o.value} value={o.value}>
            {"\u00a0\u00a0".repeat(o.depth ?? 0)}
            {o.label}
          </option>
        ))}
      </RetroSelect>
    </RetroConfirmDialog>
  );
}
